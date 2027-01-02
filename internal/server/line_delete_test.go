package server

import (
	"astral/internal/protocol"
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Exercise the same login, network view, versioned DELETE and Agent endpoints as the UI.
func TestDeleteRetiredLineHTTP(t *testing.T) {
	s := database(t)
	if err := s.Admin("retire@example.test", "local-fixture-password", false); err != nil {
		t.Fatal(err)
	}
	names := []string{"unbound", "offline", "retired", "active", "referenced", "fresh", "other"}
	verify(t, s, "", func(x tx) {
		for _, id := range names {
			x.mutate("POST", "lines", encode(M{"id": id, "name": id, "region": "日本", "type": "Vless", "host": id + ".example"}))
		}
		x.mutate("POST", "exits", encode(M{"id": "E", "name": "落地", "region": "日本", "host": "target.example", "port": 443, "protocol": "TCP", "ipType": "Vless", "compatGroup": "g"}))
		x.mutate("POST", "rules", encode(M{"id": "R", "lineId": "referenced", "exitId": "E", "port": 10443, "enabled": false, "compatGroup": "g"}))
	})
	bindings := map[string]M{}
	for _, id := range names[1:] {
		m, err := s.Binding("issue", id)
		if err != nil {
			t.Fatal(err)
		}
		bindings[id] = m
	}
	if _, err := s.Binding("revoke", "retired"); err != nil {
		t.Fatal(err)
	}
	var file string
	if err := s.DB.QueryRow("select file from pragma_database_list where name='main'").Scan(&file); err != nil {
		t.Fatal(err)
	}
	// beta.22 already used schema 12. Existing issued/revoked bindings must work after restart/upgrade.
	reopen := func() {
		key, origin := s.signingKey, s.Origin
		if err := s.DB.Close(); err != nil {
			t.Fatal(err)
		}
		r, err := Open(file)
		if err != nil {
			t.Fatal(err)
		}
		r.Origin = origin
		if err = r.SetSigningKey(key.Public().(ed25519.PublicKey), key); err != nil {
			t.Fatal(err)
		}
		s = r
		t.Cleanup(func() { r.DB.Close() })
	}
	reopen()
	var cookie *http.Cookie
	var csrf string
	count := 0
	call := func(method, path, token string, body any, want int) M {
		t.Helper()
		var raw []byte
		if body != nil {
			raw = encode(body)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", s.Origin)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			r.AddCookie(cookie)
			r.Header.Set("X-CSRF-Token", csrf)
		}
		var revision int64
		if err := s.DB.QueryRow("select revision from config_meta").Scan(&revision); err != nil {
			t.Fatal(err)
		}
		r.Header.Set("If-Match", fmt.Sprintf("\"%d\"", revision))
		count++
		r.Header.Set("Idempotency-Key", fmt.Sprintf("retire-%d", count))
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		var result M
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if w.Code != want {
			t.Fatalf("%s %s: status=%d want=%d code=%v message=%v", method, path, w.Code, want, result["code"], result["message"])
		}
		if c := w.Result().Cookies(); len(c) > 0 {
			cookie = c[0]
		}
		return result
	}
	csrf = call("POST", "/api/v1/auth/login", "", M{"email": "retire@example.test", "password": "local-fixture-password"}, 200)["csrfToken"].(string)
	seen := map[string]string{}
	for _, v := range call("GET", "/api/v1/network", "", nil, 200)["lineStates"].([]any) {
		row := v.(map[string]any)
		seen[row["lineId"].(string)] = row["retirementBindingId"].(string)
	}
	confirm := func(id string) M { return M{"retireBinding": seen[id]} }
	del := func(id string, b any, want int, code string) {
		t.Helper()
		m := call("DELETE", "/api/v1/lines/"+id, "", b, want)
		if code != "" && m["code"] != code {
			t.Errorf("%s: got code %v want %s", id, m["code"], code)
		}
	}
	sync := func(id string, seq int64) {
		t.Helper()
		b := bindings[id]
		call("POST", "/agent/v1/sync", b["token"].(string), protocol.Report{Binding: b["bindingId"].(string), Seq: seq, Runtime: "unknown"}, 200)
	}
	probe := func(id string, want int) {
		t.Helper()
		call("GET", "/agent/v1/targets", bindings[id]["token"].(string), nil, want)
	}
	sync("offline", 1)
	sync("active", 1)
	verify(t, s, "", func(x tx) {
		x.exec("update agents set last_seen=? where line_uid=?", now()-60000, bindings["offline"]["lineUid"])
	})
	del("unbound", nil, 200, "")
	del("offline", nil, 409, "AGENT_RETIREMENT_REQUIRED")
	probe("offline", 200)
	del("offline", confirm("other"), 409, "BINDING_CHANGED")
	probe("offline", 200)
	del("retired", nil, 409, "AGENT_RETIREMENT_REQUIRED")
	del("referenced", confirm("referenced"), 409, "LINE_IN_USE")
	probe("referenced", 200)
	del("active", confirm("active"), 409, "AGENT_ONLINE")
	probe("active", 200)
	del("offline", confirm("offline"), 200, "")
	probe("offline", 401)
	del("retired", confirm("retired"), 200, "")
	probe("retired", 401)
	del("fresh", nil, 409, "AGENT_RETIREMENT_REQUIRED")
	del("fresh", confirm("fresh"), 200, "")
	reopen()
	probe("offline", 401)
	probe("other", 200)
	verify(t, s, "", func(x tx) {
		for _, id := range []string{"offline", "retired", "fresh"} {
			uid := bindings[id]["lineUid"]
			if x.scan("select 1 from lines where uid=?", []any{uid}, new(int)) ||
				!x.scan("select 1 from retired_bindings where line_uid=? and confirmed_at is not null", []any{uid}, new(int)) {
				t.Fatalf("line/tombstone not persisted: %s", id)
			}
		}
		if !x.scan("select 1 from rules where id='R'", nil, new(int)) || !x.scan("select 1 from exits where id='E'", nil, new(int)) {
			t.Fatal("dependent resources lost")
		}
		x.mutate("POST", "lines", encode(M{"id": "offline", "name": "new", "region": "日本", "host": "new.example"}))
	})
	del("offline", confirm("offline"), 409, "BINDING_CHANGED")
	probe("offline", 401)
}
