package server

import (
	"astral/internal/protocol"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

func (t tx) targets() []protocol.Target { return t.targetsFor("") }
func (t tx) targetsFor(uid string) []protocol.Target {
	var services localSupport
	if uid != "" {
		services = t.support(uid)
	}
	out := t.profileTargetsFor(uid, services)
	t.each("select uid,id,endpoint_rev,host,port,signature,coalesce(local_line_uid,'') from exits where protocol='TCP' order by id", nil, func(r *sql.Rows) {
		var a protocol.Target
		check(r.Scan(&a.UID, &a.ID, &a.Rev, &a.Host, &a.Port, &a.Signature, &a.LocalLine))
		if !serviceAllowed(uid, services, a) {
			return
		}
		out = append(out, a)
	})
	return out
}

// 仍使用旧版 Agent 的签名目录格式，只在所属入口补测已启用转发的实际协议端点。
func (t tx) profileTargetsFor(uid string, support localSupport) []protocol.Target {
	out := []protocol.Target{}
	if uid == "" {
		return out
	}
	t.each(`select p.id, x.id, p.endpoint_rev, p.host, p.port, p.signature, coalesce(p.local_line_uid,'')
 from lines l join rules r on r.line_id=l.id and r.enabled
 join rule_profiles rp on rp.rule_id=r.id and rp.position=0
 join exit_profiles p on p.id=rp.profile_id
 join exits x on x.id=p.exit_id and x.id=r.exit_id and x.protocol='TCP'
 where l.uid=? and (p.host<>x.host or p.port<>x.port or x.signature='' or
   coalesce(p.local_line_uid,'')<>coalesce(x.local_line_uid,''))
 group by p.id order by min(r.port)`, []any{uid}, func(r *sql.Rows) {
		var a protocol.Target
		check(r.Scan(&a.UID, &a.ID, &a.Rev, &a.Host, &a.Port, &a.Signature, &a.LocalLine))
		if serviceAllowed(uid, support, a) {
			out = append(out, a)
		}
	})
	return out
}

// CLI 和一次性安装命令使用同一个绑定事务，不允许覆盖现有绑定。
func (t tx) issueBinding(line, uid string, rev int64) M {
	if t.scan("select 1 from rules r join exits x on x.id=r.exit_id left join rule_profiles rp on r.id=rp.rule_id and rp.position=0 left join exit_profiles p on p.id=rp.profile_id where r.enabled and (case when p.id is null then x.local_line_uid else p.local_line_uid end)=?", []any{uid}, new(int)) {
		fail(409, "LOCAL_SERVICE_IN_USE", "换绑前请先停用原线路上的本机转发，核对新入口的本机服务后再启用")
	}
	token := random(32)
	id := random(18)
	t.exec("insert into agents(line_uid,binding_id,token_hash,issued_at) values(?,?,?,?)", uid, id, protocol.Hash([]byte(token)), now())
	t.exec("delete from enrollments where line_uid=?", uid)
	if rev > 0 && t.scan("select 1 from deliveries where line_uid=? and rev=? and state not in ('pending','applying')", []any{uid, rev}, new(int)) {
		publish(t, "重新绑定", line, uid)
	}
	return M{"lineUid": uid, "bindingId": id, "token": token}
}

func (s *Server) Binding(action, line string) (M, error) {
	out := M{}
	err := s.transact(func(t tx) {
		var uid string
		var rev int64
		require(t.scan("select uid,desired_rev from lines where id=?", []any{line}, &uid, &rev), "线路不存在")
		var id string
		switch action {
		case "issue":
			out = t.issueBinding(line, uid, rev)
			id = out["bindingId"].(string)
		case "revoke":
			require(t.scan("select binding_id from agents where line_uid=?", []any{uid}, &id), "无有效绑定")
			t.exec("insert into retired_bindings(binding_id,line_uid,applied_rev,revoked_at) select binding_id,line_uid,applied_rev,? from agents where line_uid=?", now(), uid)
			t.exec("delete from agents where line_uid=?", uid)
		case "confirm-retired":
			require(t.exec("update retired_bindings set confirmed_at=? where line_uid=? and confirmed_at is null", now(), uid) == 1, "没有待确认退役记录")
			t.supersede(uid)
			for _, table := range []string{"samples", "latest", "profile_samples", "profile_latest", "refresh_lines"} {
				t.exec("delete from "+table+" where line_uid=?", uid)
			}
		default:
			fail(400, "INVALID_ACTION", "unknown action")
		}
		t.audit(action, line+" "+id, "")
	})
	return out, err
}
func (t tx) supersede(uid string) {
	t.exec("update deliveries set state='superseded',updated_at=? where line_uid=? and state in ('pending','applying')", now(), uid)
}
func (t tx) snapshot(uid string, rev int64) ([]byte, string) {
	var b []byte
	var h string
	if !t.scan("select payload,sha256 from snapshots where line_uid=? and rev=?", []any{uid, rev}, &b, &h) || protocol.Hash(b) != h {
		fail(409, "REPORT_MISMATCH", "快照不存在或损坏")
	}
	return b, h
}
func (t tx) sync(uid, binding string, b []byte, measure bool) protocol.Reply {
	var a protocol.Report
	decode(b, &a)
	var last, desired int64
	var applied, failed *int64
	t.scan("select last_seq,applied_rev,failed_rev,desired_rev from agents join lines on uid=line_uid where uid=?", []any{uid}, &last, &applied, &failed, &desired)
	if a.Seq <= last {
		fail(409, "STALE_REPORT", "上报序号过期")
	}
	require(protocol.ValidServices(a.LocalServices), "旧版本机服务配置无效")
	require(a.Binding == binding && slices.Contains([]string{"unknown", "ready", "degraded"}, a.Runtime) && len(a.Version) <= 64 && len(a.Issues) <= 256, "无效上报")
	if a.Runtime == "ready" {
		require(a.Applied != nil && len(a.Issues) == 0, "缺少确认版本")
	}
	if a.Rejected != nil && a.Applying != nil {
		fail(409, "REPORT_MISMATCH", "状态冲突")
	}
	for _, v := range []*protocol.Version{a.Applied, a.Rejected, a.Applying} {
		if v == nil {
			continue
		}
		_, h := t.snapshot(uid, v.Rev)
		if h != v.Hash || v.Rev > desired || applied != nil && v.Rev < *applied {
			fail(409, "REPORT_MISMATCH", "版本或摘要不一致")
		}
	}
	mark := func(v *protocol.Version, state string) {
		if t.exec("update deliveries set state=?,error_code=nullif(?,''),updated_at=? where line_uid=? and rev=? and state in ('pending','applying') and state<>?", state, v.Code, now(), uid, v.Rev, state) > 0 && state != "applying" {
			var op string
			t.scan("select operation_id from deliveries where line_uid=? and rev=?", []any{uid, v.Rev}, &op)
			t.audit(state, fmt.Sprintf("%s v%d %s", uid, v.Rev, v.Code), op)
		}
	}
	if v := a.Applied; v != nil {
		if v.Code != "" || t.scan("select 1 from deliveries where line_uid=? and rev=? and state='failed'", []any{uid, v.Rev}, new(int)) {
			fail(409, "REPORT_MISMATCH", "不可确认被拒版本")
		}
		if a.Runtime == "ready" {
			applied = &v.Rev
			mark(v, "applied")
		}
	}
	for _, v := range []*protocol.Version{a.Applying, a.Rejected} {
		if v == nil {
			continue
		}
		if v.Rev == 0 || applied != nil && v.Rev <= *applied || a.Applied != nil && v.Rev <= a.Applied.Rev {
			fail(409, "REPORT_MISMATCH", "上报版本冲突")
		}
		if v.Rev != desired || failed != nil {
			continue
		}
		if v == a.Applying {
			require(v.Code == "", "无效进度")
			mark(v, "applying")
		} else {
			require(slices.Contains([]string{"PORT_IN_USE", "LISTEN_DENIED", "LOW_PORT_REQUIRED", "TARGET_DENIED", "LOCAL_ADDRESS_DENIED", "LOCAL_SERVICE_UNREACHABLE", "STATE_WRITE_FAILED", "INVALID_SNAPSHOT"}, v.Code), "错误码无效")
			mark(v, "failed")
			failed = &v.Rev
			t.exec("update agents set failed_rev=?,error_code=? where line_uid=?", v.Rev, v.Code, uid)
		}
	}
	t.exec("update agents set last_seq=?,last_seen=?,applied_rev=?,runtime=?,version=?,issues=?,local_services=?,udp_capable=? where line_uid=?", a.Seq, now(), applied, a.Runtime, a.Version, string(encode(a.Issues)), string(encode(a.LocalServices)), t.udpCapable, uid)
	reply := protocol.Reply{Time: now(), Line: uid, Binding: binding, Desired: desired, Measure: measure}
	if failed == nil && (a.Runtime != "ready" || applied == nil || *applied != desired) {
		reply.Snapshot, reply.Hash = t.snapshot(uid, desired)
		// 旧 Agent 只接收其原来就支持的精准回环配置；不下发无法应用的整版快照。
		support := localSupport{direct: directRelease.MatchString(a.Version), legacy: a.LocalServices}
		for _, r := range routesOf(reply.Snapshot) {
			if (r.UDP && !t.udpCapable) || !serviceAllowed(uid, support, r.Target) {
				reply.Snapshot = nil
				reply.Hash = ""
				break
			}
		}
	}
	t.proveFixed(&reply, a.Version)
	if measure {
		t.scan("select catalog_rev from config_meta", nil, &reply.Catalog)
		t.scan("select job_id from refresh_lines join refresh_jobs on id=job_id where line_uid=? and state='pending' and expires_at>?", []any{uid, now()}, &reply.Job)
	}
	return reply
}
func (t tx) agent(auth, path, method string, b []byte, measure bool) any {
	if method == "POST" && (path == "/agent/v1/enroll" || path == "/agent/v1/enroll/plan") {
		return t.redeem(auth, b, path == "/agent/v1/enroll")
	}
	var uid, id string
	token, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok || !t.scan("select line_uid,binding_id from agents where token_hash=?", []any{protocol.Hash([]byte(token))}, &uid, &id) {
		fail(401, "UNAUTHENTICATED", "绑定无效")
	}
	t.actor = id
	switch method + " " + path {
	case "POST /agent/v1/sync":
		if len(b) > 16384 {
			fail(413, "BODY_TOO_LARGE", "报告过大")
		}
		return t.sync(uid, id, b, measure)
	case "GET /agent/v1/targets":
		var rev int64
		t.scan("select catalog_rev from config_meta", nil, &rev)
		return protocol.Catalog{Rev: rev, Targets: t.targetsFor(uid)}
	case "POST /agent/v1/samples":
		if measure {
			return t.samples(uid, id, b)
		}
	}
	fail(404, "NOT_FOUND", "未知接口")
	return nil
}
func routesOf(b []byte) []protocol.Route {
	var a protocol.Snapshot
	check(json.Unmarshal(b, &a))
	return a.Routes
}
