package agent

import (
	"astral/internal/forward"
	"astral/internal/protocol"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const syncInterval = 5 * time.Second

type Config struct {
	ManagedMappings *bool                   `json:"managedMappings,omitempty"`
	LocalServices   []protocol.LocalService `json:"localServices,omitempty"`
	ServerURL       string                  `json:"serverUrl"`
	Line            string                  `json:"lineUid"`
	Binding         string                  `json:"bindingId"`
	TokenFile       string                  `json:"tokenFile"`
	StateDir        string                  `json:"stateDir"`
	Listen          string                  `json:"listenIp"`
	Ports           [][2]int                `json:"allowedPorts"`
	PublicKey       string                  `json:"publicKey"`
	Deny            []string                `json:"denyIPs"`
	CAFile          string                  `json:"caFile"`
	Max, PerPort    int
}
type state struct {
	FixedProof string `json:"FixedProof,omitempty"`
	Binding    string
	Upper      int64
	Current    *protocol.Version
	Snapshot   json.RawMessage
	Rejected   *protocol.Version
}
type Agent struct {
	Config
	client         *http.Client
	token, control string
	key            ed25519.PublicKey
	engine         *forward.Engine
	state          state
	seq            int64
	dirty          bool
	routes         []protocol.Route
	// 仅供包内隔离测试替换地址解析。
	resolve func(context.Context, protocol.Target) ([]netip.Addr, error)
}

func New(c Config) (*Agent, error) {
	u, err := url.Parse(c.ServerURL)
	key, e := base64.RawStdEncoding.DecodeString(c.PublicKey)
	ip := net.ParseIP(c.Listen)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || ip == nil || ip.IsUnspecified() || len(c.Ports) == 0 || e != nil || len(key) != 32 || !protocol.ID.MatchString(c.Binding) || !protocol.ID.MatchString(c.Line) || !filepath.IsAbs(c.StateDir) {
		return nil, errors.New("invalid agent configuration")
	}
	for i, p := range c.Ports {
		for _, prev := range c.Ports[:i] {
			if prev[0] <= p[1] && prev[1] >= p[0] {
				return nil, errors.New("overlapping listen range")
			}
		}
		// 低端口必须在本机配置中逐个指定，不能用端口段批量放行。
		if p[0] < 1 || p[1] > 65535 || p[0] > p[1] || (p[0] < 1024 && p[0] != p[1]) {
			return nil, errors.New("invalid listen range")
		}
	}
	if net.ParseIP(u.Hostname()) == nil && len(c.Deny) == 0 {
		return nil, errors.New("set denyIPs with control server and entry addresses")
	}
	for _, s := range c.Deny {
		if _, err := netip.ParseAddr(s); err != nil {
			return nil, err
		}
	}
	info, e := os.Stat(c.TokenFile)
	if e != nil {
		return nil, e
	}
	if info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("token file must be private")
	}
	b, e := os.ReadFile(c.TokenFile)
	if e != nil {
		return nil, e
	}
	if c.Max == 0 {
		c.Max = 1024
	}
	if c.PerPort == 0 {
		c.PerPort = 512
	}
	a := &Agent{Config: c, token: strings.TrimSpace(string(b)), key: key, control: strings.ToLower(u.Hostname()), client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if _, err := base64.RawURLEncoding.DecodeString(a.token); err != nil || len(a.token) != 43 || c.Max < 1 || c.PerPort < 1 {
		return nil, errors.New("invalid token or limits")
	}
	if c.CAFile != "" {
		pem, err := os.ReadFile(c.CAFile)
		if err != nil {
			return nil, err
		}
		ca := x509.NewCertPool()
		if !ca.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid CA")
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: ca}
		a.client.Transport = transport
	}
	if err := a.validateLocalConfig(u); err != nil {
		return nil, err
	}
	a.resolve = a.addresses
	a.engine = forward.NewDual(c.Listen, a.dial, a.dialUDP, c.Max, c.PerPort)
	return a, nil
}
func (a *Agent) addresses(ctx context.Context, t protocol.Target) ([]netip.Addr, error) {
	if !t.Approved(a.key) || t.Host == a.control {
		return nil, denied
	}
	if t.LocalLine != "" {
		if !a.allowedLocal(t) {
			return a.directIP(ctx, t)
		}
		// 仅保留 beta.9 既有精确配置，绝不把公网连接失败作为切换到回环的依据。
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", t.Host)
	if err != nil {
		return nil, err
	}
	return a.validateIPs(ips)
}

// 有任意禁止地址就拒绝整个解析结果，避免重试时转向受限网络。
func (a *Agent) validateIPs(ips []netip.Addr) ([]netip.Addr, error) {
	// 先拒绝回环、内网和显式禁止地址；后续网卡枚举失败也绝不放行。
	for i, p := range ips {
		p = p.Unmap()
		ips[i] = p
		for _, prefix := range blockedNetworks {
			if prefix.Contains(p) {
				return nil, denied
			}
		}
		if !p.IsGlobalUnicast() || p.IsPrivate() || p.Zone() != "" || p.String() == "168.63.129.16" || p.String() == a.control {
			return nil, denied
		}
		for _, d := range a.Deny {
			if netip.MustParseAddr(d).Unmap() == p {
				return nil, denied
			}
		}
	}
	if len(ips) == 0 {
		return nil, denied
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	for _, p := range ips {
		for _, l := range local {
			if x, ok := l.(*net.IPNet); ok && x.IP.Equal(net.IP(p.AsSlice())) {
				return nil, denied
			}
		}
	}
	return ips, nil
}

var blockedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"),
}
var denied = errors.New("TARGET_DENIED")
var invalidSnapshot = errors.New("INVALID_SNAPSHOT")

func (a *Agent) dial(ctx context.Context, t protocol.Target) (*net.TCPConn, error) {
	c, err := a.dialTarget(ctx, t, "tcp")
	if err != nil {
		return nil, err
	}
	return c.(*net.TCPConn), nil
}
func (a *Agent) dialUDP(ctx context.Context, t protocol.Target) (*net.UDPConn, error) {
	c, err := a.dialTarget(ctx, t, "udp")
	if err != nil {
		return nil, err
	}
	return c.(*net.UDPConn), nil
}
func (a *Agent) dialTarget(ctx context.Context, t protocol.Target, network string) (net.Conn, error) {
	ips, e := a.resolve(ctx, t)
	if e != nil {
		return nil, e
	}
	if len(ips) == 0 {
		return nil, denied
	}
	for i, p := range ips {
		deadline, _ := ctx.Deadline()
		sub, stop := context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(ips)-i))
		var c net.Conn
		c, e = connectTransport(sub, t, p, network)
		stop()
		if e == nil {
			return c, nil
		}
	}
	return nil, e
}

