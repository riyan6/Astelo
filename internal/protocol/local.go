package protocol

import (
	"net/netip"
	"strings"
)

var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
}

// 不在管理机代拨或解析 DNS。Agent 在每次实际连接前核验全部解析结果。
func PublicHost(host string) bool {
	if host == "" || Host(host) != host {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || host == "168.63.129.16" {
			return false
		}
		for _, p := range excluded {
			if p.Contains(ip) {
				return false
			}
		}
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".home.arpa", ".onion", ".invalid"} {
		if strings.HasSuffix("."+host, suffix) {
			return false
		}
	}
	return strings.Contains(host, ".")
}

// 本机服务只能是当前入口在本地逐项授权的精确地址端口，没有网段、端口范围或任意主机。
type LocalService struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

func (s LocalService) Valid() bool {
	return PublicHost(s.Host) && s.Port > 0 && s.Port <= 65535 && s.Port != 22 && s.Port != 8080
}
func ValidServices(services []LocalService) bool {
	if len(services) > 16 {
		return false
	}
	seen := map[LocalService]bool{}
	for _, svc := range services {
		if !svc.Valid() || seen[svc] {
			return false
		}
		seen[svc] = true
	}
	return true
}
