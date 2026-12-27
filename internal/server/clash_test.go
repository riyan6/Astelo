package server

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestClashSubscriptionHTTP(t *testing.T) {
	s := database(t)
	s.Measure = false
	const email, pass = "fixture@example.org", "local-fixture-password"
	if err := s.Admin(email, pass, false); err != nil {
		t.Fatal(err)
	}
	public, _, _ := ed25519.GenerateKey(nil)
	pub2, _, _ := ed25519.GenerateKey(nil)
	ss := profile{Protocol: "Shadowsocks", Exit: "A", Port: 19001, Host: "ss.example", Method: "aes-256-gcm", Password: "fixture-SS-password"}
	v1 := profile{Protocol: "Vless", Exit: "B", Port: 19002, Host: "v1.example", UUID: "aa000000-0000-4000-8000-000000000000",
		SNI: "front.example", ShortID: "aa", PublicKey: base64.RawURLEncoding.EncodeToString(public)}
	v2 := v1
	v2.Port, v2.Host, v2.PublicKey = 19003, "v2.example", base64.RawURLEncoding.EncodeToString(pub2)
	on := true
	var ssID, v1ID, v2ID string
	verify(t, s, "", func(x tx) {
		x.addLine(Line{Asset: Asset{ID: "L", Name: "东京入口", Region: "日本", Host: "line.example"},
			EntryHost: "external.example", EntryPort: 4430, ListenPort: 8443, Additional: []EntryMapping{{EntryHost: "other-entry.example", EntryPort: 8444, ListenPort: 9443}}})
		for _, id := range []string{"A", "B"} {
			x.addExit(Exit{Asset: Asset{ID: id, Name: id, Region: "日本", Host: "exit-" + strings.ToLower(id) + ".example"},
				Port: 443, Protocol: "TCP", Group: "sample"})
		}
		ssID = x.changeProfile("POST", "", encode(ss))
		v1ID = x.changeProfile("POST", "", encode(v1))
		v2ID = x.changeProfile("POST", "", encode(v2))
		x.rule(Rule{ID: "S", Name: "香港", Line: "L", Exit: "A", Port: 8443, Enabled: &on, UDP: &on, ProfileID: ssID, ProfileIDs: []string{ssID}}, nil, saveRule)
		x.rule(Rule{ID: "V", Name: "香港", Line: "L", Exit: "B", Port: 9443, Enabled: &on, ProfileID: v1ID, ProfileIDs: []string{v1ID, v2ID}}, nil, saveRule)
	})
	var upstreamCalls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { upstreamCalls.Add(1) }))
	t.Cleanup(upstream.Close)
	web := httptest.NewTLSServer(s.Handler())
	t.Cleanup(web.Close)
	var auth *http.Cookie
	var csrf string
	request := func(method, path string, data any, admin bool, status int) (*http.Response, []byte) {
		t.Helper()
		var body []byte
		if data != nil {
			body = encode(data)
		}
		req, err := http.NewRequest(method, web.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", s.Origin)
		req.Header.Set("Content-Type", "application/json")
		if admin && auth != nil {
			req.AddCookie(auth)
			req.Header.Set("X-CSRF-Token", csrf)
		}
		out, err := web.Client().Do(req)
		if err != nil {
			t.Fatal("HTTP request failed:", err)
		}
		defer out.Body.Close()
		payload, err := io.ReadAll(out.Body)
		if err != nil || out.StatusCode != status {
			t.Fatalf("%s: want %d, got %d; body=%s error=%v", method, status, out.StatusCode, payload, err)
		}
		return out, payload
	}
	request("GET", "/api/v1/clash", nil, false, 401)
	login, b := request("POST", "/api/v1/auth/login", M{"email": email, "password": pass}, false, 200)
	auth = login.Cookies()[0]
	var tokens struct{ CSRFToken string }
	if err := json.Unmarshal(b, &tokens); err != nil || tokens.CSRFToken == "" {
		t.Fatal("login did not issue CSRF")
	}
	csrf = tokens.CSRFToken
	exportAPI := "/api/v1/profiles/" + v1ID + "/export"
	request("POST", exportAPI, M{}, false, 401)
	request("GET", exportAPI, nil, true, 404)
	savedCSRF := csrf
	csrf = ""
	request("POST", exportAPI, M{}, true, 403)
	csrf = savedCSRF
	request("POST", "/api/v1/profiles/missing/export", M{}, true, 422)
	resp, direct := request("POST", exportAPI, M{}, true, 200)
	var exported struct{ Link string }
	if json.Unmarshal(direct, &exported) != nil || !strings.Contains(resp.Header.Get("Cache-Control"), "no-store") ||
		!strings.HasPrefix(exported.Link, "vless://"+v1.UUID+"@v1.example:19002?") || !strings.HasSuffix(exported.Link, "#B") {
		t.Fatal("profile export must use the individual service endpoint and fall back to the landing name")
	}
	_, network := request("GET", "/api/v1/network", nil, true, 200)
	if bytes.Contains(network, []byte(v1.UUID)) || bytes.Contains(network, []byte(ss.Password)) || bytes.Contains(network, []byte("vless://")) {
		t.Fatal("network list leaked private profile fields")
	}
	_, b = request("GET", "/api/v1/clash", nil, true, 200)
	var choices struct{ Nodes []clashChoice }
	if err := json.Unmarshal(b, &choices); err != nil || len(choices.Nodes) != 2 || strings.Contains(string(b), ss.Password) || strings.Contains(string(b), v1.UUID) {
		t.Fatal("available forwards missing or leaked private profile fields")
	}
	header := "# 手写开头\nport: 7890 # 仅客户端\nsecret: demo-local-controller-password\ndns:\n  # 行内注释及缩进必须保留\n  enable: true\n  nameserver-policy:\n    geosite:cn,private: [https://doh.pub/dns-query]\n"
	edit := clashEdit{Library: clashSettings{
		Subscriptions: []clashSubscription{{ID: "s1", Name: "日常订阅", Kind: "subscriptions", Template: "t", Nodes: []string{choices.Nodes[0].ID, choices.Nodes[1].ID}, Rules: []string{"r"}, Fallback: "p"}},
		Templates:     []clashTemplate{{ID: "t", Kind: "templates", Name: "DNS 分流", Header: header}},
		Policies:      []clashPolicy{{ID: "p", Kind: "policies", Name: "切换入口", Type: "select", All: true}},
		Rules:         []clashRule{{ID: "r", Kind: "rules", Enabled: true, Match: "RULE-SET", Value: "set", Target: "p"}},
		Sets:          []clashSet{{ID: "set", Kind: "sets", Name: "开发工具", Source: "http", Behavior: "domain", Format: "yaml", URL: upstream.URL + "/fixture.yaml", Interval: 86400}},
	}}
	request("PUT", "/api/v1/clash", edit, true, 200)
	request("PUT", "/api/v1/clash", edit, true, 409)
	const linkAPI = "/api/v1/clash/links/s1"
	readLink := func(method string, body any) string {
		t.Helper()
		_, raw := request(method, linkAPI, body, true, 200)
		var result struct{ Path, V2raynPath string }
		if json.Unmarshal(raw, &result) != nil || !strings.HasPrefix(result.Path, "/clash/") ||
			result.V2raynPath != strings.TrimSuffix(result.Path, ".yaml")+".txt" ||
			!strings.HasSuffix(result.Path, ".yaml") || len(result.Path) != len("/clash/")+43+len(".yaml") ||
			strings.Contains(result.Path, ss.Password) || strings.Contains(result.Path, "s1/") {
			t.Fatal("subscription URL is not an opaque path")
		}
		return result.Path
	}
	link := readLink("GET", nil)
	const domainAPI = "/api/v1/clash/domain"
	request("GET", domainAPI, nil, false, 401)
	for _, invalid := range []string{"aa.com/path", "aa.com@evil.example", "https://aa.com", "127.0.0.1", "aa.com:443"} {
		request("PUT", domainAPI, M{"domain": invalid}, true, 422)
	}
	for _, domain := range []string{"aa.com", ""} {
		request("PUT", domainAPI, M{"domain": strings.ToUpper(domain)}, true, 200)
		_, raw := request("GET", domainAPI, nil, true, 200)
		var setting struct{ Domain string }
		decode(raw, &setting)
		_, raw = request("GET", linkAPI, nil, true, 200)
		var result struct{ Path, V2raynPath, AccelerationDomain string }
		decode(raw, &result)
		if setting.Domain != domain || result.AccelerationDomain != domain || result.Path != link || result.V2raynPath != strings.TrimSuffix(link, ".yaml")+".txt" {
			t.Fatal("unexpected acceleration domain or changed subscription paths")
		}
	}
	txt := strings.TrimSuffix(link, ".yaml") + ".txt"
	request("POST", txt, nil, false, 405)
	request("GET", txt+".yaml", nil, false, 404)
	request("GET", "/clash/"+strings.Repeat("A", 43)+".txt", nil, false, 404)
	getLinks := func(count int) []*url.URL {
		t.Helper()
		resp, raw := request("GET", txt, nil, false, 200)
		decoded, err := base64.StdEncoding.Strict().DecodeString(string(raw))
		if err != nil || bytes.ContainsAny(raw, "\r\n") || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" ||
			!strings.Contains(resp.Header.Get("Cache-Control"), "no-store") {
			t.Fatal("invalid v2rayN encoding or cache headers")
		}
		if len(decoded) == 0 && count == 0 {
			return nil
		}
		lines := strings.Split(string(decoded), "\n")
		if len(lines) != count {
			t.Fatalf("expected %d subscription links, got %d", count, len(lines))
		}
		links := make([]*url.URL, len(lines))
		for i, line := range lines {
			u, err := url.Parse(line)
			if err != nil || (u.Scheme != "ss" && u.Scheme != "vless") {
				t.Fatal("invalid node link")
			}
			links[i] = u
		}
		return links
	}
	feed := getLinks(2)
	authSS, err := base64.RawURLEncoding.DecodeString(feed[0].User.Username())
	if err != nil || string(authSS) != ss.Method+":"+ss.Password || feed[0].Host != "external.example:4430" ||
		feed[0].Fragment != "香港" || feed[1].Host != "other-entry.example:8444" || feed[1].Fragment != "香港 (2)" ||
		feed[1].User.Username() != v1.UUID || feed[1].Query().Get("pbk") != v1.PublicKey ||
		feed[1].Query().Get("fp") != "chrome" || feed[1].Query().Get("sid") != v1.ShortID ||
		feed[1].Query().Get("sni") != v1.SNI || feed[1].Query().Get("flow") != "xtls-rprx-vision" ||
		feed[1].Query().Get("security") != "reality" || feed[1].Query().Get("type") != "tcp" {
		t.Fatal("v2rayN must contain correctly named public endpoints and active credentials")
	}
	request("GET", linkAPI, nil, false, 401)
	request("GET", "/clash/"+strings.Repeat("A", 43)+".yaml", nil, false, 404)
	request("GET", "/clash/unknown.yaml", nil, false, 404)
	getYAML := func(prefix string) generatedClash {
		t.Helper()
		resp, raw := request("GET", link, nil, false, 200)
		if !bytes.HasPrefix(raw, []byte(prefix+"proxies:")) || resp.Header.Get("Content-Type") != "application/yaml; charset=utf-8" ||
			!strings.Contains(resp.Header.Get("Cache-Control"), "no-store") {
			t.Fatal("raw template, content type or cache policy incorrect")
		}
		var generated generatedClash
		if err := yaml.Unmarshal(raw, &generated); err != nil {
			t.Fatal("unparseable subscription", err)
		}
		return generated
	}
	out := getYAML(header)
	if len(out.Proxies) != 2 || out.Proxies[0]["server"] != "external.example" || out.Proxies[0]["port"] != 4430 ||
		out.Proxies[0]["udp"] != true || out.Proxies[1]["udp"] != false || out.Proxies[0]["password"] != ss.Password || out.Proxies[1]["server"] != "other-entry.example" ||
		out.Proxies[1]["port"] != 8444 || out.Proxies[1]["uuid"] != v1.UUID || out.Proxies[1]["flow"] != "xtls-rprx-vision" ||
		!slices.Equal(out.Rules, []string{"RULE-SET,开发工具,切换入口", "MATCH,切换入口"}) || out.Providers["开发工具"]["url"] != upstream.URL+"/fixture.yaml" {
		t.Fatal("compiled config did not contain selected public entry and generated rule/group/profile fields")
	}
	verify(t, s, "", func(x tx) {
		x.saveProfiles(Rule{ID: "V", ProfileID: v2ID, ProfileIDs: []string{v1ID, v2ID}})
		if x.scan("select 1 from clash_config where instr(payload,?)>0", []any{[]byte("demo-local-controller-password")}, new(int)) ||
			x.scan("select 1 from audit where instr(detail,?)>0", []any{link}, new(int)) {
			t.Fatal("template or link stored in plaintext or audit")
		}
	})
	edit.Revision = 1
	edit.Library.Templates[0].Header = "# 更新的开头\n" + header
	request("PUT", "/api/v1/clash", edit, true, 200)
	p := getYAML(edit.Library.Templates[0].Header)
	if p.Proxies[1]["reality-opts"].(map[string]any)["public-key"] != v2.PublicKey || readLink("GET", nil) != link ||
		getLinks(2)[1].Query().Get("pbk") != v2.PublicKey {
		t.Fatal("refresh did not resolve the current active profile with the unchanged URL")
	}
	if p.Proxies[0]["name"] != "香港" || p.Proxies[1]["name"] != "香港 (2)" ||
		!slices.Equal(p.Groups[0]["proxies"].([]any), []any{"香港", "香港 (2)"}) {
		t.Fatal("duplicate forward names must be distinct and match their group references")
	}

	// beta.13 指定组的成员选择顺序与实际的订阅节点顺序可能不同。
	verify(t, s, "", func(x tx) {
		legacy := x.clashState().Library
		g := &legacy.Policies[0]
		g.All, g.Members = false, nil
		g.Nodes = []string{choices.Nodes[1].ID, choices.Nodes[0].ID}
		legacy.normalize()
		legacy.validate()
		var saved clashSettings
		decode(encode(legacy), &saved)
		saved.normalize()
		var compiled generatedClash
		if yaml.Unmarshal(x.clashRender(saved, saved.Subscriptions[0]), &compiled) != nil ||
			!slices.Equal(compiled.Groups[0]["proxies"].([]any), []any{"香港", "香港 (2)"}) {
			t.Fatal("legacy member priority changed on load or resave")
		}
	})
	// 旧订阅只选一条转发时，即使该组选择了“全部”，也不能附带其他凭据。
	edit.Revision = 2
	edit.Library.Subscriptions[0].Nodes = []string{choices.Nodes[0].ID}
	request("PUT", "/api/v1/clash", edit, true, 200)
	p = getYAML(edit.Library.Templates[0].Header)
	if len(p.Proxies) != 1 || p.Proxies[0]["server"] != "external.example" || readLink("GET", nil) != link ||
		getLinks(1)[0].Host != "external.example:4430" {
		t.Fatal("old subscription scope or URL changed")
	}

	var auto clashEdit
	decode(encode(edit), &auto)
	auto.Revision = 3
	lib := &auto.Library
	route := "node:" + choices.Nodes[0].ID
	lib.Policies = []clashPolicy{
		{ID: "root", Kind: "policies", Type: "select", Name: "分流", Members: []string{"group:mid", "DIRECT", route, "REJECT"}},
		{ID: "mid", Kind: "policies", Type: "fallback", Name: "备用", Members: []string{"group:leaf"}, URL: "https://check.example", Interval: 90},
		{ID: "leaf", Kind: "policies", Type: "url-test", Name: "测速", Members: []string{route}, URL: "https://check.example", Interval: 180},
		{ID: "other", Kind: "policies", Type: "select", Name: "未选", All: true},
	}
	lib.Rules = []clashRule{
		{ID: "first", Kind: "rules", Match: "DOMAIN", Value: "test.example", Target: "REJECT", Enabled: true},
		{ID: "second", Kind: "rules", Match: "DOMAIN-SUFFIX", Value: "example.org", Target: "root", Enabled: true},
		{ID: "off", Kind: "rules", Match: "RULE-SET", Value: "set", Target: "other"},
		{ID: "omitted", Kind: "rules", Match: "RULE-SET", Value: "set", Target: "other", Enabled: true},
	}
	sub := &lib.Subscriptions[0]
	sub.Nodes, sub.Rules, sub.Fallback = nil, []string{"second", "off", "first"}, "DIRECT"
	// 校验所有组（含暂未使用的组），非法引用不覆盖已发布的配置。
	for _, bad := range [][]string{{"group:leaf"}, {"group:root"}, {"group:missing"}, {"node:missing"}, {"REJCT"}, {"DIRECT", "DIRECT"}, {}} {
		lib.Policies[2].Members = bad
		request("PUT", "/api/v1/clash", auto, true, 422)
	}
	lib.Policies[2].Members = []string{route}
	request("PUT", "/api/v1/clash", auto, true, 200)
	p = getYAML(lib.Templates[0].Header)
	if len(p.Proxies) != 1 || p.Proxies[0]["name"] != "香港" || len(p.Groups) != 3 || len(p.Providers) != 0 ||
		getLinks(1)[0].Host != "external.example:4430" ||
		!slices.Equal(p.Groups[0]["proxies"].([]any), []any{"备用", "DIRECT", "香港", "REJECT"}) ||
		!slices.Equal(p.Groups[1]["proxies"].([]any), []any{"测速"}) ||
		!slices.Equal(p.Groups[2]["proxies"].([]any), []any{"香港"}) ||
		!slices.Equal(p.Rules, []string{"DOMAIN,test.example,REJECT", "DOMAIN-SUFFIX,example.org,分流", "MATCH,DIRECT"}) {
		t.Fatal("wrong automatic closure, member order, rules, disabled rule or unreferenced node leaked")
	}
	auto.Revision++
	lib.Rules[0], lib.Rules[1] = lib.Rules[1], lib.Rules[0]
	lib.Policies[0], lib.Policies[2] = lib.Policies[2], lib.Policies[0]
	request("PUT", "/api/v1/clash", auto, true, 200)
	p = getYAML(lib.Templates[0].Header)
	if p.Groups[0]["name"] != "测速" || p.Groups[2]["name"] != "分流" ||
		!slices.Equal(p.Rules, []string{"DOMAIN-SUFFIX,example.org,分流", "DOMAIN,test.example,REJECT", "MATCH,DIRECT"}) {
		t.Fatal("global drag order did not survive save and URL refresh")
	}
	auto.Revision++
	sub.Rules, sub.Fallback, sub.PolicyOrder = nil, "root", []string{"mid", "root", "leaf"}
	lib.Policies[0].Name = "香港" // 与转发同名，重命名后所有引用仍然有效。
	request("PUT", "/api/v1/clash", auto, true, 200)
	p = getYAML(lib.Templates[0].Header)
	if len(p.Groups) != 3 || p.Groups[0]["name"] != "备用" || p.Groups[1]["name"] != "分流" ||
		p.Groups[2]["name"] != "香港" || p.Proxies[0]["name"] != "香港 (2)" ||
		!slices.Equal(p.Groups[1]["proxies"].([]any), []any{"备用", "DIRECT", "香港 (2)", "REJECT"}) ||
		!slices.Equal(p.Rules, []string{"MATCH,分流"}) || readLink("GET", nil) != link {
		t.Fatal("per-subscription order, fallback closure, collision or URL refresh incorrect")
	}
	auto.Revision++
	sub.Fallback = "REJECT"
	request("PUT", "/api/v1/clash", auto, true, 200)
	p = getYAML(lib.Templates[0].Header)
	getLinks(0)
	if len(p.Proxies) != 0 || len(p.Groups) != 0 || !slices.Equal(p.Rules, []string{"MATCH,REJECT"}) {
		t.Fatal("group order must not add unused groups or nodes to a built-in-only subscription")
	}
	edit.Revision = auto.Revision + 1
	edit.Library.Subscriptions[0].Nodes = []string{choices.Nodes[0].ID, choices.Nodes[1].ID}
	request("PUT", "/api/v1/clash", edit, true, 200)
	resp, head := request("HEAD", link, nil, false, 200)
	if len(head) != 0 || resp.Header.Get("Content-Length") == "0" {
		t.Fatal("HEAD did not report file metadata")
	}
	resp, head = request("HEAD", txt, nil, false, 200)
	if len(head) != 0 || resp.Header.Get("Content-Length") == "0" || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatal("HEAD did not report v2rayN metadata")
	}
	verify(t, s, "", func(x tx) {
		x.exec("delete from rules where id='S'")
		x.rule(Rule{ID: "S", Name: "香港", Line: "L", Exit: "A", Port: 8443, Enabled: &on, ProfileID: ssID, ProfileIDs: []string{ssID}}, nil, saveRule)
	})
	if p := getYAML(edit.Library.Templates[0].Header); len(p.Proxies) != 1 {
		t.Fatal("recreated forwarding ID silently inherited an old subscription")
	}
	verify(t, s, "", func(x tx) { x.exec("update rules set enabled=0 where id='V'") })
	p = getYAML(edit.Library.Templates[0].Header)
	if len(p.Proxies) != 0 || p.Groups[0]["proxies"].([]any)[0] != "REJECT" {
		t.Fatal("missing nodes should not fall back to direct")
	}
	request("GET", "/api/v1/backup", nil, true, 409)
	request("DELETE", linkAPI, nil, true, 204)
	request("GET", link, nil, false, 404)
	request("GET", txt, nil, false, 404)
	request("GET", linkAPI, nil, true, 404)
	newLink := readLink("POST", M{})
	if newLink == link {
		t.Fatal("new link reused revoked token")
	}
	request("GET", newLink, nil, false, 200)
	newTxt := strings.TrimSuffix(newLink, ".yaml") + ".txt"
	request("GET", newTxt, nil, false, 200)
	request("GET", txt, nil, false, 404)
	request("GET", link, nil, false, 404)
	edit.Revision++
	edit.Library.Subscriptions = nil
	request("PUT", "/api/v1/clash", edit, true, 200)
	request("GET", newLink, nil, false, 404)
	request("GET", newTxt, nil, false, 404)
	if upstreamCalls.Load() > 0 {
		t.Fatal("rule provider URL was fetched by the server")
	}
}