var uncertain = errors.New("directory sync failed")

func (a *Agent) save(next state) error {
	f, e := os.CreateTemp(a.StateDir, ".new-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = json.NewEncoder(f).Encode(next); e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	if e = os.Rename(f.Name(), filepath.Join(a.StateDir, "state.json")); e != nil {
		return e
	}
	a.state = next
	a.dirty = true
	d, e := os.Open(a.StateDir)
	if e != nil {
		return errors.Join(uncertain, e)
	}
	defer d.Close()
	if e = d.Sync(); e != nil {
		return errors.Join(uncertain, e)
	}
	a.dirty = false
	return nil
}
func (a *Agent) validate(raw []byte, v *protocol.Version) ([]protocol.Route, error) {
	return a.validateFixed(raw, v, "")
}
func (a *Agent) validateFixed(raw []byte, v *protocol.Version, proof string) ([]protocol.Route, error) {
	var snap protocol.Snapshot
	if len(raw) > 1<<20 || v == nil || protocol.Hash(raw) != v.Hash || protocol.Strict(raw, &snap) != nil || snap.Line != a.Line || snap.Schema != 1 || snap.Rev != v.Rev || snap.Routes == nil || len(snap.Routes) > 256 {
		return nil, invalidSnapshot
	}
	managed := a.acceptsFixed(v, proof)
	listeners := make(map[int]bool, len(snap.Routes))
	for _, r := range snap.Routes {
		listeners[r.Listen] = true
	}
	seen := map[string]bool{}
	last := 0
	for _, r := range snap.Routes {
		if !protocol.ID.MatchString(r.Rule) || seen[r.Rule] || r.Listen <= last || r.Epoch < 0 {
			return nil, invalidSnapshot
		}
		seen[r.Rule] = true
		last = r.Listen
		if !a.staticPort(r.Listen) {
			if managed && r.Listen > 0 && r.Listen < 1024 {
				return nil, errors.New("LOW_PORT_REQUIRED")
			}
			if !managed || !a.extensiblePort(r.Listen) {
				return nil, errors.New("LISTEN_DENIED")
			}
		}
		if r.LocalLine != "" && listeners[r.Port] {
			return nil, localAddressDenied
		}
		if r.Host == "" || !r.Approved(a.key) || protocol.Host(r.Host) != r.Host || r.Port < 1 || r.Port > 65535 || r.Host == a.control {
			return nil, denied
		}
		if r.LocalLine != "" {
			if !a.allowedLocal(r.Target) {
				if _, ok := a.directCandidate(r.Target); !ok {
					return nil, localAddressDenied
				}
			}
			continue
		}
		if ip, err := netip.ParseAddr(r.Host); err == nil {
			if !ip.IsGlobalUnicast() || ip.IsPrivate() {
				return nil, denied
			}
			if _, e := a.resolve(context.Background(), r.Target); e != nil {
				return nil, denied
			}
		}
	}
	return snap.Routes, nil
}

