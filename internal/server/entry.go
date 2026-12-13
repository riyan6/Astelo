package server

import (
	"astral/internal/protocol"
	"strings"
)

// 固定线路的外部入口和监听位置即使暂时没有规则，也不应被其他线路占用。
func (t tx) otherMapping(id, host string, port int) bool {
	return t.scan("select 1 from lines where id<>? and ((host=? and listen_port=?) or (entry_host=? and entry_port=?))", []any{id, host, port, host, port}, new(int))
}

func (t tx) validateLine(l *Line) {
	l.validate()
	l.Type = clean(l.Type, 100)
	l.EntryHost = strings.TrimSpace(l.EntryHost)
	if t.scan(`select 1 from exits x join lines l on l.uid=x.local_line_uid where
 (l.id=? and x.host<>?) or (l.id<>? and x.host=?) or (x.host=? and x.port=?)`,
		[]any{l.ID, l.Host, l.ID, l.Host, l.Host, l.ListenPort}, new(int)) {
		fail(409, "LOCAL_SERVICE_IN_USE", "本机落地已关联此 VPS，请核对地址和监听端口")
	}
	if l.ListenPort != 0 {
		t.reserved(func(_ string, h string, r protocol.Route) bool {
			return h == l.Host && r.LocalLine != "" && r.Port == l.ListenPort
		})
	}
	if l.EntryHost == "" && l.EntryPort == 0 && l.ListenPort == 0 {
		// 修改直连线路地址时，也不能把已有监听移到其他线路预留的端口。
		if t.scan(`select 1 from rules r join lines l on l.id<>r.line_id
            where r.line_id=? and ((l.host=? and l.listen_port=r.port) or (l.entry_host=? and l.entry_port=r.port))`, []any{l.ID, l.Host, l.Host}, new(int)) {
			fail(409, "LISTENER_CONFLICT", "新地址的端口已有固定映射")
		}
		return
	}
	l.EntryHost = protocol.Host(l.EntryHost)
	require(l.EntryHost != "" && l.EntryPort >= 1 && l.EntryPort <= 65535 && l.ListenPort >= 1 && l.ListenPort <= 65535, "请完整填写入口地址、入口端口和监听端口，端口范围为 1–65535")
	if t.scan("select 1 from rules where line_id=? and port<>?", []any{l.ID, l.ListenPort}, new(int)) {
		fail(409, "LISTENER_IN_USE", "现有规则使用了其他端口，请先处理原转发")
	}
	if t.scan("select 1 from exits where protocol='TCP' and host=? and port=?", []any{l.EntryHost, l.EntryPort}, new(int)) {
		fail(409, "ENTRY_CONFLICT", "入口地址与端口不能与落地端点相同")
	}
	for _, ep := range []struct {
		host string
		port int
	}{{l.Host, l.ListenPort}, {l.EntryHost, l.EntryPort}} {
		if t.otherMapping(l.ID, ep.host, ep.port) || t.scan("select 1 from rules where line_id<>? and line_host=? and port=?", []any{l.ID, ep.host, ep.port}, new(int)) {
			fail(409, "LISTENER_CONFLICT", "入口或监听端口已被其他线路占用")
		}
	}
}
