package server

import (
	"astral/internal/protocol"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

type clashChoice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Detail     string `json:"detail"`
	Standalone bool   `json:"standalone,omitempty"`
	host       string
	port       int
	active     string
	udp        bool
}

// 只读取启用的、已配置协议的转发。始终使用入站对外映射，不将落地地址或监听端口交给客户端。
func (t tx) clashChoices() []clashChoice {
	list := []clashChoice{}
	t.each(`select cr.id, r.name, coalesce(m.entry_host,l.host), coalesce(m.entry_port,r.port), p.id,r.udp
 from rules r join clash_routes cr on cr.rule_id=r.id join lines l on l.id=r.line_id
 left join line_mappings m on m.id=l.id and m.listen_port=r.port
 join rule_profiles rp on rp.rule_id=r.id and rp.position=0
 join exit_profiles p on p.id=rp.profile_id and p.exit_id=r.exit_id
 where r.enabled order by r.rowid`, nil, func(row *sql.Rows) {
		var n clashChoice
		var label string
		check(row.Scan(&n.ID, &label, &n.host, &n.port, &n.active, &n.udp))
		if protocol.Host(n.host) == "" || n.port <= 0 || n.port > 65535 {
			return
		}
		n.Name = strings.ReplaceAll(label, ",", "，")
		n.Detail = protocol.Address(n.host, n.port)
		list = append(list, n)
	})
	return list
}

type clashEdit struct {
	Revision int64         `json:"revision"`
	Library  clashSettings `json:"library"`
}

const clashAAD = "astelo/clash/config/v1"

func (t tx) clashCipher() cipher.AEAD {
	block, e := aes.NewCipher(t.profileMAC(clashAAD, nil))
	check(e)
	a, e := cipher.NewGCMWithRandomNonce(block)
	check(e)
	return a
}

func (t tx) clashState() clashEdit {
	var state clashEdit
	var ciphertext []byte
	t.scan("select revision,payload from clash_config where singleton=1", nil, &state.Revision, &ciphertext)
	if ciphertext != nil {
		data, e := t.clashCipher().Open(nil, nil, ciphertext, []byte(clashAAD))
		if e != nil {
			fail(503, "CLASH_KEY_MISMATCH", "无法读取订阅配置，请核对数据库与原签名密钥")
		}
		decode(data, &state.Library)
	}
	state.Library.normalize()
	return state
}

func (t tx) clashView() M {
	state := t.clashState()
	links := map[string]bool{}
	t.each("select subscription_id from clash_links", nil, func(row *sql.Rows) {
		var id string
		check(row.Scan(&id))
		links[id] = true
	})
	return M{"revision": state.Revision, "library": state.Library, "nodes": t.subscriptionChoices(), "links": links}
}