var fatal = errors.New("sync halted")

func (a *Agent) request(ctx context.Context, path string, in, out any) error {
	var buf bytes.Buffer
	method := "GET"
	if in != nil {
		method = "POST"
		if e := json.NewEncoder(&buf).Encode(in); e != nil {
			return e
		}
	}
	req, e := http.NewRequestWithContext(ctx, method, a.ServerURL+"/agent/v1/"+path, &buf)
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	if path == "sync" {
		req.Header.Set(protocol.CapabilityHeader, protocol.UDPForward)
	}
	res, e := a.client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	data, e := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if e != nil {
		return e
	}
	if res.StatusCode != 200 {
		err := fmt.Errorf("%s HTTP %d", path, res.StatusCode)
		if res.StatusCode == 401 || res.StatusCode == 403 || path == "sync" && res.StatusCode == 409 {
			return errors.Join(fatal, err)
		}
		return err
	}
	if out == nil {
		return nil
	}
	return protocol.Strict(data, out)
}
func (a *Agent) report(ctx context.Context, progress *protocol.Version) (protocol.Reply, error) {
	var r protocol.Reply
	if a.dirty {
		if e := a.save(a.state); e != nil {
			return r, e
		}
	}
	if a.seq >= a.state.Upper {
		next := a.state
		next.Upper += 1024
		if e := a.save(next); e != nil {
			return r, e
		}
	}
	a.seq++
	issues := a.engine.Issues(a.routes)
	status := "ready"
	if a.state.Current == nil {
		status = "unknown"
	} else if len(issues) > 0 {
		status = "degraded"
	}
	report := protocol.Report{LocalServices: a.LocalServices, Binding: a.Binding, Version: protocol.BuildVersion, Seq: a.seq, Runtime: status, Issues: issues, Applied: a.state.Current, Rejected: a.state.Rejected, Applying: progress}
	if progress != nil {
		report.Rejected = nil
	}
	if e := a.request(ctx, "sync", report, &r); e != nil {
		return r, e
	}
	if r.Binding != a.Binding || r.Line != a.Line || a.state.Current != nil && r.Desired < a.state.Current.Rev || a.state.Rejected != nil && r.Desired < a.state.Rejected.Rev {
		return r, fmt.Errorf("%w: identity or version regression", fatal)
	}
	return r, nil
}
func (a *Agent) step(ctx context.Context) (protocol.Reply, bool, error) {
	r, e := a.report(ctx, nil)
	if e != nil || len(r.Snapshot) == 0 || string(r.Snapshot) == "null" {
		return r, false, e
	}
	v := &protocol.Version{Rev: r.Desired, Hash: r.Hash}
	if protocol.Hash(r.Snapshot) != v.Hash {
		return r, false, errors.New("snapshot digest mismatch")
	}
	if cur := a.state.Current; cur != nil && cur.Rev == v.Rev {
		if cur.Hash != v.Hash {
			return r, false, fatal
		}
		return r, false, nil
	}
	if a.state.Rejected != nil && a.state.Rejected.Rev >= v.Rev {
		return r, false, fatal
	}
	routes, e := a.validateFixed(r.Snapshot, v, r.FixedProof)
	if errors.Is(e, invalidSnapshot) {
		return r, false, errors.Join(fatal, e)
	}
	if e == nil {
		e = a.checkNewServices(ctx, routes)
	}
	// 提交前检查可解析的域名，暂时 DNS 失败不等同于策略拒绝。
	if e == nil {
		budget, stop := context.WithTimeout(ctx, 1500*time.Millisecond)
		for _, route := range routes {
			if budget.Err() != nil {
				break
			}
			if route.LocalLine != "" {
				continue
			}
			if _, err := a.resolve(budget, route.Target); errors.Is(err, denied) {
				e = denied
				break
			}
		}
		stop()
	}
	if v.Rev > 0 {
		progress, stop := context.WithTimeout(ctx, time.Second)
		newer, err := a.report(progress, v)
		stop()
		if errors.Is(err, fatal) {
			return r, false, err
		}
		if err != nil {
			log.Print("progress: ", err)
		} else if newer.Desired < r.Desired || newer.Desired == r.Desired && newer.Hash != r.Hash {
			return r, false, fatal
		} else if newer.Desired > r.Desired {
			return r, true, nil
		}
	}
	next := a.state
	if e == nil {
		next.Current = v
		next.Snapshot = r.Snapshot
		// 普通静态配置保持历史状态文件兼容；热增端口需保留证明供离线恢复。
		next.FixedProof = ""
		for _, route := range routes {
			if !a.staticPort(route.Listen) {
				next.FixedProof = r.FixedProof
				break
			}
		}
		next.Rejected = nil
		_, e = a.engine.Apply(routes, false, func() error { return a.save(next) })
		if e == nil {
			a.routes = routes
			return r, true, nil
		}
		if errors.Is(e, uncertain) {
			// rename 已提交，先恢复完整新配置，在目录同步成功前拒绝 ACK。
			a.routes = routes
			return r, false, e
		}
		if errors.Is(e, forward.ErrPort) {
			e = forward.ErrPort
		} else {
			e = forward.ErrDisk
		}
	}
	log.Printf("reject v%d: %v", v.Rev, e)
	if v.Rev == 0 {
		return r, false, e
	}
	next = a.state
	v.Code = e.Error()
	next.Rejected = v
	if err := a.save(next); err != nil {
		return r, false, err
	}
	return r, true, nil
}
func (a *Agent) Run(ctx context.Context) error {
	if e := os.MkdirAll(a.StateDir, 0700); e != nil {
		return e
	}
	l, e := os.OpenFile(filepath.Join(a.StateDir, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer l.Close()
	if info, err := os.Stat(a.StateDir); err != nil || info.Mode().Perm()&0077 != 0 {
		return errors.New("state directory must be private")
	}
	if e = syscall.Flock(int(l.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return e
	}
	defer a.engine.Stop(30 * time.Second)
	a.state = state{Binding: a.Binding}
	b, e := os.ReadFile(filepath.Join(a.StateDir, "state.json"))
	if e == nil {
		a.state = state{}
		if protocol.Strict(b, &a.state) != nil || a.state.Binding != a.Binding || a.state.Upper <= 0 || a.state.Current == nil && len(a.state.Snapshot) > 0 && string(a.state.Snapshot) != "null" {
			return errors.New("invalid local state")
		}
		a.seq = a.state.Upper
		if a.state.Current != nil {
			a.routes, e = a.validateFixed(a.state.Snapshot, a.state.Current, a.state.FixedProof)
			if e != nil {
				return e
			}
			if _, e = a.engine.Apply(a.routes, true, nil); e != nil {
				return e
			}
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	updates := make(chan protocol.Reply, 1)
	defer a.client.CloseIdleConnections()
	child, cancel := context.WithCancel(ctx)
	finished := make(chan struct{})
	defer func() { cancel(); <-finished }()
	go func() { defer close(finished); a.measure(child, updates) }()
	halted := false
	readyReported := false
	backoff := time.Second
	for ctx.Err() == nil {
		if a.state.Current != nil && len(a.engine.Issues(a.routes)) > 0 {
			if missing, err := a.engine.Apply(a.routes, true, nil); err != nil || len(missing) > 0 {
				log.Printf("recover ports=%v err=%v", missing, err)
			}
		}
		if halted {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(5 * time.Second):
				continue
			}
		}
		r, again, err := a.step(ctx)
		wait := syncInterval
		if err != nil {
			log.Print(err)
			if errors.Is(err, fatal) {
				cancel()
				halted = true
				continue
			}
			wait = backoff
			backoff = min(30*time.Second, backoff*2)
		} else {
			backoff = time.Second
			select {
			case updates <- r:
			default:
			}
			if again {
				continue
			}
			// 升级脚本只认本次启动后主控确认的就绪状态，不能把离线恢复当作同步成功。
			if !readyReported && a.state.Current != nil && a.state.Current.Rev == r.Desired &&
				a.state.Rejected == nil && r.Hash == "" && len(a.engine.Issues(a.routes)) == 0 {
				log.Print("initial sync ready")
				readyReported = true
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait + time.Duration(rand.IntN(200))*time.Millisecond):
		}
	}
	return nil
}
