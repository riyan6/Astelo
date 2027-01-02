package server

import (
	"astral/internal/protocol"
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

func (t tx) restore(raw []byte, preview bool) M {
	var fields map[string]json.RawMessage
	decode(raw, &fields)
	warnings := []string{}
	if fields["schemaVersion"] == nil || string(fields["schemaVersion"]) == "1" {
		delete(fields, "logs")
		fields["schemaVersion"] = json.RawMessage("2")
		for _, k := range []string{"lines", "rules"} {
			var rows []map[string]json.RawMessage
			decode(fields[k], &rows)
			for _, row := range rows {
				for _, key := range []string{"agent", "connections", "speed"} {
					delete(row, key)
				}
			}
			fields[k] = encode(rows)
		}
		warnings = append(warnings, "已忽略日志、运行状态和流量，请核对旧规则的目标")
		raw = encode(fields)
	}
	var b Backup
	decode(raw, &b)
	require(b.Schema == 2 && b.Lines != nil && b.Exits != nil && b.Rules != nil, "不支持的备份格式")
	if t.scan("select 1 from lines union all select 1 from exits limit 1", nil, new(int)) {
		fail(409, "RESTORE_NOT_EMPTY", "仅允许空配置恢复")
	}
	t.exec("SAVEPOINT preview")
	unclassified := false
	for _, l := range b.Lines {
		unclassified = unclassified || proxyType(l.Type) == ""
		t.addLine(l)
	}
	var missing []string
	for _, x := range b.Exits {
		if x.Protocol == "TCP" && strings.TrimSpace(x.Group) == "" {
			missing = append(missing, x.ID)
		}
	}
	for _, r := range b.Rules {
		if strings.TrimSpace(r.Group) == "" {
			missing = append(missing, r.ID)
		}
	}
	if len(missing) > 0 {
		fail(422, "COMPAT_GROUP_REQUIRED", "请在备份中补充 compatGroup："+strings.Join(missing, "、"))
	}
	for _, x := range b.Exits {
		unclassified = unclassified || proxyType(x.IPType) == ""
		t.addExit(x)
	}
	if unclassified {
		warnings = append(warnings, "已有转发保持原样，切换前请在落地管理录入协议并为转发选择固定候选")
	}
	if t.scan("select 1 from exits where local_line_uid is not null", nil, new(int)) {
		warnings = append(warnings, "本机转发恢复为停用状态，请重新绑定并核对本机服务后再启用")
	}
	for _, r := range b.Rules {
		t.rule(r, nil, restoreRule)
	}
	if preview {
		t.exec("rollback to preview")
	}
	t.exec("release preview")
	warnings = append(warnings, "恢复后需重新绑定入口")
	return M{"counts": M{"lines": len(b.Lines), "exits": len(b.Exits), "rules": len(b.Rules)}, "warnings": warnings, "revision": t.revision()}
}
func (t tx) mutate(method, path string, b []byte) M {
	before := t.backup()
	parts := strings.Split(path, "/")
	kind := parts[0]
	id, sub := "", ""
	if len(parts) > 1 {
		id = parts[1]
	}
	if len(parts) == 3 {
		sub = parts[2]
	}
	action := map[string]string{"POST": "新增", "PUT": "编辑", "DELETE": "删除"}[method] + map[string]string{"lines": "线路", "rules": "转发", "exits": "落地", "profiles": "落地协议"}[kind]
	detail := id
	var ids []string
	var retry string
	catalog := false
	switch {
	case kind == "profiles" && ((method == "POST" && len(parts) == 1) || ((method == "PUT" || method == "DELETE") && len(parts) == 2)):
		detail = t.changeProfile(method, id, b)
		if method == "POST" {
			ids = []string{detail}
		}
	case method == "POST" && path == "restore":
		t.restore(b, false)
		action = "恢复备份"
		catalog = true
	case method == "POST" && path == "exits/import":
		var req struct{ Items []Exit }
		decode(b, &req)
		require(len(req.Items) > 0 && len(req.Items) <= 500, "导入数量应为 1–500")
		for i, x := range req.Items {
			if x.ID == "" {
				x.ID = random(16)
			}
			func() {
				defer func() {
					if v := recover(); v != nil {
						if p, ok := v.(problem); ok {
							p.message = fmt.Sprintf("第 %d 条：%s", i+1, p.message)
							panic(p)
						}
						panic(v)
					}
				}()
				if x.IPType != "" {
					x.IPType = requiredProxyType(x.IPType)
				} else if x.Protocol == "TCP" && x.Group == "" {
					x.Group = "profile"
				}
				t.addExit(x)
			}()
			ids = append(ids, x.ID)
		}
		action = "批量导入"
		detail = fmt.Sprint(len(ids))
		catalog = true
	case method == "POST" && kind == "lines" && sub == "retry":
		var a struct{ FailedRev int64 }
		decode(b, &a)
		if !t.scan("select uid from lines join agents on line_uid=uid where id=? and desired_rev=? and failed_rev=desired_rev", []any{id, a.FailedRev}, &retry) {
			fail(409, "INVALID_TRANSITION", "版本不可重试")
		}
		action = "重试"
	case len(parts) == 2 && method == "DELETE" && (kind == "lines" || kind == "rules" || kind == "exits"):
		if kind != "lines" {
			require(len(b) == 0, "删除请求不接受正文")
		}
		if kind == "exits" {
			if t.scan("select 1 from exit_profiles p join rule_profiles rp on rp.profile_id=p.id where p.exit_id=?", []any{id}, new(int)) {
				fail(409, "PROFILE_IN_USE", "该落地仍被候选列表引用")
			}
			t.reserved(func(_, _ string, r protocol.Route) bool { return strings.EqualFold(id, r.ID) })
			catalog = true
		}
		if kind == "rules" {
			catalog = t.scan("select 1 from rules r join rule_profiles rp on rp.rule_id=r.id and rp.position=0 where r.id=? and r.enabled", []any{id}, new(int))
		}
		if kind == "lines" {
			t.prepareLineDelete(id, b)
		}
		if t.exec("delete from "+kind+" where id=?", id) == 0 {
			fail(404, "NOT_FOUND", "对象不存在")
		}
	case kind == "lines" && (method == "POST" && len(parts) == 1 || method == "PUT" && len(parts) == 2):
		var l Line
		decode(b, &l)
		if method == "POST" {
			if l.ID == "" {
				l.ID = newUUID()
			}
			detail = l.ID + " " + clean(l.Name, 100)
			if l.Type != "" {
				l.Type = requiredProxyType(l.Type)
			}
			t.addLine(l)
			ids = []string{l.ID}
		} else {
			if l.ID == "" {
				l.ID = id
			}
			detail = l.ID + " " + clean(l.Name, 100)
			require(id == l.ID, "编号不可修改")
			if l.Type == "" {
				t.scan("select type from lines where id=?", []any{id}, &l.Type)
			}
			for i, m := range l.Additional {
				if m.Type == "" {
					t.scan("select type from additional_mappings where line_id=? and listen_port=?", []any{id, m.ListenPort}, &l.Additional[i].Type)
				}
			}
			t.validateLine(&l)
			var oldType, oldHost string
			require(t.scan("select type,host from lines where id=?", []any{id}, &oldType, &oldHost), "线路不存在")
			if l.Type != oldType {
				l.Type = requiredProxyType(l.Type)
			}
			if oldHost != l.Host {
				t.reserved(func(line, h string, r protocol.Route) bool { return strings.EqualFold(line, id) || h == l.Host })
			}
			t.exec("update lines set name=?,region=?,provider=?,host=?,type=?,expires=?,remark=?,entry_host=?,entry_port=?,listen_port=? where id=?", l.Name, l.Region, l.Provider, l.Host, l.Type, l.Expires, l.Remark, l.EntryHost, l.EntryPort, l.ListenPort, id)
			// 旧版客户端不认识附加映射，不能因编辑名称而静默丢掉它们。
			if l.Additional == nil && t.scan("select 1 from additional_mappings where line_id=?", []any{id}, new(int)) {
				fail(409, "MAPPINGS_REQUIRED", "该线路有多个映射，请刷新后重新编辑")
			}
			t.saveAdditional(l)
			t.checkActivePairs(id, "", oldHost != l.Host)
		}
	case kind == "exits" && (method == "POST" && len(parts) == 1 || method == "PUT" && len(parts) == 2):
		var x Exit
		decode(b, &x)
		if method == "PUT" {
			if x.IPType == "" {
				t.scan("select ip_type from exits where id=?", []any{id}, &x.IPType)
			}
			if x.Group == "" {
				t.scan("select compat_group from exits where id=?", []any{id}, &x.Group)
			}
			if x.Protocol != "TCP" && t.scan("select 1 from exit_profiles where exit_id=?", []any{id}, new(int)) {
				fail(409, "PROFILE_IN_USE", "含落地协议的节点不能改为 UDP")
			}
		}
		if x.Protocol == "TCP" && x.IPType == "" && x.Group == "" {
			x.Group = "profile"
		}
		x.validateExit()
		detail = x.ID + " " + x.Name
		if method == "POST" {
			if x.IPType != "" {
				x.IPType = requiredProxyType(x.IPType)
			}
			t.addExit(x)
			catalog = x.Protocol == "TCP"
		} else {
			require(x.ID == id, "编号不可修改")
			var old Exit
			for _, v := range before.Exits {
				if v.ID == id {
					old = v
				}
			}
			require(old.ID != "", "落地不存在")
			if old.Group != x.Group {
				if t.scan("select 1 from rules where exit_id=?", []any{id}, new(int)) {
					fail(409, "COMPAT_GROUP_IN_USE", "该落地仍有规则引用")
				}
				t.reserved(func(_, _ string, r protocol.Route) bool { return r.ID == id })
			}
			if old.IPType != x.IPType {
				x.IPType = requiredProxyType(x.IPType)
			}
			catalog = old.Host != x.Host || old.Port != x.Port || old.Protocol != x.Protocol
			t.exec(`update exits set name=?,region=?,provider=?,host=?,port=?,protocol=?,ip_type=?,expires=?,remark=?,compat_group=?,endpoint_rev=endpoint_rev+?,signature=case when ? then '' else signature end,local_line_uid=case when ? then null else local_line_uid end where id=?`, x.Name, x.Region, x.Provider, x.Host, x.Port, x.Protocol, x.IPType, x.Expires, x.Remark, x.Group, catalog, catalog, catalog, id)
			if proxyType(old.IPType) != proxyType(x.IPType) || catalog {
				t.checkActivePairs("", id, catalog)
			}
			// 修改共享落地的实际地址时，只让引用它的已启用规则断开旧连接。
			if old.Host != x.Host || old.Port != x.Port {
				t.exec("update rules set epoch=epoch+1 where enabled and exit_id=? and not exists(select 1 from rule_profiles where rule_id=rules.id)", id)
			}
			if catalog && x.Protocol == "TCP" {
				t.signExit(id)
			}
		}
	case kind == "rules" && len(parts) <= 3:
		var old *Rule
		if len(parts) > 1 {
			for _, r := range before.Rules {
				if r.ID == id {
					old = &r
				}
			}
			if old == nil {
				fail(404, "NOT_FOUND", "规则不存在")
			}
		}
		var a Rule
		ruleAction := saveRule
		switch {
		case method == "POST" && len(parts) == 3 && sub == "switch":
			var req struct{ ExitID, Mode, ProfileID string }
			decode(b, &req)
			a = *old
			require(req.Mode == "" || req.Mode == "force", "已取消平滑切换，请刷新页面后重试")
			a.Exit = req.ExitID
			if old.ProfileID != "" || req.ProfileID != "" {
				require(req.ProfileID != "" && old.ProfileID != "", "请选择此转发已有的候选协议")
				a.ProfileID = req.ProfileID
			}
			ruleAction = switchRule
			action = "切换落地"
		case method == "POST" && len(parts) == 3 && sub == "enabled":
			var req struct{ Enabled *bool }
			decode(b, &req)
			a = *old
			a.Enabled = req.Enabled
			action = "启停"
		case method == "POST" && len(parts) == 1 || method == "PUT" && len(parts) == 2:
			decode(b, &a)
			require(old == nil || a.ID == id, "编号不可修改")
		default:
			fail(404, "NOT_FOUND", "接口不存在")
		}
		catalog = t.rule(a, old, ruleAction)
		if (a.ProfileID != "" || old != nil && old.ProfileID != "") &&
			(old == nil && *a.Enabled || old != nil && (*old.Enabled != *a.Enabled || *a.Enabled && (old.ProfileID != a.ProfileID || old.Line != a.Line))) {
			catalog = true
		}
		detail = fmt.Sprintf("%s %s :%d → %s", a.ID, a.Line, a.Port, a.Exit)
		if old != nil {
			detail += " 原落地 " + old.Exit
		}
	default:
		fail(404, "NOT_FOUND", "接口不存在")
	}
	if kind != "profiles" && !(kind == "rules" && catalog) && retry == "" && bytes.Equal(encode(before), encode(t.backup())) {
		return M{"revision": t.revision(), "state": "unchanged", "operationId": nil, "deliveries": []any{}}
	}
	t.exec("update config_meta set revision=revision+1,catalog_rev=catalog_rev+?", catalog)
	if catalog {
		t.exec("update refresh_lines set state='cancelled' where state='pending'")
	}
	out := publish(t, action, detail, retry)
	if ids != nil {
		out["ids"] = ids
	}
	return out
}

// 先核对线路引用，再处理这一台机器的绑定；后面的线路删除与这里共用事务。
func (t tx) prepareLineDelete(id string, b []byte) {
	var req struct {
		RetireBinding string `json:"retireBinding"`
	}
	if len(b) != 0 {
		decode(b, &req)
	}
	var uid string
	if !t.scan("select uid from lines where id=?", []any{id}, &uid) {
		fail(404, "NOT_FOUND", "线路不存在")
	}
	if t.scan("select 1 from rules where line_id=? limit 1", []any{id}, new(int)) {
		fail(409, "LINE_IN_USE", "仍有转发使用这条线路，请先移除对应转发")
	}
	if t.scan("select 1 from exit_profiles where local_line_uid=? limit 1", []any{uid}, new(int)) {
		fail(409, "LOCAL_SERVICE_IN_USE", "请先移除该线路的本机协议")
	}
	if t.scan("select 1 from exits where local_line_uid=? limit 1", []any{uid}, new(int)) {
		fail(409, "LOCAL_SERVICE_IN_USE", "请先移除该线路的本机落地")
	}
	var binding string
	var last *int64
	bound := t.scan("select binding_id,last_seen from agents where line_uid=?", []any{uid}, &binding, &last)
	pending := !bound && t.scan("select binding_id from retired_bindings where line_uid=? and confirmed_at is null", []any{uid}, &binding)
	at := now()
	if bound && agentOnline(last, at) {
		fail(409, "AGENT_ONLINE", "这条线路的 Agent 仍在线。请先停止原机 Agent，待面板显示离线后再删除")
	}
	// 面板的确认只针对用户当时看到的绑定，不能顺手撤销刚刚换绑的新机器。
	if (bound || pending) && req.RetireBinding == "" {
		fail(409, "AGENT_RETIREMENT_REQUIRED", "仍有 Agent 绑定或待退役记录。确认原机已停用或销毁后，在面板重新删除")
	}
	if req.RetireBinding != binding {
		fail(409, "BINDING_CHANGED", "Agent 绑定已变化，请刷新后重试")
	}
	if bound {
		t.exec("insert into retired_bindings(binding_id,line_uid,applied_rev,revoked_at,confirmed_at) select binding_id,line_uid,applied_rev,?,? from agents where line_uid=?", at, at, uid)
		t.exec("delete from agents where line_uid=?", uid)
	} else if pending {
		t.exec("update retired_bindings set confirmed_at=? where line_uid=? and binding_id=? and confirmed_at is null", at, uid, binding)
	}
	if bound || pending {
		t.audit("确认退役", id+" "+binding, "")
	}
	t.supersede(uid)
}

func (t tx) write(method, path, match, key string, b []byte) (int, any) {
	if match == "" || !protocol.ID.MatchString(key) {
		fail(428, "PRECONDITION_REQUIRED", "缺少版本或幂等键")
	}
	hash := protocol.Hash(append(encode([]string{method, path, match}), b...))
	if path == "profiles" || strings.HasPrefix(path, "profiles/") {
		hash = enc.EncodeToString(t.profileMAC("request", []byte(hash)))
	}
	var prev, body string
	var status int
	if t.scan("select request_hash,status,response from idempotency where admin_id='admin' and key=? and expires_at>?", []any{key, now()}, &prev, &status, &body) {
		if hash != prev {
			fail(409, "IDEMPOTENCY_CONFLICT", "幂等键冲突")
		}
		return status, json.RawMessage(body)
	}
	if match != fmt.Sprintf("\"%d\"", t.revision()) {
		fail(412, "REVISION_CONFLICT", "配置已变化，请刷新后重新选择")
	}
	// 新建与编辑必须显式配置候选；旧规则在升级后原样运行，启停不要求先迁移。
	if method == "POST" && path == "rules" || method == "PUT" && strings.HasPrefix(path, "rules/") {
		var rule Rule
		decode(b, &rule)
		require(len(rule.ProfileIDs) > 0 && rule.ProfileID != "", "请至少选择一个落地协议")
	}
	if method == "POST" && strings.HasPrefix(path, "rules/") && strings.HasSuffix(path, "/switch") {
		var req struct{ ExitID, Mode, ProfileID string }
		decode(b, &req)
		require(req.ProfileID != "", "请先编辑转发，选择固定候选协议")
	}
	result := t.mutate(method, path, b)
	status = 200
	if result["state"] == "pending" {
		status = 202
	}
	t.exec("insert or replace into idempotency values('admin',?,?,?,?,?)", key, hash, status, string(encode(result)), now()+86400000)
	return status, result
}