func (t tx) saveClash(raw []byte) M {
	var next clashEdit
	decode(raw, &next)
	prior := t.clashState()
	if prior.Revision != next.Revision {
		fail(409, "CLASH_STALE", "订阅配置已变化，请刷新当前页面后再保存")
	}
	next.Library.normalize()
	next.Library.validate()
	was := map[string]clashSubscription{}
	for _, s := range prior.Library.Subscriptions {
		was[s.ID] = s
	}
	available := map[string]clashChoice{}
	for _, route := range t.subscriptionChoices() {
		available[route.ID] = route
	}
	oldPolicies := make(map[string]clashPolicy)
	for _, p := range prior.Library.Policies {
		oldPolicies[p.ID] = p
	}
	for _, p := range next.Library.Policies {
		for _, member := range p.Members {
			if id, node := strings.CutPrefix(member, "node:"); node {
				// 允许保留已失效的旧引用，但不能新加一个不存在的转发。
				require(available[id].ID != "" || slices.Contains(oldPolicies[p.ID].Members, member), "策略组节点已失效或停用，请重新选择")
			}
		}
	}
	oldRules := map[string]string{}
	for _, r := range prior.Library.Rules {
		oldRules[r.ID] = r.Target
	}
	validTarget := func(target, previous string) {
		if id, ok := nodeTarget(target); ok {
			require(available[id].ID != "" || target == previous, "目标节点已失效或停用，请重新选择")
		}
	}
	for _, r := range next.Library.Rules {
		validTarget(r.Target, oldRules[r.ID])
	}
	for _, s := range next.Library.Subscriptions {
		old, exists := was[s.ID]
		validTarget(s.Fallback, old.Fallback)
		if len(s.Nodes) > 0 {
			withinLegacy := func(target string) {
				if id, ok := nodeTarget(target); ok && !slices.Contains(s.Nodes, id) {
					fail(422, "OUTSIDE_LEGACY_SCOPE", "订阅「"+s.Name+"」保留旧节点范围，请先改用自动关联，再使用范围外的目标节点")
				}
			}
			withinLegacy(s.Fallback)
			for _, r := range next.Library.Rules {
				if r.Enabled && slices.Contains(s.Rules, r.ID) {
					withinLegacy(r.Target)
				}
			}
		}
		delete(was, s.ID)
		// 停用或删除转发不阻止修改无关模板。新选择必须仍可用。
		if !exists || !slices.Equal(old.Nodes, s.Nodes) {
			for _, id := range s.Nodes {
				require(available[id].ID != "" && !available[id].Standalone, "旧订阅范围只能保留可用转发；独立节点请通过规则或策略组关联")
			}
		}
		if !exists {
			t.rotateClashLink(s.ID)
		}
	}
	for id := range was {
		t.exec("delete from clash_links where subscription_id=?", id)
	}
	data := t.clashCipher().Seal(nil, nil, encode(next.Library), []byte(clashAAD))
	t.exec("update clash_config set revision=revision+1,payload=? where singleton=1", data)
	t.audit("保存 Clash 订阅配置", "", "")
	return t.clashView()
}

func (t tx) clashToken(id, nonce string) string {
	return base64.RawURLEncoding.EncodeToString(t.profileMAC("clash-subscription-link-v1", []byte(id+"\x00"+nonce)))
}

func (t tx) rotateClashLink(id string) string {
	nonce := random(32)
	token := t.clashToken(id, nonce)
	t.exec(`insert into clash_links values (?,?,?)
 on conflict(subscription_id) do update set nonce=excluded.nonce,token_hash=excluded.token_hash`,
		id, nonce, protocol.Hash([]byte(token)))
	return token
}

func (t tx) accelerationDomain() string {
	var domain string
	t.scan("select acceleration_domain from clash_config where singleton=1", nil, &domain)
	return domain
}

func (t tx) saveAccelerationDomain(raw []byte) M {
	var input struct {
		Domain *string `json:"domain"`
	}
	decode(raw, &input)
	require(input.Domain != nil, "请提供加速订阅域名")
	domain := strings.ToLower(strings.TrimSpace(*input.Domain))
	dot := strings.LastIndexByte(domain, '.')
	require(domain == "" || (dot > 0 && protocol.Host(domain) == domain && !strings.Contains(domain, ":") &&
		strings.Trim(domain[dot+1:], "0123456789") != ""), "请输入有效域名，例如 aa.com，无需协议、端口或路径")
	t.exec("update clash_config set acceleration_domain=? where singleton=1", domain)
	t.audit("设置加速订阅域名", domain, "")
	return M{"domain": domain}
}

func (t tx) clashLink(id, method string) (int, any) {
	if !slices.ContainsFunc(t.clashState().Library.Subscriptions, func(s clashSubscription) bool { return s.ID == id }) {
		fail(404, "NOT_FOUND", "订阅不存在")
	}
	var token string
	switch method {
	case http.MethodGet:
		var nonce, hash string
		if !t.scan("select nonce,token_hash from clash_links where subscription_id=?", []any{id}, &nonce, &hash) {
			fail(404, "NOT_FOUND", "订阅链接已停用")
		}
		token = t.clashToken(id, nonce)
		if protocol.Hash([]byte(token)) != hash {
			fail(503, "CLASH_KEY_MISMATCH", "订阅链接与当前签名密钥不匹配")
		}
	case http.MethodPost:
		token = t.rotateClashLink(id)
		t.audit("生成 Clash 订阅链接", id, "")
	case http.MethodDelete:
		t.exec("delete from clash_links where subscription_id=?", id)
		t.audit("停用 Clash 订阅链接", id, "")
		return http.StatusNoContent, nil
	default:
		fail(405, "METHOD_NOT_ALLOWED", "不支持此操作")
	}
	base := "/clash/" + token
	return http.StatusOK, M{"path": base + ".yaml", "v2raynPath": base + ".txt", "accelerationDomain": t.accelerationDomain()}
}

