package server

import (
	"astral/migrations"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestDirectNodeSubscriptionsHTTP(t *testing.T) {
	s := database(t)
	s.Measure = false
	const email, pass = "fixture@example.org", "local-fixture-password"
	if e := s.Admin(email, pass, false); e != nil {
		t.Fatal(e)
	}
	on := true
	var forwards []clashChoice
	verify(t, s, "", func(x tx) {
		x.addLine(Line{Asset: Asset{ID: "L", Name: "模拟入口", Region: "日本", Host: "line.example"}, EntryHost: "public.example", EntryPort: 4430, ListenPort: 8443,
			Additional: []EntryMapping{{EntryHost: "extra.example", EntryPort: 4444, ListenPort: 9443}}})
		x.addExit(Exit{Asset: Asset{ID: "E", Name: "模拟落地", Region: "日本", Host: "landing.example"}, Port: 443, Protocol: "TCP", Group: "fixture"})
		p := x.changeProfile("POST", "", encode(profile{Exit: "E", Host: "landing.example", Port: 10443, Protocol: "Shadowsocks", Method: "aes-256-gcm", Password: "forward-fixture"}))
		for i, r := range []string{"F", "X"} {
			x.rule(Rule{ID: r, Name: []string{"日本", "额外转发"}[i], Line: "L", Exit: "E", Port: []int{8443, 9443}[i], Enabled: &on, ProfileID: p, ProfileIDs: []string{p}}, nil, saveRule)
		}
		forwards = x.clashChoices()
	})
	if len(forwards) != 2 {
		t.Fatal("missing fixture forwards")
	}
	web := httptest.NewTLSServer(s.Handler())
	defer web.Close()
	var cookie *http.Cookie
	var csrf string
	call := func(method, path string, body any, auth bool, match string, want int) []byte {
		t.Helper()
		var b []byte
		if body != nil {
			b = encode(body)
		}
		req, e := http.NewRequest(method, web.URL+path, bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", s.Origin)
		if auth {
			req.AddCookie(cookie)
			req.Header.Set("X-CSRF-Token", csrf)
		}
		if match != "" {
			req.Header.Set("If-Match", match)
		}
		out, e := web.Client().Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer out.Body.Close()
		raw, e := io.ReadAll(out.Body)
		if e != nil || out.StatusCode != want {
			t.Fatalf("%s path kind %s returned %d, wanted %d: %v", method, strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")[0], out.StatusCode, want, e)
		}
		if cookie == nil && len(out.Cookies()) > 0 {
			cookie = out.Cookies()[0]
		}
		return raw
	}
	var login struct{ CSRFToken string }
	if e := json.Unmarshal(call("POST", "/api/v1/auth/login", M{"email": email, "password": pass}, false, "", 200), &login); e != nil {
		t.Fatal(e)
	}
	csrf = login.CSRFToken
	netBefore := call("GET", "/api/v1/network", nil, true, "", 200)
	const api = "/api/v1/proxy-nodes"
	call("GET", api, nil, false, "", 401)
	call("POST", api, M{}, false, "", 401)
	lib := clashEdit{Library: clashSettings{
		Templates: []clashTemplate{{ID: "t", Kind: "templates", Name: "例", Header: "mode: rule\n"}},
		Policies:  []clashPolicy{{ID: "all", Kind: "policies", Name: "全部转发", Type: "select", All: true}},
		Subscriptions: []clashSubscription{
			{ID: "legacy", Kind: "subscriptions", Name: "旧范围", Nodes: []string{forwards[0].ID}, Template: "t", Fallback: "all"},
			{ID: "default", Kind: "subscriptions", Name: "全部转发", Template: "t", Fallback: "all"},
		},
	}}
	call("PUT", "/api/v1/clash", lib, true, "", 200)
	lib.Revision++
	type links struct{ Path, V2raynPath, AccelerationDomain string }
	link := func(id string) links {
		t.Helper()
		var l links
		decode(call("GET", "/api/v1/clash/links/"+id, nil, true, "", 200), &l)
		return l
	}
	file := func(l links) ([]byte, []byte) {
		t.Helper()
		return call("GET", l.Path, nil, false, "", 200), call("GET", l.V2raynPath, nil, false, "", 200)
	}
	prior := map[string]links{"legacy": link("legacy"), "default": link("default")}
	prev := map[string][][]byte{}
	for id, l := range prior {
		y, v := file(l)
		prev[id] = [][]byte{y, v}
	}
	pub, _, _ := ed25519.GenerateKey(nil)
	ss := profile{Name: "日本", Host: "direct.example", Port: 7443, Protocol: "Shadowsocks", Method: "aes-256-gcm", Password: "standalone-fixture-password"}
	vl := profile{Name: "独立 Vless", Host: "standalone.example", Port: 5443, Protocol: "Vless", UUID: "aa000000-0000-4000-8000-000000000000", SNI: "front.example", ShortID: "aa", PublicKey: base64.RawURLEncoding.EncodeToString(pub)}
	read := func(raw []byte) []directNode {
		t.Helper()
		if bytes.Contains(raw, []byte(ss.Password)) || bytes.Contains(raw, []byte(vl.UUID)) {
			t.Fatal("node list revealed a credential")
		}
		var view struct {
			Nodes     []directNode
			GridOrder []string
		}
		decode(raw, &view)
		return view.Nodes
	}
	first := read(call("POST", api, ss, true, "", 200))[0]
	second := read(call("POST", api, vl, true, "", 200))[1]
	if first.ID == second.ID || first.ID == forwards[0].ID || first.Revision != 1 || first.Exit != "" {
		t.Fatal("standalone identity overlaps a forwarding or landing")
	}
	call("PUT", api+"/"+first.ID, ss, true, "", 428)
	call("PUT", api+"/"+first.ID, ss, true, `"0"`, 412)
	if !bytes.Equal(netBefore, call("GET", "/api/v1/network", nil, true, "", 200)) {
		t.Fatal("standalone CRUD changed network topology/revision")
	}
	call("GET", "/api/v1/backup", nil, true, "", 409)
	verify(t, s, "", func(x tx) {
		if x.scan("select 1 from direct_nodes where instr(payload,?)>0 or instr(payload,?)>0", []any{[]byte(ss.Password), []byte(vl.UUID)}, new(int)) {
			t.Fatal("credentials stored in plaintext")
		}
	})
	legacyOK := func() {
		t.Helper()
		for id, l := range prior {
			if got := link(id); got != l {
				t.Fatal("original link changed")
			}
			y, v := file(l)
			if !bytes.Equal(y, prev[id][0]) || !bytes.Equal(v, prev[id][1]) {
				t.Fatal("node creation changed the old subscription or broadened all-forward membership")
			}
		}
	}
	legacyOK()
	lib.Library.Policies = append(lib.Library.Policies, clashPolicy{ID: "choice", Kind: "policies", Name: "专用组选", Type: "select", Members: []string{"node:" + second.ID}})
	lib.Library.Rules = []clashRule{
		{ID: "direct", Kind: "rules", Enabled: true, Match: "DOMAIN", Value: "node.example", Target: "node:" + first.ID},
		{ID: "forward", Kind: "rules", Enabled: true, Match: "DOMAIN", Value: "forward.example", Target: "node:" + forwards[0].ID},
		{ID: "via-policy", Kind: "rules", Enabled: true, Match: "DOMAIN", Value: "policy.example", Target: "choice"},
	}
	lib.Library.Subscriptions = append(lib.Library.Subscriptions,
		clashSubscription{ID: "rules-only", Kind: "subscriptions", Name: "直接目标", Template: "t", Rules: []string{"direct", "forward"}, Fallback: "DIRECT"},
		clashSubscription{ID: "policy-member", Kind: "subscriptions", Name: "独立节点组", Template: "t", Rules: []string{"via-policy"}, Fallback: "all"},
		clashSubscription{ID: "final-node", Kind: "subscriptions", Name: "节点兜底", Template: "t", Fallback: "node:" + second.ID})
	call("PUT", "/api/v1/clash", lib, true, "", 200)
	lib.Revision++
	readYAML := func(raw []byte) generatedClash {
		t.Helper()
		var cfg generatedClash
		if e := yaml.Unmarshal(raw, &cfg); e != nil {
			t.Fatal("invalid YAML", e)
		}
		return cfg
	}
	rulesOnly := link("rules-only")
	raw, v := file(rulesOnly)
	cfg := readYAML(raw)
	if len(cfg.Proxies) != 2 || len(cfg.Groups) != 0 || cfg.Rules[0] != "DOMAIN,node.example,日本 (2)" ||
		cfg.Rules[1] != "DOMAIN,forward.example,日本" || cfg.Proxies[0]["server"] != "direct.example" || cfg.Proxies[0]["port"] != 7443 ||
		cfg.Proxies[1]["server"] != "public.example" || cfg.Proxies[1]["port"] != 4430 {
		t.Fatal("rules must include their exact proxies with deterministic names and selected public endpoints")
	}
	flat, e := base64.StdEncoding.DecodeString(string(v))
	if e != nil || !strings.Contains(string(flat), "@direct.example:7443") || !strings.Contains(string(flat), "@public.example:4430") ||
		strings.Contains(string(flat), "extra.example") || strings.Contains(string(flat), "standalone.example") || strings.Count(string(flat), "\n") != 1 {
		t.Fatal("v2rayN scope must contain only the two directly referenced destinations")
	}
	y, v := file(link("policy-member"))
	cfg = readYAML(y)
	if len(cfg.Groups) != 2 || len(cfg.Proxies) != 3 || len(cfg.Groups[0]["proxies"].([]any)) != 2 || len(cfg.Groups[1]["proxies"].([]any)) != 1 {
		t.Fatal("all forwards includes a standalone the user selected through a separate group")
	}
	flat, e = base64.StdEncoding.DecodeString(string(v))
	if e != nil || !strings.Contains(string(flat), "@standalone.example:5443") {
		t.Fatal("v2rayN omitted a policy-selected Vless node")
	}
	y, _ = file(link("final-node"))
	cfg = readYAML(y)
	if len(cfg.Proxies) != 1 || cfg.Rules[0] != "MATCH,独立 Vless" {
		t.Fatal("node fallback did not resolve")
	}
	legacyOK()
	// Editing with a blank secret retains it, and an existing URL sees the intended endpoint change.
	ss2 := ss
	ss2.Password, ss2.Host = "", "new-direct.example"
	read(call("PUT", api+"/"+first.ID, ss2, true, `"1"`, 200))
	y, _ = file(rulesOnly)
	if !bytes.Contains(y, []byte("new-direct.example")) || !bytes.Contains(y, []byte(ss.Password)) || link("rules-only") != rulesOnly {
		t.Fatal("existing subscription did not refresh the edited node with retained credentials")
	}
	call("DELETE", api+"/"+first.ID, nil, true, `"2"`, 409)
	call("DELETE", api+"/"+second.ID, nil, true, `"1"`, 409)
	oldTarget := lib.Library.Rules[0].Target
	lib.Library.Rules[0].Target = "node:missing"
	call("PUT", "/api/v1/clash", lib, true, "", 422)
	lib.Library.Rules[0].Target = oldTarget
	lib.Library.Subscriptions[0].Rules = []string{"direct"}
	call("PUT", "/api/v1/clash", lib, true, "", 422)
	lib.Library.Subscriptions[0].Rules = nil
	lib.Library.Rules[0].Target = "DIRECT"
	call("PUT", "/api/v1/clash", lib, true, "", 200)
	call("DELETE", api+"/"+first.ID, nil, true, `"2"`, 200)
	legacyOK()
	// Disabled forwarding targets refuse instead of falling through to a different outlet.
	verify(t, s, "", func(x tx) { x.exec("update rules set enabled=0 where id='F'") })
	y, _ = file(rulesOnly)
	cfg = readYAML(y)
	if len(cfg.Proxies) != 0 || cfg.Rules[1] != "DOMAIN,forward.example,REJECT" {
		t.Fatal("missing direct target was not rejected")
	}
}

func TestDirectNodeMigrationFromV8(t *testing.T) {
	s := database(t)
	key := s.signingKey
	var file string
	if e := s.DB.QueryRow("select file from pragma_database_list where name='main'").Scan(&file); e != nil {
		t.Fatal(e)
	}
	var before []byte
	var nonce, token string
	verify(t, s, "", func(x tx) {
		c := clashSettings{Templates: []clashTemplate{{ID: "t", Kind: "templates", Name: "旧模板", Header: "# beta.16\nmode: rule\n"}},
			Subscriptions: []clashSubscription{{ID: "s", Kind: "subscriptions", Name: "旧链接", Template: "t", Fallback: "REJECT"}}}
		x.saveClash(encode(clashEdit{Library: c}))
		x.scan("select payload from clash_config", nil, &before)
		x.scan("select nonce,token_hash from clash_links where subscription_id='s'", nil, &nonce, &token)
		x.exec("alter table clash_config drop column acceleration_domain")
		x.exec("alter table lines drop column grid_position; alter table exits drop column grid_position; alter table rules drop column grid_position; alter table agents drop column udp_capable; alter table rules drop column udp; drop table direct_nodes; pragma user_version=8")
	})
	if e := s.DB.Close(); e != nil {
		t.Fatal(e)
	}
	r, e := Open(file)
	if e != nil {
		t.Fatal(e)
	}
	defer r.DB.Close()
	if e = r.SetSigningKey(key.Public().(ed25519.PublicKey), key); e != nil {
		t.Fatal(e)
	}
	verify(t, r, "", func(x tx) {
		var v int
		var after []byte
		var a, b string
		x.scan("pragma user_version", nil, &v)
		x.scan("select payload from clash_config", nil, &after)
		x.scan("select nonce,token_hash from clash_links where subscription_id='s'", nil, &a, &b)
		if v != migrations.Version || !bytes.Equal(before, after) || nonce != a || token != b || len(x.directNodes()) != 0 || x.clashState().Library.Subscriptions[0].ID != "s" {
			t.Fatal("migration changed old subscription state or credential")
		}
	})
}
