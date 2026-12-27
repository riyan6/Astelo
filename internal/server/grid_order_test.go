package server

import (
	"astral/migrations"
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func gridFixture(t *testing.T) *Server {
	t.Helper()
	s := database(t)
	s.Measure = false
	if err := s.Admin("grid@example.test", "grid-fixture-password", false); err != nil {
		t.Fatal(err)
	}
	verify(t, s, "", func(x tx) {
		var profiles []string
		for i, n := range []int{3, 1, 2} {
			line, exit := fmt.Sprint("L", n), fmt.Sprint("E", n)
			x.mutate("POST", "lines", encode(M{"id": line, "name": fmt.Sprint("入口", n), "region": "日本", "host": fmt.Sprintf("entry%d.example", n)}))
			x.mutate("POST", "exits", encode(M{"id": exit, "name": fmt.Sprint("落地", n), "region": "日本", "host": fmt.Sprintf("exit%d.example", n), "port": 443, "protocol": "TCP"}))
			p := x.mutate("POST", "profiles", encode(profile{Exit: exit, Host: fmt.Sprintf("exit%d.example", n), Port: 8443, Protocol: "Shadowsocks", Method: "aes-256-gcm", Password: "fixture"}))
			profiles = append(profiles, p["ids"].([]string)[0])
			x.changeDirectNode("POST", "", "", encode(profile{Name: fmt.Sprint("节点", n), Host: fmt.Sprintf("node%d.example", n), Port: 443 + i, Protocol: "Shadowsocks", Method: "aes-256-gcm", Password: "fixture"}))
		}
		// 规则顺序与线路分组不同，避免依赖线路分组偶然通过。
		for _, n := range []int{1, 2, 3} {
			remark := ""
			if n != 2 {
				remark = "subset"
			}
			x.mutate("POST", "rules", encode(M{"id": fmt.Sprint("R", n), "name": fmt.Sprint("转发", n), "lineId": fmt.Sprint("L", n), "exitId": "E3", "port": 10443, "enabled": true, "profileId": profiles[0], "profileIds": profiles, "remark": remark}))
		}
		var members []string
		for _, node := range x.subscriptionChoices() {
			members = append(members, "node:"+node.ID)
		}
		c := clashSettings{
			Templates: []clashTemplate{{ID: "t", Kind: "templates", Name: "模板", Header: "mode: rule\n"}},
			Policies: []clashPolicy{
				{ID: "all", Kind: "policies", Name: "全部转发", Type: "select", All: true},
				{ID: "mixed", Kind: "policies", Name: "自选", Type: "select", Members: members},
			},
			Subscriptions: []clashSubscription{
				{ID: "all-sub", Kind: "subscriptions", Name: "全部转发", Template: "t", Fallback: "all"},
				{ID: "mixed-sub", Kind: "subscriptions", Name: "自选", Template: "t", Fallback: "mixed"},
			},
		}
		x.saveClash(encode(clashEdit{Library: c}))
	})
	return s
}

func TestGridOrderHTTPPersistenceAndIsolation(t *testing.T) {
	for _, version := range []int{9, 10} {
		t.Run(fmt.Sprintf("schema-%d", version), func(t *testing.T) { testGridOrder(t, version) })
	}
}

func testGridOrder(t *testing.T, priorVersion int) {
	s := gridFixture(t)
	key := s.signingKey
	var file string
	if e := s.DB.QueryRow("select file from pragma_database_list where name='main'").Scan(&file); e != nil {
		t.Fatal(e)
	}
	kinds := []string{"lines", "exits", "rules", "proxy-nodes"}
	initial, wanted := map[string][]string{}, map[string][]string{}
	var originalBackup, originalSnapshots, originalClash, originalNodes, originalCatalog []byte
	capture := func(x tx) (backup, snapshots, clash, nodes, catalog []byte) {
		backup = encode(x.backup())
		var payloads []string
		for _, line := range x.backup().Lines {
			var uid string
			var rev int64
			x.scan("select uid,desired_rev from lines where id=?", []any{line.ID}, &uid, &rev)
			raw, hash := x.snapshot(uid, rev)
			payloads = append(payloads, string(raw), hash)
		}
		snapshots = encode(payloads)
		lib := x.clashState().Library
		for _, sub := range lib.Subscriptions {
			clash = append(clash, x.clashRender(lib, sub)...)
			clash = append(clash, x.v2rayNRender(lib, sub)...)
		}
		nodes = encode(x.directNodes())
		catalog = encode(x.targets())
		return
	}
	verify(t, s, "", func(x tx) {
		for _, k := range kinds {
			initial[k] = x.gridOrder(k, true)
			o := initial[k]
			if len(o) != 3 {
				t.Fatal("fixture order")
			}
			wanted[k] = []string{o[2], o[0], o[1]}
		}
		originalBackup, originalSnapshots, originalClash, originalNodes, originalCatalog = capture(x)
		// Simulate an occupied beta.18 (v9) or the pre-sort UDP schema (v10), then run Open migration.
		x.exec("alter table clash_config drop column acceleration_domain")
		x.exec("alter table lines drop column grid_position; alter table exits drop column grid_position; alter table rules drop column grid_position; alter table direct_nodes drop column grid_position")
		if priorVersion == 9 {
			x.exec("alter table rules drop column udp; alter table agents drop column udp_capable")
		}
		x.exec(fmt.Sprintf("pragma user_version=%d", priorVersion))
	})
	reopen := func() *Server {
		if err := s.DB.Close(); err != nil {
			t.Fatal(err)
		}
		r, err := Open(file)
		if err != nil {
			t.Fatal(err)
		}
		r.Origin = "https://panel.example"
		if err = r.SetSigningKey(key.Public().(ed25519.PublicKey), key); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { r.DB.Close() })
		return r
	}
	s = reopen()
	verify(t, s, "", func(x tx) {
		var version int
		x.scan("pragma user_version", nil, &version)
		if version != migrations.Version {
			t.Fatal(version)
		}
		for _, k := range kinds {
			if !slices.Equal(initial[k], x.gridOrder(k, true)) || len(x.gridOrder(k, false)) != 0 {
				t.Fatal("migration changed order", k)
			}
		}
	})
	web := httptest.NewTLSServer(s.Handler())
	var cookie *http.Cookie
	var csrf string
	call := func(method, path string, data any, auth bool, token string, want int) []byte {
		t.Helper()
		var body []byte
		if data != nil {
			body = encode(data)
		}
		req, err := http.NewRequest(method, web.URL+"/api/v1/"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", s.Origin)
		if auth {
			req.AddCookie(cookie)
			req.Header.Set("X-CSRF-Token", token)
		}
		res, err := web.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != want {
			t.Fatalf("%s %s: %d want %d (%v)", method, path, res.StatusCode, want, e)
		}
		if len(res.Cookies()) > 0 {
			cookie = res.Cookies()[0]
		}
		return raw
	}
	login := func() {
		var v struct{ CSRFToken string }
		if err := json.Unmarshal(call("POST", "auth/login", M{"email": "grid@example.test", "password": "grid-fixture-password"}, false, "", 200), &v); err != nil {
			t.Fatal(err)
		}
		csrf = v.CSRFToken
	}
	login()
	payload := func(kind string) M { return M{"previous": initial[kind], "ids": wanted[kind]} }
	call("PUT", "resource-order/lines", payload("lines"), false, "", 401)
	call("PUT", "resource-order/lines", payload("lines"), true, "", 403)
	call("PUT", "resource-order/unknown", payload("lines"), true, csrf, 404)
	for _, kind := range kinds {
		path := "resource-order/" + kind
		dupe := []string{initial[kind][0], initial[kind][0], initial[kind][1]}
		call("PUT", path, M{"previous": initial[kind], "ids": dupe}, true, csrf, 422)
		call("PUT", path, payload(kind), true, csrf, 200)
		// Retrying the exact same drag is harmless. A different write using stale order is rejected.
		call("PUT", path, payload(kind), true, csrf, 200)
		call("PUT", path, M{"previous": initial[kind], "ids": initial[kind]}, true, csrf, 409)
	}
	viewCheck := func() {
		t.Helper()
		var network struct{ GridOrder map[string][]string }
		if err := json.Unmarshal(call("GET", "network", nil, true, csrf, 200), &network); err != nil {
			t.Fatal(err)
		}
		for _, k := range kinds[:3] {
			if !slices.Equal(network.GridOrder[k], wanted[k]) {
				t.Fatal("wrong grid", k)
			}
		}
		var nodeView struct{ GridOrder []string }
		if err := json.Unmarshal(call("GET", "proxy-nodes", nil, true, csrf, 200), &nodeView); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(nodeView.GridOrder, wanted["proxy-nodes"]) {
			t.Fatal("wrong node grid")
		}
	}
	viewCheck()
	call("POST", "auth/logout", M{}, true, csrf, 204)
	login()
	viewCheck()
	web.Close()
	s = reopen()
	verify(t, s, "", func(x tx) {
		for _, k := range kinds {
			if !slices.Equal(x.gridOrder(k, true), wanted[k]) {
				t.Fatal("order lost after restart", k)
			}
		}
		b, sn, c, n, cat := capture(x)
		if !bytes.Equal(b, originalBackup) || !bytes.Equal(sn, originalSnapshots) || !bytes.Equal(c, originalClash) || !bytes.Equal(n, originalNodes) || !bytes.Equal(cat, originalCatalog) {
			t.Fatal("sorting mutated forwarding, candidate order, catalog, node credentials or subscription output")
		}
		// Normal resources added or edited afterwards retain and extend UI order.
		x.mutate("POST", "lines", encode(M{"id": "L4", "name": "新入口", "region": "日本", "host": "entry4.example"}))
		if !slices.Equal(x.gridOrder("lines", true), append(wanted["lines"], "L4")) {
			t.Fatal("new line isn't appended")
		}
	})
}
