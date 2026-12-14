package server

import (
	"astral/internal/protocol"
	"database/sql"
	"strings"
)

func (t tx) saveAdditional(l Line) {
	t.exec("delete from additional_mappings where line_id=?", l.ID)
	for _, m := range l.Additional {
		t.exec("insert into additional_mappings(line_id,entry_host,entry_port,listen_port,type) values(?,?,?,?,?)", l.ID, m.EntryHost, m.EntryPort, m.ListenPort, m.Type)
	}
}

// 固定线路的外部入口和监听位置即使暂时没有规则，也不应被其他线路占用。
func (t tx) otherMapping(id, host string, port int) bool {
	return t.scan("select 1 from line_mappings where id<>? and ((host=? and listen_port=?) or (entry_host=? and entry_port=?))", []any{id, host, port, host, port}, new(int))
}

func (t tx) validateLine(l *Line) {
	l.validate()
	l.Type = clean(l.Type, 100)
	if t.scan(`select 1 from exit_profiles p left join lines l on l.uid=p.local_line_uid where
 (l.id=? and p.host<>?) or (p.host=? and (l.id is null or l.id<>?))`, []any{l.ID, l.Host, l.Host, l.ID}, new(int)) {
		fail(409, "LOCAL_SERVICE_IN_USE", "已配置的落地协议与此线路地址冲突")
	}
	l.EntryHost = strings.TrimSpace(l.EntryHost)
	if t.scan(`select 1 from exits x join lines l on l.uid=x.local_line_uid where
        (l.id=? and x.host<>?) or (l.id<>? and x.host=?)`, []any{l.ID, l.Host, l.ID, l.Host}, new(int)) {
		fail(409, "LOCAL_SERVICE_IN_USE", "本机落地已关联此 VPS，请核对地址和监听端口")
	}
	if l.EntryHost == "" && l.EntryPort == 0 && l.ListenPort == 0 {
		require(len(l.Additional) == 0, "请先填写第一组入口映射")
		if t.scan(`select 1 from rules r join line_mappings l on l.id<>r.line_id
            where r.line_id=? and ((l.host=? and l.listen_port=r.port) or (l.entry_host=? and l.entry_port=r.port))`, []any{l.ID, l.Host, l.Host}, new(int)) {
			fail(409, "LISTENER_CONFLICT", "新地址的端口已有固定映射")
		}
		return
	}
	require(len(l.Additional) < 256, "每条线路最多 256 组映射")
	all := append([]EntryMapping{{EntryHost: l.EntryHost, EntryPort: l.EntryPort, ListenPort: l.ListenPort, Type: l.Type}}, l.Additional...)
	occupied := map[string]int{}
	ports := map[int]bool{}
	for i := range all {
		m := &all[i]
		m.EntryHost = protocol.Host(m.EntryHost)
		require(m.EntryHost != "" && m.EntryPort >= 1 && m.EntryPort <= 65535 && m.ListenPort >= 1 && m.ListenPort <= 65535, "请完整填写入口地址、入口端口和监听端口，端口范围为 1–65535")
		if i > 0 && m.Type != "" {
			m.Type = requiredProxyType(m.Type)
		}
		if t.scan("select 1 from exits where local_line_uid is not null and host=? and port=?", []any{l.Host, m.ListenPort}, new(int)) {
			fail(409, "LOCAL_SERVICE_IN_USE", "监听端口与本机落地冲突")
		}
		if t.scan("select 1 from exits where protocol='TCP' and host=? and port=?", []any{m.EntryHost, m.EntryPort}, new(int)) {
			fail(409, "ENTRY_CONFLICT", "入口地址与端口不能与落地端点相同")
		}
		for _, ep := range []struct {
			host string
			port int
		}{{l.Host, m.ListenPort}, {m.EntryHost, m.EntryPort}} {
			if t.scan("select 1 from exit_profiles where host=? and port=?", []any{ep.host, ep.port}, new(int)) {
				fail(409, "ENTRY_CONFLICT", "入口或监听端口与落地协议冲突")
			}
			key := protocol.Address(ep.host, ep.port)
			if owner, ok := occupied[key]; ok && owner != i {
				fail(409, "LISTENER_CONFLICT", "同一入口端点或监听端口不能重复："+key)
			}
			occupied[key] = i
			if t.otherMapping(l.ID, ep.host, ep.port) || t.scan("select 1 from rules where line_id<>? and line_host=? and port=?", []any{l.ID, ep.host, ep.port}, new(int)) {
				fail(409, "LISTENER_CONFLICT", "入口或监听端口已被其他线路占用")
			}
		}
		ports[m.ListenPort] = true
	}
	t.each("select port from rules where line_id=?", []any{l.ID}, func(r *sql.Rows) {
		var p int
		check(r.Scan(&p))
		if !ports[p] {
			fail(409, "LISTENER_IN_USE", "现有转发使用了未列出的端口，请保留对应映射或先移除转发")
		}
	})
	t.reserved(func(id, h string, r protocol.Route) bool {
		_, held := occupied[protocol.Address(h, r.Listen)]
		return (h == l.Host && r.LocalLine != "" && ports[r.Port]) || (held && !strings.EqualFold(id, l.ID))
	})
	l.EntryHost = all[0].EntryHost
	copy(l.Additional, all[1:])
}
