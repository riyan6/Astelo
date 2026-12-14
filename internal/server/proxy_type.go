package server

import (
	"database/sql"
	"strings"
)

// 线路类型是用户声明的代理协议，与实际传输层 TCP/UDP 及兼容组分别校验。
// 未分类、旧线路产品名和 IP 类别不推断协议，两个未知值也不互相匹配。
func proxyType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ss", "shadowsocks":
		return "Shadowsocks"
	case "vless":
		return "VLESS"
	}
	return ""
}

func requiredProxyType(raw string) string {
	p := proxyType(raw)
	if p == "" {
		fail(422, "PROXY_TYPE_REQUIRED", "请选择线路类型：Shadowsocks 或 Vless")
	}
	return p
}

func checkPair(line, exit string, allowUnclassified bool) {
	l, x := proxyType(line), proxyType(exit)
	if l == "" || x == "" {
		if !allowUnclassified {
			fail(422, "PROXY_TYPE_REQUIRED", "请先补齐入口和落地的线路类型")
		}
		return
	}
	if l != x {
		fail(422, "PROXY_TYPE_MISMATCH", "入口与落地的线路类型不一致")
	}
}

// 逐端补录旧分类时允许对端尚未填写；更换实际转发地址时不能借此绕过匹配。
func (t tx) checkActivePairs(lineID, exitID string, strict bool) {
	t.each(`select coalesce(m.type,l.type),x.ip_type from rules r join lines l on l.id=r.line_id
        left join additional_mappings m on m.line_id=r.line_id and m.listen_port=r.port
		join exits x on x.id=r.exit_id where r.enabled and (l.id=? or x.id=?) and not exists(select 1 from rule_profiles rp where rp.rule_id=r.id)`,
		[]any{lineID, exitID}, func(row *sql.Rows) {
			var line, exit string
			check(row.Scan(&line, &exit))
			checkPair(line, exit, !strict)
		})
}
