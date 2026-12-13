package server

import (
	"astral/internal/approval"
	"astral/internal/protocol"
	"net/url"
	"strings"
)

// 签名原文来自事务内的数据库记录，不接收浏览器给出的签名或待签字节。
func (t tx) approvalTarget(id string) protocol.Target {
	var a protocol.Target
	if !t.scan("select uid,id,endpoint_rev,host,port,signature from exits where id=?", []any{id}, &a.UID, &a.ID, &a.Rev, &a.Host, &a.Port, &a.Signature) {
		fail(404, "NOT_FOUND", "落地不存在")
	}
	return a
}

func (t tx) approveExit(id string, b []byte) M {
	if !t.approver.Enabled() {
		fail(403, "PANEL_APPROVAL_DISABLED", "未启用面板审核，请检查管理机签名服务")
	}
	var req struct {
		Host   string `json:"host"`
		Port   int    `json:"port"`
		Rev    int64  `json:"endpointRev"`
		Digest string `json:"digest"`
	}
	decode(b, &req)
	a := t.approvalTarget(id)
	if id != a.ID || a.Signature != "" || req.Host != a.Host || req.Port != a.Port || req.Rev != a.Rev || req.Digest != protocol.Hash(a.Message()) {
		fail(409, "TARGET_CHANGED", "落地已变更或已审核，请刷新后重新核对")
	}
	if !t.scan("select 1 from exits where uid=? and protocol='TCP'", []any{a.UID}, new(int)) {
		fail(422, "UNSUPPORTED_PROTOCOL", "仅 TCP 落地需要审核")
	}
	u, err := url.Parse(t.origin)
	if err != nil || u.Hostname() == "" || strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), a.Host) || !approval.PublicHost(a.Host) ||
		t.scan("select 1 from lines where host=?", []any{a.Host}, new(int)) {
		fail(422, "TARGET_DENIED", "仅可审核公网 IP 或完整域名，不能使用管理机或入口地址")
	}
	signature, err := t.approver.Sign(a)
	if err != nil {
		fail(503, "SIGNER_UNAVAILABLE", "签名服务不可用或公钥不匹配，落地仍待审核")
	}
	t.exec("update exits set signature=? where uid=?", signature, a.UID)
	t.exec("update config_meta set revision=revision+1,catalog_rev=catalog_rev+1")
	t.exec("update refresh_lines set state='cancelled' where state='pending'")
	return publish(t, "面板批准落地", a.ID+" "+protocol.Address(a.Host, a.Port), "")
}