func (s *Server) subscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/clash/")
	token, ext, _ := strings.Cut(name, ".")
	if len(token) != 43 || (ext != "yaml" && ext != "txt") {
		http.NotFound(w, r)
		return
	}
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != 32 ||
		base64.RawURLEncoding.EncodeToString(decoded) != token {
		http.NotFound(w, r)
		return
	}
	var content []byte
	contentType := "application/yaml; charset=utf-8"
	e := s.transact(func(t tx) {
		var id string
		if !t.scan("select subscription_id from clash_links where token_hash=?", []any{protocol.Hash([]byte(token))}, &id) {
			return
		}
		c := t.clashState().Library
		i := slices.IndexFunc(c.Subscriptions, func(sub clashSubscription) bool { return sub.ID == id })
		if i < 0 {
			return
		}
		if ext == "txt" {
			contentType = "text/plain; charset=utf-8"
			content = t.v2rayNRender(c, c.Subscriptions[i])
		} else {
			content = t.clashRender(c, c.Subscriptions[i])
		}
	})
	if e != nil {
		// URL 和订阅内容都含凭据，不能写入应用日志。
		log.Printf("subscription generation failed: %T", e)
		http.Error(w, "Subscription unavailable", http.StatusServiceUnavailable)
		return
	}
	if content == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", fmt.Sprint(len(content)))
	if r.Method == http.MethodGet {
		_, _ = w.Write(content)
	}
}

type generatedClash struct {
	Proxies   []M          `yaml:"proxies"`
	Groups    []M          `yaml:"proxy-groups"`
	Providers map[string]M `yaml:"rule-providers,omitempty"`
	Rules     []string     `yaml:"rules"`
}

// 两种订阅共享节点范围、对外端点、顺序和重名处理，不能绕过旧订阅的节点限制。
func (t tx) subscriptionNodes(c clashSettings, sub clashSubscription, groups []clashPolicy) []clashChoice {
	available := t.subscriptionChoices()
	byID := map[string]clashChoice{}
	used := map[string]bool{}
	for _, p := range groups {
		used[p.Name] = true
	}
	// 当组或转发重名时按稳定的转发顺序分配序号，不把端口混进显示名。
	routes := c.selectedRoutes(sub, groups, available)
	selected := make(map[string]bool, len(routes))
	for _, id := range routes {
		selected[id] = true
	}
	for _, n := range available {
		if !selected[n.ID] {
			continue
		}
		base := n.Name
		for index := 2; used[n.Name] || slices.Contains(clashReserved, strings.ToUpper(n.Name)); index++ {
			n.Name = fmt.Sprintf("%s (%d)", base, index)
		}
		used[n.Name] = true
		byID[n.ID] = n
	}
	nodes := make([]clashChoice, 0, len(routes))
	for _, id := range routes {
		if n, ok := byID[id]; ok {
			nodes = append(nodes, n)
		}
	}
	return nodes
}