func TestShareLinkEscaping(t *testing.T) {
	const name = "东京 + 台北 #1 / 100%"
	ss := profile{Protocol: "Shadowsocks", Method: "2022-blake3-aes-128-gcm", Password: "++//AAECAwQFBgcICQoLDA=="}
	link := ss.shareLink(name, "2001:db8::1", 12345)
	u, err := url.Parse(link)
	if err != nil || u.Host != "[2001:db8::1]:12345" || u.Fragment != name ||
		!strings.HasPrefix(link, "ss://2022-blake3-aes-128-gcm:%2B%2B%2F%2F") || strings.ContainsAny(link, "+ \r\n") {
		t.Fatal("SIP002 2022 URI lost credentials, IPv6 brackets or remark")
	}
	if password, ok := u.User.Password(); !ok || password != ss.Password {
		t.Fatal("Shadowsocks 2022 key did not round-trip")
	}
	v := profile{Protocol: "Vless", UUID: "aa000000-0000-4000-8000-000000000000", Fingerprint: "firefox", SpiderX: "/a ?x=1+2&name=测试#3"}
	uri, err := url.Parse(v.shareLink(name, "test.example", 443))
	if err != nil || uri.Fragment != name || uri.Query().Get("spx") != v.SpiderX || uri.Query().Get("fp") != "firefox" ||
		uri.Query().Has("sid") || uri.Query().Get("encryption") != "none" {
		t.Fatal("Vless REALITY options did not round-trip")
	}
}

