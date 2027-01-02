package server

import (
	"astral/internal/protocol"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

type Asset struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Region   string `json:"region"`
	Provider string `json:"provider"`
	Host     string `json:"host"`
	Expires  string `json:"expires"`
	Remark   string `json:"remark"`
}
type EntryMapping struct {
	EntryHost  string `json:"entryHost"`
	EntryPort  int    `json:"entryPort"`
	ListenPort int    `json:"listenPort"`
	Type       string `json:"type"`
}
type Line struct {
	Additional []EntryMapping `json:"additionalMappings,omitempty"`
	Asset
	Type       string `json:"type"`
	EntryHost  string `json:"entryHost,omitempty"`
	EntryPort  int    `json:"entryPort,omitempty"`
	ListenPort int    `json:"listenPort,omitempty"`
}
type Exit struct {
	Asset
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	IPType   string `json:"ipType"`
	Group    string `json:"compatGroup"`
}
type Rule struct {
	UDP        *bool    `json:"udp,omitempty"`
	Name       string   `json:"name,omitempty"`
	ProfileID  string   `json:"profileId,omitempty"`
	ProfileIDs []string `json:"profileIds,omitempty"`
	ID         string   `json:"id"`
	Line       string   `json:"lineId"`
	Exit       string   `json:"exitId"`
	Port       int      `json:"port"`
	Enabled    *bool    `json:"enabled"`
	Remark     string   `json:"remark"`
	Group      string   `json:"compatGroup"`
}
type Backup struct {
	Schema int    `json:"schemaVersion"`
	Lines  []Line `json:"lines"`
	Exits  []Exit `json:"exits"`
	Rules  []Rule `json:"rules"`
}

func (t tx) revision() int64 {
	var v int64
	t.scan("select revision from config_meta", nil, &v)
	return v
}
func (t tx) backup() Backup {
	b := Backup{2, []Line{}, []Exit{}, []Rule{}}
	t.each("select id,name,region,provider,host,expires,remark,type,entry_host,entry_port,listen_port from lines order by rowid", nil, func(r *sql.Rows) {
		var l Line
		check(r.Scan(&l.ID, &l.Name, &l.Region, &l.Provider, &l.Host, &l.Expires, &l.Remark, &l.Type, &l.EntryHost, &l.EntryPort, &l.ListenPort))
		b.Lines = append(b.Lines, l)
	})
	index := map[string]int{}
	for i, l := range b.Lines {
		index[l.ID] = i
	}
	t.each("select l.id,m.entry_host,m.entry_port,m.listen_port,m.type from additional_mappings m join lines l on l.id=m.line_id order by m.rowid", nil, func(r *sql.Rows) {
		var id string
		var m EntryMapping
		check(r.Scan(&id, &m.EntryHost, &m.EntryPort, &m.ListenPort, &m.Type))
		l := &b.Lines[index[id]]
		l.Additional = append(l.Additional, m)
	})
	t.each("select id,name,region,provider,host,expires,remark,port,protocol,ip_type,compat_group from exits order by rowid", nil, func(r *sql.Rows) {
		var x Exit
		check(r.Scan(&x.ID, &x.Name, &x.Region, &x.Provider, &x.Host, &x.Expires, &x.Remark, &x.Port, &x.Protocol, &x.IPType, &x.Group))
		b.Exits = append(b.Exits, x)
	})
	t.each("select id,line_id,exit_id,port,enabled,remark,compat_group,name,udp from rules order by rowid", nil, func(r *sql.Rows) {
		var a Rule
		var udp bool
		check(r.Scan(&a.ID, &a.Line, &a.Exit, &a.Port, &a.Enabled, &a.Remark, &a.Group, &a.Name, &udp))
		if udp {
			a.UDP = &udp
		}
		b.Rules = append(b.Rules, a)
	})
	byRule := map[string]*Rule{}
	for i := range b.Rules {
		byRule[b.Rules[i].ID] = &b.Rules[i]
	}
	t.each("select r.id,rp.profile_id from rule_profiles rp join rules r on r.id=rp.rule_id order by rp.rule_id,rp.position", nil, func(row *sql.Rows) {
		var id, p string
		check(row.Scan(&id, &p))
		a := byRule[id]
		if len(a.ProfileIDs) == 0 {
			a.ProfileID = p
		}
		a.ProfileIDs = append(a.ProfileIDs, p)
	})
	return b
}
func agentOnline(last *int64, at int64) bool { return last != nil && at-*last <= 15000 }

