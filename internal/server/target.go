package server

import (
	"astral/internal/protocol"
	"bytes"
	"crypto/ed25519"
	"errors"
	"net/url"
	"strings"
)

// SetSigningKey 仅在启动时调用。旧入口固定的公钥必须与凭据匹配，不生成替代密钥。
func (s *Server) SetSigningKey(pub ed25519.PublicKey, key ed25519.PrivateKey) error {
	if len(key) != ed25519.PrivateKeySize || !bytes.Equal(ed25519.NewKeyFromSeed(key[:ed25519.SeedSize]), key) || !bytes.Equal(key[ed25519.SeedSize:], pub) {
		return errors.New("invalid signing credential or publicKey mismatch")
	}
	// 在接收请求之前检查数据库与原密钥是否成对，拒绝部分解密或静默重置。
	if err := s.transact(func(t tx) {
		t.signingKey = key
		t.profiles()
		t.directNodes()
		t.clashState()
	}); err != nil {
		return err
	}
	s.signingKey = bytes.Clone(key)
	return nil
}

func publicHost(host string) bool { return protocol.PublicHost(host) }

// 在写入落地或首次启用旧落地的事务中签名，只处理数据库中的规范化记录。
func (t tx) signExit(id string) {
	var a protocol.Target
	require(t.scan("select uid,id,endpoint_rev,host,port from exits where id=? and protocol='TCP' and signature=''", []any{id}, &a.UID, &a.ID, &a.Rev, &a.Host, &a.Port), "TCP 落地不存在或版本有误")
	t.signTarget(&a, false)
	t.exec("update exits set signature=?,local_line_uid=nullif(?,'') where uid=?", a.Signature, a.LocalLine, a.UID)
}
func (t tx) signTarget(a *protocol.Target, profile bool) {
	u, err := url.Parse(t.origin)
	if err != nil || u.Hostname() == "" || strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), a.Host) || !publicHost(a.Host) || t.scan("select 1 from line_mappings where entry_host=? and entry_port=?", []any{a.Host, a.Port}, new(int)) {
		fail(422, "TARGET_DENIED", "请填写公网 IP 或完整域名，不能使用管理机或外部入口端点")
	}
	require(protocol.ID.MatchString(a.ID) && protocol.ID.MatchString(a.UID) && a.Rev > 0 && a.Port > 0 && a.Port <= 65535, "落地记录无效")
	if len(t.signingKey) != ed25519.PrivateKeySize {
		fail(503, "SIGNING_UNAVAILABLE", "管理服务缺少签名凭据")
	}
	t.scopeTarget(a, u, profile)
	a.Signature = enc.EncodeToString(ed25519.Sign(t.signingKey, a.Message()))
}
