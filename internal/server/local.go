package server

import (
	"astral/internal/protocol"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
)

// 仅同一条登记线路可使用其本机端点；不解析域名，不把不同地址推断成同一台机器。
func (t tx) scopeTarget(a *protocol.Target, u *url.URL, profile bool) {
	if !t.scan("select uid from lines where host=?", []any{a.Host}, &a.LocalLine) {
		return
	}
	if t.scan("select 1 from lines where host=? and uid<>?", []any{a.Host, a.LocalLine}, new(int)) {
		fail(422, "AMBIGUOUS_LINE", "该 VPS 地址对应多条线路，无法确定本机落地归属")
	}
	// 不把仍有规则引用的公网目标或旧版未签记录静默变为本地服务。
	if !profile && t.scan("select 1 from rules r where exit_id=? and not exists(select 1 from rule_profiles rp where rp.rule_id=r.id)", []any{a.ID}, new(int)) {
		fail(422, "TARGET_DENIED", "请另建本机落地后再切换，不能直接更改已有转发的本机端点")
	}
	control, _ := strconv.Atoi(u.Port())
	svc := protocol.LocalService{Host: a.Host, Port: a.Port}
	if !svc.Valid() || (control != 443 && control == a.Port) {
		fail(422, "TARGET_DENIED", "本机落地不能使用管理端口")
	}
	if t.scan("select 1 from line_mappings where host=? and listen_port=? union all select 1 from rules where line_host=? and port=?", []any{a.Host, a.Port, a.Host, a.Port}, new(int)) {
		fail(409, "LISTENER_CONFLICT", "本机服务端口与已有监听冲突")
	}
	t.reserved(func(_ string, h string, r protocol.Route) bool { return h == a.Host && r.Listen == a.Port })
}

// 沿用版本上报，不向旧控制端发送其严格解码器不认识的新字段。
var directRelease = regexp.MustCompile(`^v0\.1\.0(-beta\.[1-9][0-9]+)?$`)

type localSupport struct {
	direct bool
	legacy []protocol.LocalService
}

func (t tx) support(uid string) localSupport {
	var data, version string
	if !t.scan("select local_services,coalesce(version,'') from agents where line_uid=?", []any{uid}, &data, &version) {
		return localSupport{}
	}
	return supportFor(version, data)
}

func supportFor(version, data string) localSupport {
	caps := localSupport{direct: directRelease.MatchString(version)}
	check(json.Unmarshal([]byte(data), &caps.legacy))
	return caps
}

func serviceAllowed(uid string, support localSupport, target protocol.Target) bool {
	return target.LocalLine == "" || (target.LocalLine == uid && (support.direct || slices.Contains(support.legacy, protocol.LocalService{Host: target.Host, Port: target.Port})))
}

func (t tx) checkLocalRule(r *Rule, old *Rule, action ruleWrite, host string) {
	if t.scan("select 1 from exits where local_line_uid is not null and host=? and port=?", []any{host, r.Port}, new(int)) {
		fail(409, "LISTENER_CONFLICT", "监听端口不能与本机落地服务端口相同")
	}
	var uid string
	var target protocol.Target
	if !t.scan(`select l.uid,x.local_line_uid,x.host,x.port from lines l, exits x
  where l.id=? and x.id=? and x.local_line_uid is not null`, []any{r.Line, r.Exit}, &uid, &target.LocalLine, &target.Host, &target.Port) {
		return
	}
	if uid != target.LocalLine || target.Host != host {
		fail(422, "LOCAL_LINE_MISMATCH", "本机落地仅可用于所属入口线路")
	}
	if action == restoreRule {
		// 业务备份不含绑定，不能在另一台入口机上自动启用本机服务。
		off := false
		r.Enabled = &off
		return
	}
	if old != nil && action == saveRule && old.Line == r.Line && old.Exit == r.Exit && old.Port == r.Port && old.Group == r.Group && (!*r.Enabled || *old.Enabled) {
		return
	}
	if !serviceAllowed(uid, t.support(uid), target) {
		fail(409, "LOCAL_SERVICE_PENDING", "请将所属线路 Agent 升级至 beta.10 或更高版本，等待上线后再选择本机落地")
	}
}
