package agent

import (
	"astral/internal/protocol"
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

var (
	localAddressDenied = errors.New("LOCAL_ADDRESS_DENIED")
	localUnreachable   = errors.New("LOCAL_SERVICE_UNREACHABLE")
)

// 新路径只认本机实际监听的公网地址；旧 localServices 项由单独分支处理。
// 静态校验不能依赖 DNS，避免控制端或解析暂时离线时影响原有快照恢复。
func (a *Agent) directCandidate(t protocol.Target) (netip.Addr, bool) {
	ip, e := netip.ParseAddr(a.Listen)
	u, err := url.Parse(a.ServerURL)
	if e != nil || err != nil || u.Scheme != "https" || a.control == "" || !strings.EqualFold(u.Hostname(), a.control) ||
		!a.localEndpoint(t) || !protocol.PublicHost(ip.Unmap().String()) {
		return netip.Addr{}, false
	}
	ip = ip.Unmap()
	if hostIP, e := netip.ParseAddr(t.Host); e == nil && hostIP.Unmap() != ip {
		return netip.Addr{}, false
	}
	cp, _ := strconv.Atoi(u.Port())
	if t.Host == strings.TrimSuffix(a.control, ".") || (cp != 443 && cp == t.Port) {
		return netip.Addr{}, false
	}
	return ip, true
}

// 全部 A/AAAA 记录必须等于已配置的单一公网地址，且该地址此刻仍在本机上。
// 控制端解析失败、混入非公网地址，或与本机任一接口重合，均不提供同机直连。
func verifiedPublicIP(ip netip.Addr, targets, controls []netip.Addr, interfaces []net.Addr) bool {
	if !ip.IsValid() || !protocol.PublicHost(ip.String()) || len(targets) == 0 || len(controls) == 0 {
		return false
	}
	for _, p := range targets {
		if p.Unmap() != ip {
			return false
		}
	}
	local := map[netip.Addr]bool{}
	for _, item := range interfaces {
		if v, ok := item.(*net.IPNet); ok {
			if addr, ok := netip.AddrFromSlice(v.IP); ok {
				local[addr.Unmap()] = true
			}
		}
	}
	if !local[ip] {
		return false
	}
	for _, p := range controls {
		if !p.IsValid() || !protocol.PublicHost(p.Unmap().String()) || local[p.Unmap()] {
			return false
		}
	}
	return true
}

func (a *Agent) directIP(ctx context.Context, t protocol.Target) ([]netip.Addr, error) {
	ip, ok := a.directCandidate(t)
	if !ok {
		return nil, denied
	}
	// 标准安装的主控还可能通过 CDN 访问，不能只靠 DNS 判断是否同机。
	for _, name := range []string{"/etc/astelo/server.json", "/opt/astelo/astelo-server"} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			return nil, denied
		}
	}
	targets, err := net.DefaultResolver.LookupNetIP(ctx, "ip", t.Host)
	if err != nil {
		return nil, denied
	}
	controls, err := net.DefaultResolver.LookupNetIP(ctx, "ip", a.control)
	if err != nil {
		return nil, denied
	}
	interfaces, err := net.InterfaceAddrs()
	if err != nil || !verifiedPublicIP(ip, targets, controls, interfaces) {
		return nil, denied
	}
	return []netip.Addr{ip}, nil
}

// 已校验的同机公网目标同时固定源地址和目的地址，拨号时不再解析域名。
func connect(ctx context.Context, t protocol.Target, ip netip.Addr) (net.Conn, error) {
	return connectTransport(ctx, t, ip, "tcp")
}

func connectTransport(ctx context.Context, t protocol.Target, ip netip.Addr, network string) (net.Conn, error) {
	d := net.Dialer{KeepAlive: 15 * time.Second}
	if t.LocalLine != "" && !ip.IsLoopback() {
		if network == "udp" {
			d.LocalAddr = &net.UDPAddr{IP: net.IP(ip.AsSlice())}
		} else {
			d.LocalAddr = &net.TCPAddr{IP: net.IP(ip.AsSlice())}
		}
	}
	return d.DialContext(ctx, network, protocol.Address(ip.String(), t.Port))
}

// 切换前仅预检新增的本机端点。同一端口正在使用或多条规则复用时不重复拨号。
// 失败交给现有整版拒绝和重试机制，避免无意中用不可达的服务替换正常路由。
func (a *Agent) checkNewServices(parent context.Context, routes []protocol.Route) error {
	used := map[protocol.LocalService]bool{}
	for _, r := range a.routes {
		if r.LocalLine == a.Line {
			used[protocol.LocalService{Host: r.Host, Port: r.Port}] = true
		}
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	for _, r := range routes {
		svc := protocol.LocalService{Host: r.Host, Port: r.Port}
		if r.LocalLine == "" || a.allowedLocal(r.Target) || used[svc] {
			continue
		}
		ips, err := a.resolve(ctx, r.Target)
		if err != nil || len(ips) != 1 {
			return localAddressDenied
		}
		c, err := connect(ctx, r.Target, ips[0])
		if err != nil {
			return localUnreachable
		}
		c.Close()
		used[svc] = true
	}
	return nil
}
