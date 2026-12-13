package agent

import (
	"astral/internal/forward"
	"astral/internal/protocol"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"testing"
	"time"
)

func TestPublicInterfacePolicy(t *testing.T) {
	ip := netip.MustParseAddr("11.22.33.44")
	control := netip.MustParseAddr("11.22.33.45")
	addr := func(ip netip.Addr) net.Addr { return &net.IPNet{IP: net.IP(ip.AsSlice())} }
	iface := []net.Addr{addr(ip)}
	own := []netip.Addr{ip}
	ctl := []netip.Addr{control}
	if !verifiedPublicIP(ip, own, ctl, iface) {
		t.Fatal("own public address rejected")
	}
	for _, v := range []string{"127.0.0.1", "::1", "10.0.0.2", "169.254.169.254", "100.64.0.1", "168.63.129.16", "203.0.113.42", "2001:db8::1", "fd00::1", "::ffff:127.0.0.1"} {
		bad := netip.MustParseAddr(v)
		if verifiedPublicIP(ip, []netip.Addr{ip, bad}, ctl, iface) || verifiedPublicIP(bad, []netip.Addr{bad}, ctl, []net.Addr{addr(bad)}) || verifiedPublicIP(ip, own, []netip.Addr{control, bad}, iface) {
			t.Fatal("prohibited IP", v)
		}
	}
	if verifiedPublicIP(ip, nil, ctl, iface) || verifiedPublicIP(ip, own, nil, iface) || verifiedPublicIP(ip, own, ctl, nil) || verifiedPublicIP(ip, []netip.Addr{ip, control}, ctl, iface) || verifiedPublicIP(ip, own, ctl, append(iface, addr(control))) || verifiedPublicIP(ip, own, own, iface) {
		t.Fatal("ambiguous or co-hosted service")
	}
	a := Agent{Config: Config{Listen: ip.String(), ServerURL: "https://" + control.String() + ":8443", Line: "L", Ports: [][2]int{{10000, 11000}}}, control: control.String()}
	for _, host := range []string{ip.String(), "entry.example"} {
		svc := protocol.Target{LocalLine: "L", Host: host, Port: 443}
		if p, ok := a.directCandidate(svc); !ok || p != ip {
			t.Fatal("own host denied", host)
		}
		for _, port := range []int{22, 8080, 8443, 10000, 10500, 11000} {
			svc.Port = port
			if _, ok := a.directCandidate(svc); ok {
				t.Fatal("conflicting port", port)
			}
		}
	}
	for _, target := range []protocol.Target{{LocalLine: "M", Host: ip.String(), Port: 443}, {LocalLine: "L", Host: "11.22.33.46", Port: 443}, {LocalLine: "L", Host: "127.0.0.1", Port: 443}, {Host: ip.String(), Port: 443}} {
		if _, ok := a.directCandidate(target); ok {
			t.Fatal("mismatched owner or address")
		}
	}
}

type syntheticSync func(*http.Request) (*http.Response, error)

func (f syntheticSync) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// 此用例只在无外部路由的独立网络命名空间中运行。控制面只在内存中交互。
func TestPublicInterfaceRoute(t *testing.T) {
	ip, controller := os.Getenv("ASTELO_TEST_PUBLIC_IP"), os.Getenv("ASTELO_TEST_CONTROL_IP")
	if ip == "" && controller == "" {
		t.Skip("requires isolated public-address network fixture")
	}
	if ip != "11.22.33.44" || controller != "11.22.33.45" {
		t.Fatal("test namespace addresses do not match")
	}
	exercisePublicService(t, ip, controller, ip)
}

func TestSameHostPublicTransport(t *testing.T) {
	// 受限容器中不创建公网接口，用回环承载完整 TCP 读写；真实接口校验由独立 namespace 覆盖。
	exercisePublicService(t, "11.22.33.44", "11.22.33.45", "127.0.0.1")
}

func exercisePublicService(t *testing.T, ip, controller, transport string) {
	listen := func() *net.TCPListener {
		l, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(transport)})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { l.Close() })
		return l
	}
	port := func(l *net.TCPListener) int { return l.Addr().(*net.TCPAddr).Port }
	service, ingress, closed := listen(), listen(), listen()
	defer service.Close()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	a := Agent{Config: Config{StateDir: t.TempDir(), Listen: ip, Line: "L", Binding: "B", Ports: [][2]int{{port(ingress), port(ingress)}}, Deny: []string{ip, controller}, ServerURL: "https://" + controller}, control: controller, key: pub}
	a.resolve = a.addresses
	if ip != transport {
		a.resolve = func(_ context.Context, tgt protocol.Target) ([]netip.Addr, error) {
			if _, ok := a.directCandidate(tgt); !ok || !tgt.Approved(a.key) {
				return nil, denied
			}
			return []netip.Addr{netip.MustParseAddr(transport)}, nil
		}
	}
	a.engine = forward.New(transport, a.dial, 8, 4)
	defer a.engine.Stop(time.Second)
	ingress.Close()
	var version int64 = 1
	targetPort := port(service)
	var rejected string
	a.client = &http.Client{Transport: syntheticSync(func(r *http.Request) (*http.Response, error) {
		var req protocol.Report
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if len(req.LocalServices) != 0 {
			t.Fatal("unexpected legacy config")
		}
		if req.Rejected != nil {
			rejected = req.Rejected.Code
		}
		target := protocol.Target{LocalLine: a.Line, Host: ip, Port: targetPort, UID: "X", ID: "X", Rev: version}
		target.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, target.Message()))
		raw, _ := json.Marshal(protocol.Snapshot{Schema: 1, Line: a.Line, Rev: version, Routes: []protocol.Route{{Listen: port(ingress), Rule: "R", Epoch: version, Target: target}}})
		out, _ := json.Marshal(protocol.Reply{Binding: a.Binding, Line: a.Line, Desired: version, Snapshot: raw, Hash: protocol.Hash(raw)})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(out))}, nil
	})}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, again, err := a.step(ctx); err != nil || !again || a.state.Current == nil || a.state.Current.Rev != 1 {
		t.Fatal("direct service was not applied", err, a.state.Rejected)
	}
	service.SetDeadline(time.Now().Add(2 * time.Second))
	first, err := service.Accept()
	if err != nil {
		t.Fatal("missing exact preflight", err)
	}
	first.Close()
	if err := a.checkNewServices(ctx, a.routes); err != nil {
		t.Fatal("unchanged endpoint", err)
	}
	// 新端口不可达时保留已有路由与监听，并在下一次上报明确错误。
	version = 2
	targetPort = port(closed)
	closed.Close()
	if _, again, err := a.step(ctx); err != nil || !again || a.state.Rejected == nil || a.state.Current.Rev != 1 {
		t.Fatal("bad switch replaced known-good state", err)
	}
	if _, err := a.report(ctx, nil); err != nil || rejected != localUnreachable.Error() {
		t.Fatal("missing rejection ACK", rejected, err)
	}
	c, err := net.DialTimeout("tcp4", ingress.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	incoming, err := service.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer incoming.Close()
	if incoming.RemoteAddr().(*net.TCPAddr).IP.String() != transport {
		t.Fatal("wrong source")
	}
	if _, err := io.WriteString(incoming, "still-live"); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, len("still-live"))
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "still-live" {
		t.Fatal("original route not retained", err)
	}
}