func (t tx) clashRender(c clashSettings, sub clashSubscription) []byte {
	cfg := generatedClash{Proxies: []M{}, Groups: []M{}, Providers: map[string]M{}}
	groups := c.selectedPolicies(sub)
	policies := map[string]clashPolicy{}
	for _, p := range groups {
		policies[p.ID] = p
	}
	sets := map[string]clashSet{}
	for _, set := range c.Sets {
		sets[set.ID] = set
	}
	nodeNames := map[string]string{}
	allNames := []string{}
	for _, n := range t.subscriptionNodes(c, sub, groups) {
		p := t.subscriptionProfile(n)
		node := M{"name": n.Name, "server": n.host, "port": n.port, "udp": n.udp}
		switch p.Protocol {
		case "Shadowsocks":
			node["type"], node["cipher"], node["password"] = "ss", p.Method, p.Password
		case "Vless":
			node["type"], node["network"], node["tls"] = "vless", "tcp", true
			node["uuid"], node["flow"], node["servername"] = p.UUID, "xtls-rprx-vision", p.SNI
			node["client-fingerprint"] = p.clientFingerprint()
			node["reality-opts"] = M{"public-key": p.PublicKey, "short-id": p.ShortID}
		default:
			continue
		}
		cfg.Proxies = append(cfg.Proxies, node)
		nodeNames[n.ID] = n.Name
		if !n.Standalone {
			allNames = append(allNames, n.Name)
		}
	}
	target := func(id string) string {
		if node, ok := nodeTarget(id); ok {
			if name := nodeNames[node]; name != "" {
				return name
			}
			// 转发停用不应把此规则放行或转到默认组。
			return "REJECT"
		}
		if p, ok := policies[id]; ok {
			return p.Name
		}
		return id
	}
	for _, r := range c.Rules {
		if !r.Enabled || !slices.Contains(sub.Rules, r.ID) {
			continue
		}
		value := r.Value
		if r.Match == "RULE-SET" {
			set := sets[r.Value]
			value = set.Name
			p := M{"type": set.Source, "behavior": set.Behavior}
			if set.Source == "http" {
				p["format"], p["url"], p["interval"] = set.Format, set.URL, set.Interval
			} else {
				p["payload"] = clashEntries(set.Payload)
			}
			cfg.Providers[set.Name] = p
		}
		cfg.Rules = append(cfg.Rules, r.Match+","+value+","+target(r.Target))
	}
	cfg.Rules = append(cfg.Rules, "MATCH,"+target(sub.Fallback))
	for _, p := range groups {
		members := []string{}
		if p.All {
			members = allNames
		} else if len(sub.Nodes) > 0 && len(p.Nodes) > 0 {
			for _, id := range sub.Nodes {
				if name := nodeNames[id]; name != "" && slices.Contains(p.Nodes, id) {
					members = append(members, name)
				}
			}
		} else {
			for _, m := range p.Members {
				if id, node := strings.CutPrefix(m, "node:"); node {
					if name := nodeNames[id]; name != "" {
						members = append(members, name)
					}
				} else {
					members = append(members, target(strings.TrimPrefix(m, "group:")))
				}
			}
		}
		kind := p.Type
		if len(members) == 0 {
			// 临时无可用节点时保留规则引用，但不把原代理流量改成直连。
			members, kind = []string{"REJECT"}, "select"
		}
		g := M{"name": p.Name, "type": kind, "proxies": members}
		if kind != "select" {
			g["url"], g["interval"] = p.URL, p.Interval
		}
		cfg.Groups = append(cfg.Groups, g)
	}
	i := slices.IndexFunc(c.Templates, func(temp clashTemplate) bool { return temp.ID == sub.Template })
	if i < 0 {
		panic(errors.New("missing subscription template"))
	}
	header := c.Templates[i].Header
	end, indent, e := clashHeader(header)
	check(e)
	var appended bytes.Buffer
	y := yaml.NewEncoder(&appended)
	y.SetIndent(2)
	check(y.Encode(cfg))
	check(y.Close())
	generated := strings.TrimSuffix(appended.String(), "\n")
	padding := strings.Repeat(" ", indent)
	if indent > 0 {
		generated = padding + strings.ReplaceAll(generated, "\n", "\n"+padding)
	}
	eol := "\n"
	if strings.Contains(header, "\r\n") {
		eol = "\r\n"
		generated = strings.ReplaceAll(generated, "\n", eol)
	}
	before := header[:end]
	if before != "" && before != "\uFEFF" && !strings.HasSuffix(before, "\n") {
		before += eol
	}
	return []byte(before + generated + eol + header[end:])
}