func (t tx) network() M {
	b := t.backup()
	profiles := t.profiles()
	lines, exits, states := []any{}, []any{}, []M{}
	for _, x := range b.Exits {
		var rev int64
		var uid, line string
		t.scan(`select x.endpoint_rev,coalesce(l.uid,''),coalesce(l.id,'') from exits x left join lines l on l.uid=x.local_line_uid where x.id=?`, []any{x.ID}, &rev, &uid, &line)
		var ready *bool
		if uid != "" {
			ok := serviceAllowed(uid, t.support(uid), protocol.Target{LocalLine: uid, Host: x.Host, Port: x.Port})
			ready = &ok
		}
		exits = append(exits, struct {
			Exit
			Rev        int64            `json:"endpointRev"`
			LocalLine  string           `json:"localLineId,omitempty"`
			LocalReady *bool            `json:"localReady,omitempty"`
			Profiles   []profileSummary `json:"profiles,omitempty"`
		}{x, rev, line, ready, profiles[x.ID]})
	}
	for _, l := range b.Lines {
		var uid, runtime, code, issues, agentVersion, binding string
		var rev int64
		var bound, panel, udpCapable bool
		var last, applied, failed *int64
		t.scan("select uid,desired_rev,coalesce(runtime,'unknown'),last_seen,applied_rev,failed_rev,coalesce(error_code,''),coalesce(issues,'[]'),binding_id is not null,coalesce(binding_id,''),coalesce(version,''),coalesce(panel_enrolled,0),coalesce(udp_capable,0) from lines left join agents on uid=line_uid where id=?", []any{l.ID}, &uid, &rev, &runtime, &last, &applied, &failed, &code, &issues, &bound, &binding, &agentVersion, &panel, &udpCapable)
		retiring := !bound && t.scan("select binding_id,applied_rev from retired_bindings where line_uid=? and confirmed_at is null", []any{uid}, &binding, &applied)
		agent := "未安装"
		if last != nil {
			agent = "离线"
			if agentOnline(last, now()) {
				agent = "在线"
			}
		}
		lines = append(lines, struct {
			Line
			Agent string `json:"agent"`
		}{l, agent})
		var op *string
		var delivery string
		t.scan("select operation_id,state from deliveries where line_uid=? and rev=?", []any{uid, rev}, &op, &delivery)
		var listeners []protocol.Route
		if applied != nil {
			raw, _ := t.snapshot(uid, *applied)
			listeners = routesOf(raw)
			for i := range listeners {
				listeners[i].Signature = ""
			}
		}
		sync := "pending"
		switch {
		case failed != nil:
			sync = "failed"
		case applied != nil && *applied == rev && runtime == "ready":
			sync = "applied"
		case delivery == "applying":
			sync = "applying"
		}
		states = append(states, M{"lineId": l.ID, "desiredRev": rev, "appliedRev": applied, "failedRev": failed, "errorCode": code, "runtime": runtime, "sync": sync, "operationId": op, "lastSeen": last, "issues": json.RawMessage(issues), "retirementPending": retiring, "retirementBindingId": binding, "agentBound": bound, "udpCapable": udpCapable, "panelEnrolled": panel, "fixedSync": panel && fixedSync(agentVersion), "appliedListeners": listeners})
	}
	return M{"revision": t.revision(), "lines": lines, "exits": exits, "rules": b.Rules, "lineStates": states, "gridOrder": M{"lines": t.gridOrder("lines", false), "exits": t.gridOrder("exits", false), "rules": t.gridOrder("rules", false)}}
}
func (t tx) operation(id string) M {
	var rev int64
	if !t.scan("select config_rev from operations where id=?", []any{id}, &rev) {
		fail(404, "NOT_FOUND", "操作不存在")
	}
	items := []M{}
	state := "saved"
	pending := false
	t.each("select line_id,rev,state,error_code from deliveries where operation_id=?", []any{id}, func(r *sql.Rows) {
		var line, s string
		var code *string
		var v int64
		check(r.Scan(&line, &v, &s, &code))
		if len(items) == 0 {
			state = s
		} else if state != s {
			state = "partial"
		}
		if s == "pending" || s == "applying" {
			pending = true
		}
		items = append(items, M{"lineId": line, "revision": v, "state": s, "errorCode": code})
	})
	if pending && state != "applying" {
		state = "pending"
	}
	return M{"operationId": id, "revision": rev, "deliveries": items, "state": state}
}

