package server

import (
	"astral/internal/protocol"
	"crypto/ed25519"
	"database/sql"
	_ "embed"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type enrollmentPlan struct {
	UID       string   `json:"lineUid"`
	Host      string   `json:"host"`
	Ports     []int    `json:"ports"`
	DenyHosts []string `json:"denyHosts"`
	ServerURL string   `json:"serverUrl"`
	PublicKey string   `json:"publicKey"`
}

var releaseTag = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.-]+)?$`)
var installerHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

//go:embed alpine-bootstrap.sh
var alpineBootstrap string

func agentCommand(body string) string {
	return "(set -eu; umask 077; " + strings.TrimSpace(alpineBootstrap) + " " + body + ")"
}

// 命令中只有校验后的发行标识、SHA、管理地址和一次性随机票。线路名称等自由文本不进入 shell。
func installCommand(origin, code string) string {
	return agentCommand(fmt.Sprintf(`tmp=$(mktemp); trap 'rm -f -- "$tmp"' EXIT; curl -q --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 90 'https://github.com/riyan6/Astelo/releases/download/%s/install.sh' -o "$tmp" && printf '%%s  %%s\n' '%s' "$tmp" | sha256sum -c - && printf '%%s\n' '%s' | bash "$tmp" join --server '%s'`, protocol.BuildVersion, protocol.InstallerSHA256, code, origin))
}

func (t tx) plan(line string, manual int) enrollmentPlan {
	if !releaseTag.MatchString(protocol.BuildVersion) || !installerHash.MatchString(protocol.InstallerSHA256) || len(t.signingKey) != ed25519.PrivateKeySize {
		fail(503, "INSTALLER_UNAVAILABLE", "请使用带安装脚本校验值的官方发行版，或用原绑定文件安装")
	}
	u, e := url.Parse(t.origin)
	if e != nil || u.Scheme != "https" || t.origin != "https://"+u.Host || protocol.Host(u.Hostname()) == "" || strings.HasSuffix(u.Host, ":") || strings.ContainsAny(u.Host, "'\\%") {
		fail(503, "INSTALLER_UNAVAILABLE", "管理端 HTTPS 地址格式错误")
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != u.Port() {
			fail(503, "INSTALLER_UNAVAILABLE", "管理端 HTTPS 端口格式错误")
		}
	}
	p := enrollmentPlan{ServerURL: t.origin, PublicKey: enc.EncodeToString(t.signingKey.Public().(ed25519.PublicKey))}
	var fixed int
	if !protocol.ID.MatchString(line) || !t.scan("select uid,host,listen_port from lines where id=?", []any{line}, &p.UID, &p.Host, &fixed) {
		fail(404, "NOT_FOUND", "线路不存在")
	}
	if t.scan("select 1 from agents where line_uid=?", []any{p.UID}, new(int)) {
		fail(409, "ALREADY_BOUND", "已有 Agent 绑定，请使用原凭据或检查原服务，不能重复安装")
	}
	if t.scan("select 1 from retired_bindings where line_uid=? and confirmed_at is null", []any{p.UID}, new(int)) {
		fail(409, "DRAIN_REQUIRED", "原入口尚未确认下线，不能重新绑定")
	}
	if fixed != 0 {
		p.Ports = []int{fixed}
	} else {
		t.each("select port from rules where line_id=? order by port", []any{line}, func(r *sql.Rows) {
			var port int
			check(r.Scan(&port))
			p.Ports = append(p.Ports, port)
		})
	}
	if len(p.Ports) == 0 {
		require(manual >= 1 && manual <= 65535, "请填写要允许的监听端口")
		if t.scan("select 1 from exits where local_line_uid=? and port=?", []any{p.UID, manual}, new(int)) || t.otherMapping(line, p.Host, manual) || t.scan("select 1 from rules where line_host=? and port=?", []any{p.Host, manual}, new(int)) {
			fail(409, "LISTENER_CONFLICT", "该监听端口已分配给其他线路")
		}
		p.Ports = []int{manual}
	} else {
		require(manual == 0, "请使用线路已配置的监听端口")
	}
	p.DenyHosts = []string{protocol.Host(u.Hostname())}
	t.each("select host from lines union select entry_host from lines where entry_host<>''", nil, func(r *sql.Rows) {
		var host string
		check(r.Scan(&host))
		require(protocol.Host(host) == host && host != "", "请先核对线路地址")
		p.DenyHosts = append(p.DenyHosts, host)
	})
	slices.Sort(p.DenyHosts)
	p.DenyHosts = slices.Compact(p.DenyHosts)
	return p
}

func (p enrollmentPlan) digest() string {
	return protocol.Hash(encode([]any{protocol.BuildVersion, protocol.InstallerSHA256, p}))
}

// 只生成原机维护命令。指纹用于防止粘贴到其他入口，不是换绑或登录凭据。
func (t tx) maintenanceCommand(line, action, host string, port int) string {
	require(action == "redeploy" || action == "uninstall" || action == "authorize-local", "请选择部署或卸载")
	if !releaseTag.MatchString(protocol.BuildVersion) || !installerHash.MatchString(protocol.AgentUpgradeSHA256) {
		fail(503, "INSTALLER_UNAVAILABLE", "请使用带入口维护脚本校验值的官方发行版")
	}
	var uid, binding, entry string
	if !protocol.ID.MatchString(line) || !t.scan("select uid,host from lines where id=?", []any{line}, &uid, &entry) {
		fail(404, "NOT_FOUND", "线路不存在")
	}
	if !t.scan("select binding_id from agents where line_uid=?", []any{uid}, &binding) {
		fail(409, "NOT_BOUND", "线路未绑定，请刷新后复制首次安装命令")
	}
	fingerprint := protocol.Hash([]byte(uid + "\n" + binding + "\n"))
	if action == "authorize-local" {
		svc := protocol.LocalService{Host: host, Port: port}
		require(svc.Valid() && host == entry && t.scan(`select 1 from exits where local_line_uid=? and host=? and port=? and protocol='TCP'`, []any{uid, host, port}, new(int)), "请先保存属于这条线路的同机落地")
		// 只拼接经过 PublicHost 验证的规范主机与数值端口，不拼接资产名称或备注。
		fingerprint += fmt.Sprintf(" '%s' %d", host, port)
	}
	return agentCommand(fmt.Sprintf(`tmp=$(mktemp); trap 'rm -f -- "$tmp"' EXIT; curl -q --proto '=https' --proto-redir '=https' -fsSL --retry 3 --connect-timeout 15 --max-time 90 'https://github.com/riyan6/Astelo/releases/download/%s/upgrade-agent.sh' -o "$tmp" && printf '%%s  %%s\n' '%s' "$tmp" | sha256sum -c - && bash "$tmp" %s %s`, protocol.BuildVersion, protocol.AgentUpgradeSHA256, action, fingerprint))
}

// 该响应含短期票据，不能像普通配置修改那样把明文响应写入幂等缓存。
func (t tx) enrollment(line, match string, b []byte) M {
	rev := t.revision()
	if match == "" {
		fail(428, "PRECONDITION_REQUIRED", "缺少配置版本")
	}
	if match != fmt.Sprintf("\"%d\"", rev) {
		fail(412, "REVISION_CONFLICT", "线路配置已变化，请刷新后重新复制")
	}
	var req struct {
		ListenPort int    `json:"listenPort"`
		Action     string `json:"action"`
		Host       string `json:"host"`
		Port       int    `json:"port"`
	}
	decode(b, &req)
	require(req.Action == "authorize-local" || (req.Host == "" && req.Port == 0), "仅同机授权可指定落地地址")
	if req.Action != "" {
		require(req.ListenPort == 0, "原机维护不能指定监听端口")
		return M{"command": t.maintenanceCommand(line, req.Action, req.Host, req.Port)}
	}
	p := t.plan(line, req.ListenPort)
	code := random(32)
	expires := now() + (10 * time.Minute).Milliseconds()
	t.exec(`insert into enrollments(line_uid,code_hash,plan_hash,config_rev,manual_port,expires_at) values(?,?,?,?,?,?)
      on conflict(line_uid) do update set code_hash=excluded.code_hash,plan_hash=excluded.plan_hash,config_rev=excluded.config_rev,manual_port=excluded.manual_port,expires_at=excluded.expires_at`,
		p.UID, protocol.Hash([]byte(code)), p.digest(), rev, req.ListenPort, expires)
	t.audit("生成安装命令", line, "")
	return M{"command": installCommand(t.origin, code), "expiresAt": expires, "ports": p.Ports}
}

// 预检不消耗票；正式兑换在同一个 SQLite 写事务中校验、创建绑定并删除票。
func (t tx) redeem(auth string, b []byte, commit bool) any {
	code, ok := strings.CutPrefix(auth, "Bearer ")
	var line, digest string
	var revision, desired int64
	var manual int
	if !ok || len(code) != 43 || !t.scan(`select l.id,e.config_rev,e.plan_hash,e.manual_port,l.desired_rev
      from enrollments e join lines l on e.line_uid=l.uid where e.code_hash=? and e.expires_at>?`,
		[]any{protocol.Hash([]byte(code)), now()}, &line, &revision, &digest, &manual, &desired) {
		fail(401, "INVALID_ENROLLMENT", "安装命令无效、已使用或已过期，请在面板查看绑定状态")
	}
	decode(b, &struct{}{})
	if revision != t.revision() {
		fail(409, "STALE_ENROLLMENT", "配置已变化，请重新复制安装命令")
	}
	p := t.plan(line, manual)
	if p.digest() != digest {
		fail(409, "STALE_ENROLLMENT", "配置已变化，请重新复制安装命令")
	}
	if !commit {
		return p
	}
	out := t.issueBinding(line, p.UID, desired)
	out["serverUrl"] = p.ServerURL
	out["publicKey"] = p.PublicKey
	t.actor = "enrollment"
	t.audit("安装绑定", line+" "+out["bindingId"].(string), "")
	return out
}
