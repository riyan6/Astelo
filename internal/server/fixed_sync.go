package server

import (
	"astral/internal/protocol"
	"crypto/ed25519"
	"strconv"
	"strings"
)

// 旧客户端严格解码响应。只有支持此字段的新版本、面板安装的固定线路才能收到证明。
func fixedSync(version string) bool {
	if version == "v0.1.0" {
		return true
	}
	suffix, ok := strings.CutPrefix(version, "v0.1.0-beta.")
	n, err := strconv.Atoi(suffix)
	return ok && err == nil && n >= 11 && strconv.Itoa(n) == suffix
}

func (t tx) proveFixed(r *protocol.Reply, version string) {
	if len(r.Snapshot) == 0 || !fixedSync(version) || len(t.signingKey) != ed25519.PrivateKeySize {
		return
	}
	if !t.scan(`select 1 from agents a join lines l on l.uid=a.line_uid
        where a.panel_enrolled and a.binding_id=? and l.uid=? and l.listen_port<>0 and l.desired_rev=?
        and not exists (select 1 from rules r where r.line_id=l.id and r.enabled
            and not exists (select 1 from line_mappings m where m.id=r.line_id and m.listen_port=r.port))`,
		[]any{r.Binding, r.Line, r.Desired}, new(int)) {
		return
	}
	r.FixedProof = enc.EncodeToString(ed25519.Sign(t.signingKey, protocol.FixedMessage(r.Line, r.Binding, r.Hash)))
}