// 小规模逐线路比较有序快照，未变化的线路不发版。强制切换代次随快照跨越离线中间版本。
func publish(t tx, action, detail, retry string) M {
	id := random(18)
	t.exec("insert into operations values(?,?,?,?,?)", id, t.revision(), action, detail, now())
	t.audit(action, detail, id)
	for _, l := range t.backup().Lines {
		var uid string
		var rev int64
		t.scan("select uid,desired_rev from lines where id=?", []any{l.ID}, &uid, &rev)
		routes := []protocol.Route{}
		t.each(`select r.id,r.port,r.epoch,r.udp,
 coalesce(p.id,x.uid),x.id,coalesce(p.endpoint_rev,x.endpoint_rev),coalesce(p.host,x.host),
 coalesce(p.port,x.port),coalesce(p.signature,x.signature),coalesce(case when p.id is null then x.local_line_uid else p.local_line_uid end,'')
 from rules r join exits x on x.id=r.exit_id
 left join rule_profiles rp on rp.rule_id=r.id and rp.position=0
 left join exit_profiles p on p.id=rp.profile_id where r.line_id=? and enabled order by r.port`, []any{l.ID}, func(row *sql.Rows) {
			var a protocol.Route
			check(row.Scan(&a.Rule, &a.Listen, &a.Epoch, &a.UDP, &a.UID, &a.ID, &a.Rev, &a.Host, &a.Port, &a.Signature, &a.LocalLine))
			routes = append(routes, a)
		})
		raw, _ := t.snapshot(uid, rev)
		if uid != retry && slices.Equal(routes, routesOf(raw)) {
			continue
		}
		rev++
		payload := encode(protocol.Snapshot{Schema: 1, Line: uid, Rev: rev, Routes: routes})
		require(len(payload) <= 1<<20 && len(routes) <= 256, "线路快照超限")
		t.exec("update lines set desired_rev=? where uid=?", rev, uid)
		t.exec("insert into snapshots values(?,?,?,?,?)", uid, rev, payload, protocol.Hash(payload), now())
		t.supersede(uid)
		t.exec("insert into deliveries(operation_id,line_uid,line_id,rev,state,updated_at) values(?,?,?,?,'pending',?)", id, uid, l.ID, rev, now())
		t.exec("update agents set failed_rev=null,error_code=null where line_uid=?", uid)
	}
	return t.operation(id)
}
func clean(s string, n int) string {
	s = strings.TrimSpace(s)
	require(len([]rune(s)) <= n && strings.IndexFunc(s, unicode.IsControl) < 0, "文本过长或含控制字符")
	return s
}
func (a *Asset) validate() {
	a.Host = protocol.Host(a.Host)
	a.Name = clean(a.Name, 100)
	a.Provider = clean(a.Provider, 100)
	a.Remark = clean(a.Remark, 500)
	require(a.Host != "" && a.Name != "" && protocol.ID.MatchString(a.ID), "编号、名称或主机无效")
	require(slices.Contains(strings.Fields("中国大陆 中国香港 中国台湾 日本 新加坡 韩国 美国 英国 德国 澳大利亚 加拿大 法国 荷兰"), a.Region), "地区无效")
	if a.Expires != "" {
		_, e := time.Parse("2006-01-02", a.Expires)
		require(e == nil, "到期日期无效")
	}
}
func (t tx) addLine(l Line) {
	t.validateLine(&l)
	uid := random(18)
	t.exec("insert into lines(id,uid,name,region,provider,host,type,expires,remark,entry_host,entry_port,listen_port) values(?,?,?,?,?,?,?,?,?,?,?,?)", l.ID, uid, l.Name, l.Region, l.Provider, l.Host, l.Type, l.Expires, l.Remark, l.EntryHost, l.EntryPort, l.ListenPort)
	t.saveAdditional(l)
	b := encode(protocol.Snapshot{Schema: 1, Line: uid, Routes: []protocol.Route{}})
	t.exec("insert into snapshots values(?,0,?,?,?)", uid, b, protocol.Hash(b), now())
}
func (x *Exit) validateExit() {
	x.validate()
	x.IPType = clean(x.IPType, 100)
	x.Group = strings.ToLower(strings.TrimSpace(x.Group))
	require(x.Port > 0 && x.Port <= 65535 && (x.Protocol == "TCP" || x.Protocol == "UDP"), "端口或协议无效")
	if x.Protocol == "TCP" && !protocol.ID.MatchString(x.Group) {
		fail(422, "COMPAT_GROUP_REQUIRED", x.ID+" 请填写兼容分组")
	}
	if x.Protocol == "UDP" {
		x.Group = ""
	}
}
func (t tx) addExit(x Exit) {
	x.validateExit()
	t.exec("insert into exits(id,uid,name,region,provider,host,port,protocol,ip_type,expires,remark,compat_group) values(?,?,?,?,?,?,?,?,?,?,?,?)", x.ID, random(18), x.Name, x.Region, x.Provider, x.Host, x.Port, x.Protocol, x.IPType, x.Expires, x.Remark, x.Group)
	if x.Protocol == "TCP" {
		t.signExit(x.ID)
	}
}

