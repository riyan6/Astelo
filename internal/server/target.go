package server

import (
	"astral/internal/protocol"
	"bytes"
	"crypto/ed25519"
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// SetSigningKey 仅在启动时调用。旧入口固定的公钥必须与凭据匹配，不生成替代密钥。
func (s *Server) SetSigningKey(pub ed25519.PublicKey, key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize || !bytes.Equal(ed25519.NewKeyFromSeed(key[:ed25519.SeedSize]), key) || !bytes.Equal(key[ed25519.SeedSize:], pub) {
		return errors.New("invalid signing credential or publicKey mismatch")
	}
	s.signingKey = bytes.Clone(key)
	return nil
}

var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
}

// 不在管理机代拨或解析 DNS。Agent 在每次实际连接前核验全部解析结果。
func publicHost(host string) bool {
	if host == "" || protocol.Host(host) != host {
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

// 在写入落地或首次启用旧落地的事务中签名，只处理数据库中的规范化记录。
func (t tx) signExit(id string) {
	var a protocol.Target
	require(t.scan("select uid,id,endpoint_rev,host,port from exits where id=? and protocol='TCP' and signature=''", []any{id}, &a.UID, &a.ID, &a.Rev, &a.Host, &a.Port), "TCP 落地不存在或版本有误")
	u, err := url.Parse(t.origin)
	if err != nil || u.Hostname() == "" || strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), a.Host) || !publicHost(a.Host) || t.scan("select 1 from lines where host=? or (entry_host=? and entry_port=?)", []any{a.Host, a.Host, a.Port}, new(int)) {
		fail(422, "TARGET_DENIED", "请填写公网 IP 或完整域名，不能使用管理机或入口地址")
	}
	require(protocol.ID.MatchString(a.ID) && protocol.ID.MatchString(a.UID) && a.Rev > 0 && a.Port > 0 && a.Port <= 65535, "落地记录无效")
	if len(t.signingKey) != ed25519.PrivateKeySize {
		fail(503, "SIGNING_UNAVAILABLE", "管理服务缺少签名凭据")
	}
	sig := enc.EncodeToString(ed25519.Sign(t.signingKey, a.Message()))
	t.exec("update exits set signature=? where uid=?", sig, a.UID)
}