func TestClashTemplateHeaders(t *testing.T) {
	for _, h := range []string{"", "# comment", "---\n# comment\n...\n", "dns: {enable: true}\n", "  port: 7890\n  dns:\n    enable: true\n"} {
		if _, _, e := clashHeader(h); e != nil {
			t.Fatalf("valid header rejected: %s", e)
		}
	}
	for _, h := range []string{"port: 7890\n---\nport: 7891\n", "'proxies': []\n", "port: 7890\nport: 7891\n", "foo: [\n", "base: &x {rules: []}\n<<: *x\n"} {
		if _, _, e := clashHeader(h); e == nil {
			t.Fatal("accepted invalid, duplicate or generated header keys")
		}
	}
}

func TestClashVaultAfterReopen(t *testing.T) {
	s := database(t)
	var file string
	if e := s.DB.QueryRow("select file from pragma_database_list where name='main'").Scan(&file); e != nil {
		t.Fatal(e)
	}
	key := s.signingKey
	verify(t, s, "", func(x tx) {
		c := clashSettings{Templates: []clashTemplate{{ID: "one", Kind: "templates", Name: "One", Header: "port: 7890\n"}}}
		x.saveClash(encode(clashEdit{Library: c}))
	})
	if e := s.DB.Close(); e != nil {
		t.Fatal(e)
	}
	r, e := Open(file)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { r.DB.Close() })
	if e := r.SetSigningKey(key.Public().(ed25519.PublicKey), key); e != nil {
		t.Fatal(e)
	}
	verify(t, r, "", func(x tx) {
		if x.clashState().Library.Templates[0].Header != "port: 7890\n" {
			t.Fatal("encrypted configuration did not persist")
		}
	})
}