// ACK 丢失时，在最后确认版本和最新版本之间的任何监听都可能仍在接收连接。
func (t tx) reserved(conflict func(line, host string, r protocol.Route) bool) {
	t.each(`select l.id,l.host,s.rev,s.payload from lines l join snapshots s on s.line_uid=l.uid left join agents a on a.line_uid=l.uid left join retired_bindings b on b.line_uid=l.uid and b.confirmed_at is null where (a.binding_id is not null or b.binding_id is not null) and s.rev>=coalesce(a.applied_rev,b.applied_rev,0)`, nil, func(row *sql.Rows) {
		var line, host string
		var rev int64
		var b []byte
		check(row.Scan(&line, &host, &rev, &b))
		for _, r := range routesOf(b) {
			if conflict(line, host, r) {
				fail(409, "DRAIN_REQUIRED", fmt.Sprintf("%s :%d v%d 尚未确认撤下", line, r.Listen, rev))
			}
		}
	})
}

type ruleWrite int

const (
	saveRule ruleWrite = iota
	switchRule
	restoreRule
)

func (t tx) rule(a Rule, old *Rule, action ruleWrite) bool {
	require(protocol.ID.MatchString(a.ID) && a.Enabled != nil && a.Port > 0 && a.Port <= 65535, "规则编号、启用状态或端口无效")
	// Older frontends omit this field on edit; retain the existing transport.
	if a.UDP == nil && old != nil {
		a.UDP = old.UDP
	}
	udp := a.UDP != nil && *a.UDP
	if udp && *a.Enabled && t.scan("select 1 from agents a join lines l on l.uid=a.line_uid where l.id=? and a.last_seen is not null and not a.udp_capable", []any{a.Line}, new(int)) {
		fail(409, "AGENT_UPGRADE_REQUIRED", "这条线路的 Agent 尚不支持 UDP，请先升级 Agent，或选择仅 TCP")
	}
	a.Remark = clean(a.Remark, 500)
	a.Name = clean(a.Name, 100)
	if a.Name == "" && old != nil {
		a.Name = old.Name
	}
	if a.Name == "" {
		a.Name = fmt.Sprintf("转发 %d", a.Port)
	}
	a.Group = strings.ToLower(strings.TrimSpace(a.Group))
	var host, group, proto, sig, lineType, exitType string
	var fixed int
	require(t.scan("select id,host,listen_port,type from lines where id=?", []any{a.Line}, &a.Line, &host, &fixed, &lineType) && t.scan("select id,compat_group,protocol,signature,ip_type from exits where id=?", []any{a.Exit}, &a.Exit, &group, &proto, &sig, &exitType), "线路或落地不存在")
	if fixed != 0 && !t.scan("select type from line_mappings where id=? and listen_port=?", []any{a.Line, a.Port}, &lineType) {
		fail(422, "LISTEN_PORT_MISMATCH", "请选择该线路已配置的监听端口")
	}
	// 旧版只认安装时的本机端口。不要让新增映射产生它无法接收的整份配置。
	if fixed != 0 && a.Port != fixed && *a.Enabled && action == saveRule &&
		(old == nil || old.Port != a.Port || old.Line != a.Line || !*old.Enabled) {
		var version string
		if t.scan("select a.version from agents a join lines l on l.uid=a.line_uid where l.id=? and a.panel_enrolled and coalesce(a.version,'')<>''", []any{a.Line}, &version) && !fixedSync(version) {
			fail(409, "AGENT_UPGRADE_REQUIRED", "请先在原机升级 Agent 至 beta.11 或更高版本，等待上线后再启用此端口")
		}
	}
	if t.otherMapping(a.Line, host, a.Port) || t.scan("select 1 from rules where line_host=? and port=? and id<>?", []any{host, a.Port, a.ID}, new(int)) {
		fail(409, "LISTENER_CONFLICT", "监听端口已占用，请直接切换原转发的落地")
	}
	if proto != "TCP" {
		fail(422, "UNSUPPORTED_PROTOCOL", "仅支持 TCP")
	}
	if t.scan("select 1 from exit_profiles where host=? and port=?", []any{host, a.Port}, new(int)) {
		fail(409, "LISTENER_CONFLICT", "监听端口与落地协议端点冲突")
	}
	profiled := a.ProfileID != "" || a.ProfileIDs != nil
	if profiled {
		t.checkProfiles(&a, host, old, action)
		a.Group = group
	} else {
		require(old == nil || old.ProfileID == "", "已有候选不可清空")
		if group != a.Group {
			fail(422, "COMPAT_GROUP_MISMATCH", "落地与规则兼容分组不一致")
		}
		t.checkLocalRule(&a, old, action, host)
	}
	moving := old != nil && (old.Line != a.Line || !profiled && old.Group != a.Group)
	if moving && (*old.Enabled || *a.Enabled) {
		fail(409, "DRAIN_REQUIRED", "请先停用并等待撤下确认")
	}
	// 旧库可以继续转发、改备注或撤下；任何新路由、重新启用或首次补签须明确匹配。
	if !profiled {
		if action == restoreRule {
			if *a.Enabled {
				checkPair(lineType, exitType, true)
			}
		} else if action == switchRule || old == nil || moving || old.Exit != a.Exit || old.Port != a.Port || (*a.Enabled && (!*old.Enabled || sig == "")) {
			checkPair(lineType, exitType, false)
		}
	}
	t.reserved(func(line, h string, r protocol.Route) bool {
		if strings.EqualFold(a.ID, r.Rule) {
			return moving || old == nil || line != a.Line
		}
		return host == h && (a.Port == r.Listen || r.LocalLine != "" && a.Port == r.Port)
	})
	if old == nil || old.Line != a.Line {
		var n int
		t.scan("select count(*) from rules where line_id=?", []any{a.Line}, &n)
		require(n < 256, "规则数超限")
	}
	if old == nil {
		t.exec("insert into rules(id,line_id,line_host,exit_id,port,enabled,remark,compat_group,name,udp) values(?,?,?,?,?,?,?,?,?,?)", a.ID, a.Line, host, a.Exit, a.Port, *a.Enabled, a.Remark, a.Group, a.Name, udp)
	} else {
		// 切换接口和编辑表单共用此处。不同落地编号可能指向同一端点。
		changedTarget := old.Exit != a.Exit && t.scan(`select 1 from exits a join exits b
			on a.id=? and b.id=? where a.host<>b.host or a.port<>b.port`, []any{old.Exit, a.Exit}, new(int))
		if profiled {
			next, _ := t.readProfile(a.ProfileID)
			var prev protocol.Target
			if old.ProfileID != "" {
				prev, _ = t.readProfile(old.ProfileID)
			} else {
				t.scan("select host,port from exits where id=?", []any{old.Exit}, &prev.Host, &prev.Port)
			}
			changedTarget = next.Host != prev.Host || next.Port != prev.Port
		}
		disconnect := *old.Enabled && (!*a.Enabled || old.Port != a.Port || changedTarget)
		t.exec("update rules set line_id=?,line_host=?,exit_id=?,port=?,enabled=?,remark=?,compat_group=?,name=?,udp=?,epoch=epoch+? where id=?", a.Line, host, a.Exit, a.Port, *a.Enabled, a.Remark, a.Group, a.Name, udp, disconnect, a.ID)
	}

	if profiled {
		t.saveProfiles(a)
		return false
	}
	// 老版本中未签名的落地只在明确保存启用的规则时处理，不在升级时批量激活。
	if *a.Enabled && sig == "" {
		// 补签会同时激活所有引用该落地的启用规则，必须逐一校验。
		t.checkActivePairs("", a.Exit, true)
		t.signExit(a.Exit)
		return true
	}
	return false
}
