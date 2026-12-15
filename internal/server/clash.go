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
	ID     string `json:"id"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
	host   string
	port   int
	active string
}

// 只读取启用的、已配置协议的转发。始终使用入站对外映射，不将落地地址或监听端口交给客户端。
func (t tx) clashChoices() []clashChoice {
	list := []clashChoice{}
	names := map[string]bool{}
	t.each(`select cr.id, r.name, coalesce(m.entry_host,l.host), coalesce(m.entry_port,r.port), p.id
 from rules r join clash_routes cr on cr.rule_id=r.id join lines l on l.id=r.line_id
 left join line_mappings m on m.id=l.id and m.listen_port=r.port
 join rule_profiles rp on rp.rule_id=r.id and rp.position=0
 join exit_profiles p on p.id=rp.profile_id and p.exit_id=r.exit_id
 where r.enabled order by r.rowid`, nil, func(row *sql.Rows) {
		var n clashChoice
		var label string
		check(row.Scan(&n.ID, &label, &n.host, &n.port, &n.active))
		if protocol.Host(n.host) == "" || n.port <= 0 || n.port > 65535 {
			return
		}
		label = strings.ReplaceAll(label, ",", "，")
		n.Name = fmt.Sprintf("%s · %d", label, n.port)
		if names[n.Name] {
			n.Name = fmt.Sprintf("%s · %s", n.Name, n.ID)
		}
		names[n.Name] = true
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
	return M{"revision": state.Revision, "library": state.Library, "nodes": t.clashChoices(), "links": links}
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
	for _, route := range t.clashChoices() {
		available[route.ID] = route
	}
	for _, s := range next.Library.Subscriptions {
		old, exists := was[s.ID]
		delete(was, s.ID)
		// 停用或删除转发不阻止修改无关模板。新选择必须仍可用。
		if !exists || !slices.Equal(old.Nodes, s.Nodes) {
			for _, id := range s.Nodes {
				require(available[id].ID != "", "所选转发已停用或缺少落地协议，请重新选择")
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
	return http.StatusOK, M{"path": "/clash/" + token + ".yaml"}
}

func (s *Server) clashYAML(w http.ResponseWriter, r *http.Request) {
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
	token, ok := strings.CutSuffix(name, ".yaml")
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if !ok || len(token) != 43 || err != nil || len(decoded) != 32 ||
		base64.RawURLEncoding.EncodeToString(decoded) != token {
		http.NotFound(w, r)
		return
	}
	var content []byte
	e := s.transact(func(t tx) {
		var id string
		if !t.scan("select subscription_id from clash_links where token_hash=?", []any{protocol.Hash([]byte(token))}, &id) {
			return
		}
		c := t.clashState().Library
		i := slices.IndexFunc(c.Subscriptions, func(sub clashSubscription) bool { return sub.ID == id })
		if i >= 0 {
			content = t.clashRender(c, c.Subscriptions[i])
		}
	})
	if e != nil {
		// GET 的 URL 是凭据，不应写入应用日志；错误细节也可能包含 YAML 内容。
		log.Printf("clash subscription generation failed: %T", e)
		http.Error(w, "Subscription unavailable", http.StatusServiceUnavailable)
		return
	}
	if content == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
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

func (t tx) clashRender(c clashSettings, sub clashSubscription) []byte {
	cfg := generatedClash{Proxies: []M{}, Groups: []M{}, Providers: map[string]M{}}
	byID := map[string]clashChoice{}
	for _, n := range t.clashChoices() {
		byID[n.ID] = n
	}
	policies := map[string]clashPolicy{}
	for _, p := range c.Policies {
		policies[p.ID] = p
	}
	sets := map[string]clashSet{}
	for _, set := range c.Sets {
		sets[set.ID] = set
	}
	selected := []clashChoice{}
	for _, id := range sub.Nodes {
		n := byID[id]
		if n.ID == "" {
			continue
		}
		_, p := t.readProfile(n.active)
		// 唯一名称让同一订阅里的节点、策略组互不覆盖。
		for slices.ContainsFunc(c.Policies, func(g clashPolicy) bool { return g.Name == n.Name }) ||
			slices.ContainsFunc(selected, func(v clashChoice) bool { return v.Name == n.Name }) {
			n.Name += " · " + n.ID
		}
		node := M{"name": n.Name, "server": n.host, "port": n.port, "udp": false}
		switch p.Protocol {
		case "Shadowsocks":
			node["type"], node["cipher"], node["password"] = "ss", p.Method, p.Password
		case "Vless":
			node["type"], node["network"], node["tls"] = "vless", "tcp", true
			node["uuid"], node["flow"], node["servername"] = p.UUID, "xtls-rprx-vision", p.SNI
			fp := p.Fingerprint
			if fp == "" {
				fp = "chrome"
			}
			node["client-fingerprint"] = fp
			node["reality-opts"] = M{"public-key": p.PublicKey, "short-id": p.ShortID}
		default:
			continue
		}
		cfg.Proxies = append(cfg.Proxies, node)
		selected = append(selected, n)
	}
	target := func(id string) string {
		if p, ok := policies[id]; ok {
			return p.Name
		}
		return id
	}
	needed := map[string]bool{sub.Fallback: true}
	for _, id := range sub.Policies {
		needed[id] = true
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
		needed[r.Target] = true
	}
	cfg.Rules = append(cfg.Rules, "MATCH,"+target(sub.Fallback))
	for _, p := range c.Policies {
		if !needed[p.ID] {
			continue
		}
		members := []string{}
		for _, n := range selected {
			if p.All || slices.Contains(p.Nodes, n.ID) {
				members = append(members, n.Name)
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
