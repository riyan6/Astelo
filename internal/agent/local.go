package agent

import (
	"astral/internal/protocol"
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (a *Agent) allowedLocal(t protocol.Target) bool {
	return a.localEndpoint(t) && slices.Contains(a.LocalServices, protocol.LocalService{Host: t.Host, Port: t.Port})
}

func (a *Agent) localEndpoint(t protocol.Target) bool {
	svc := protocol.LocalService{Host: t.Host, Port: t.Port}
	if t.LocalLine == "" || t.LocalLine != a.Line || !svc.Valid() || t.Host == a.control {
		return false
	}
	for _, p := range a.Ports {
		if t.Port >= p[0] && t.Port <= p[1] {
			return false
		}
	}
	return true
}

func (a *Agent) validateLocalConfig(u *url.URL) error {
	if len(a.LocalServices) == 0 {
		return nil
	}
	if !protocol.ValidServices(a.LocalServices) {
		return errors.New("invalid localServices: use up to 16 exact public hosts and service ports, excluding 22 and 8080")
	}
	control := strings.TrimSuffix(a.control, ".")
	port, _ := strconv.Atoi(u.Port())
	for _, svc := range a.LocalServices {
		if svc.Host == control || (port != 443 && svc.Port == port) || !a.allowedLocal(protocol.Target{Host: svc.Host, Port: svc.Port, LocalLine: a.Line}) {
			return errors.New("local service conflicts with control server or allowed listener")
		}
	}
	// 本机授权只适用于独立入口 VPS；管理机不应部署在本机。仅检查控制端，不用 DNS 决定本机目标。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", control)
	if err != nil || len(ips) == 0 {
		return errors.New("cannot verify separate control server for local services")
	}
	for _, ip := range ips {
		if !ip.Unmap().IsGlobalUnicast() {
			return errors.New("local services require a separate control server")
		}
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	for _, ip := range ips {
		for _, svc := range a.LocalServices {
			if svc.Host == ip.Unmap().String() {
				return errors.New("local service host resolves to control server")
			}
		}
		for _, l := range local {
			if x, ok := l.(*net.IPNet); ok && x.IP.Equal(net.IP(ip.AsSlice())) {
				return errors.New("local services require a separate control server")
			}
		}
	}
	return nil
}
