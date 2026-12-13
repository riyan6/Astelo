package server

import (
	"astral/internal/protocol"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func releaseFixture(t *testing.T) {
	tag, sha, agent := protocol.BuildVersion, protocol.InstallerSHA256, protocol.AgentUpgradeSHA256
	t.Cleanup(func() { protocol.BuildVersion, protocol.InstallerSHA256, protocol.AgentUpgradeSHA256 = tag, sha, agent })
	protocol.BuildVersion = "v0.1.0-beta.6"
	protocol.InstallerSHA256 = strings.Repeat("a", 64)
	protocol.AgentUpgradeSHA256 = strings.Repeat("b", 64)
}

func installationCode(t *testing.T, command string) string {
	t.Helper()
	m := regexp.MustCompile(`'([A-Za-z0-9_-]{43})'`).FindStringSubmatch(command)
	if len(m) != 2 || !strings.Contains(command, "sha256sum -c - &&") || !strings.Contains(command, protocol.InstallerSHA256) {
		t.Fatal("missing ticket or installer verification")
	}
	return m[1]
}

func TestEnrollment(t *testing.T) {
	releaseFixture(t)
	s := database(t)
	if err := s.Admin("admin@example.org", "local-only-pass", false); err != nil {
		t.Fatal(err)
	}
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "lines", []byte(`{"id":"L","name":"test'; untrusted","region":"日本","type":"VLESS","host":"vps.example","entryHost":"external.example","entryPort":35896,"listenPort":18986}`))
		x.mutate("POST", "lines", []byte(`{"id":"M","name":"direct","region":"日本","type":"VLESS","host":"other.example"}`))
	})
	h := s.Handler()
	var cookie *http.Cookie
	call := func(path, body, csrf, auth, match, origin string, expected int) M {
		t.Helper()
		r := httptest.NewRequest("POST", path, bytes.NewBufferString(body))
		for k, v := range map[string]string{"Content-Type": "application/json", "Origin": origin, "If-Match": match, "X-CSRF-Token": csrf, "Authorization": auth} {
			r.Header.Set(k, v)
		}
		if cookie != nil && strings.HasPrefix(path, "/api/") {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != expected || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s got HTTP %d want %d", path, w.Code, expected)
		}
		if path == "/api/v1/auth/login" {
			cookie = w.Result().Cookies()[0]
		}
		var result M
		decode(w.Body.Bytes(), &result)
		return result
	}
	path := "/api/v1/lines/L/enrollment"
	match := `"2"`
	call(path, "{}", "", "", match, s.Origin, 401)
	login := call("/api/v1/auth/login", `{"email":"admin@example.org","password":"local-only-pass"}`, "", "", "", s.Origin, 200)
	csrf := login["csrfToken"].(string)
	call(path, "{}", csrf, "", match, "https://other.example", 403)
	call(path, "{}", "bad", "", match, s.Origin, 403)
	call(path, "{}", csrf, "", "", s.Origin, 428)
	call(path, "{}", csrf, "", `"1"`, s.Origin, 412)
	call(path, `{"listenPort":35896}`, csrf, "", match, s.Origin, 422)
	issue := func() string {
		m := call(path, "{}", csrf, "", match, s.Origin, 200)
		cmd := m["command"].(string)
		if strings.Contains(cmd, "untrusted") || strings.Contains(cmd, "external.example") || int64(m["expiresAt"].(float64))-now() > 600000 {
			t.Fatal("unsafe command")
		}
		return installationCode(t, cmd)
	}
	call(path, `{"action":"uninstall"}`, csrf, "", match, s.Origin, 409)
	old := issue()
	code := issue()
	const exchange = "/agent/v1/enroll"
	call(exchange, "{}", "", "Bearer "+old, "", "", 401)
	plan := call(exchange+"/plan", "{}", "", "Bearer "+code, "", "", 200)
	if fmt.Sprint(plan["ports"]) != "[18986]" || fmt.Sprint(plan["denyHosts"]) != "[external.example other.example panel.example vps.example]" || plan["token"] != nil {
		t.Fatal("wrong plan")
	}
	call(exchange, `{"lineId":"M"}`, "", "Bearer "+code, "", "", 400)
	data := call(exchange, "{}", "", "Bearer "+code, "", "", 200)
	if data["lineUid"] != plan["lineUid"] || data["publicKey"] != plan["publicKey"] || data["serverUrl"] != s.Origin || data["token"] == code {
		t.Fatal("unscoped or reused credential")
	}
	call(exchange, "{}", "", "Bearer "+code, "", "", 401)
	call(exchange+"/plan", "{}", "", "Bearer "+code, "", "", 401)
	call(path, "{}", csrf, "", match, s.Origin, 409)
	call(path, `{"action":"rebind"}`, csrf, "", match, s.Origin, 422)
	call(path, `{"action":"uninstall","listenPort":22}`, csrf, "", match, s.Origin, 422)
	call(path, `{"action":"authorize-local","host":"vps.example","port":18443}`, csrf, "", match, s.Origin, 422)
	call(path, `{"action":"authorize-local","host":"vps.example';echo BAD","port":18443}`, csrf, "", match, s.Origin, 422)
	call(path, `{"action":"redeploy","host":"vps.example","port":18443}`, csrf, "", match, s.Origin, 422)
	fingerprint := protocol.Hash([]byte(fmt.Sprintln(data["lineUid"]) + fmt.Sprintln(data["bindingId"])))
	for _, action := range []string{"redeploy", "uninstall", "redeploy"} {
		body := fmt.Sprintf(`{"action":"%s"}`, action)
		result := call(path, body, csrf, "", match, s.Origin, 200)
		cmd := result["command"].(string)
		if len(result) != 1 || !strings.Contains(cmd, protocol.AgentUpgradeSHA256) || !strings.Contains(cmd, "/upgrade-agent.sh") || !strings.HasSuffix(cmd, `sha256sum -c - && bash "$tmp" `+action+" "+fingerprint+")") {
			t.Fatal("invalid maintenance command")
		}
		for _, private := range []string{code, data["token"].(string), data["bindingId"].(string), data["lineUid"].(string), "untrusted"} {
			if strings.Contains(cmd, private) {
				t.Fatal("unexpected identity or input in command")
			}
		}
	}
	verify(t, s, "", func(x tx) {
		var n int
		x.scan("select count(*) from idempotency", nil, &n)
		if n != 0 || x.scan("select 1 from audit where instr(detail,?) or instr(detail,?)", []any{code, data["token"]}, new(int)) {
			t.Fatal("credential persisted in cache or logs")
		}
		if !x.network()["lineStates"].([]M)[0]["agentBound"].(bool) {
			t.Fatal("binding missing from UI")
		}
	})
	if _, err := s.Binding("revoke", "L"); err != nil {
		t.Fatal(err)
	}
	call(path, "{}", csrf, "", match, s.Origin, 409)
}

func TestEnrollmentScope(t *testing.T) {
	releaseFixture(t)
	s := database(t)
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "lines", []byte(`{"id":"L","host":"vps.example","region":"日本","type":"VLESS","name":"direct"}`))
	})
	issue := func(body, want string) string {
		var code string
		verify(t, s, want, func(x tx) {
			out := x.enrollment("L", fmt.Sprintf("\"%d\"", x.revision()), []byte(body))
			code = installationCode(t, out["command"].(string))
		})
		return "Bearer " + code
	}
	issue("{}", "VALIDATION_FAILED")
	issue(`{"listenPort":70000}`, "VALIDATION_FAILED")
	s.Origin = "https://host.example/'cmd'"
	issue(`{"listenPort":12345}`, "INSTALLER_UNAVAILABLE")
	s.Origin = "https://panel.example"
	auth := issue(`{"listenPort":12345}`, "")
	verify(t, s, "", func(x tx) {
		if !slices.Equal(x.redeem(auth, []byte("{}"), false).(enrollmentPlan).Ports, []int{12345}) {
			t.Fatal("manual port ignored")
		}
		x.exec("update enrollments set expires_at=?", now()-1)
	})
	verify(t, s, "INVALID_ENROLLMENT", func(x tx) { x.redeem(auth, []byte("{}"), true) })
	auth = issue(`{"listenPort":12345}`, "")
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "exits", []byte(`{"id":"X","host":"landing.example","region":"日本","protocol":"TCP","ipType":"VLESS","name":"exit","compatGroup":"g","port":443}`))
	})
	verify(t, s, "STALE_ENROLLMENT", func(x tx) { x.redeem(auth, []byte("{}"), true) })
	verify(t, s, "", func(x tx) {
		for i, p := range []int{30111, 14532} {
			x.mutate("POST", "rules", encode(M{"id": fmt.Sprint("R", i), "lineId": "L", "port": p, "exitId": "X", "compatGroup": "g", "enabled": true}))
		}
	})
	auth = issue("{}", "")
	verify(t, s, "", func(x tx) {
		if !slices.Equal(x.redeem(auth, []byte("{}"), false).(enrollmentPlan).Ports, []int{14532, 30111}) {
			t.Fatal("ports broadened")
		}
	})
	if _, err := s.Binding("issue", "L"); err != nil {
		t.Fatal(err)
	}
	verify(t, s, "INVALID_ENROLLMENT", func(x tx) { x.redeem(auth, []byte("{}"), true) })
}

func TestLocalMaintenanceCommand(t *testing.T) {
	releaseFixture(t)
	s := database(t)
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "lines", []byte(`{"id":"L","host":"entry.example","type":"VLESS","region":"日本","name":"line"}`))
		x.mutate("POST", "exits", []byte(`{"id":"X","host":"entry.example","ipType":"VLESS","protocol":"TCP","port":18443,"compatGroup":"jp","region":"日本","name":"service"}`))
	})
	verify(t, s, "LISTENER_CONFLICT", func(x tx) {
		x.enrollment("L", fmt.Sprintf(`"%d"`, x.revision()), []byte(`{"listenPort":18443}`))
	})
	binding, err := s.Binding("issue", "L")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		host string
		port int
		want string
	}{
		{"entry.example", 18443, ""}, {"entry.example", 18444, "VALIDATION_FAILED"}, {"entry.example", 22, "VALIDATION_FAILED"}, {"external.example", 18443, "VALIDATION_FAILED"},
	} {
		verify(t, s, c.want, func(x tx) {
			m := x.enrollment("L", fmt.Sprintf(`"%d"`, x.revision()), encode(M{"action": "authorize-local", "host": c.host, "port": c.port}))
			cmd := m["command"].(string)
			fp := protocol.Hash([]byte(fmt.Sprintln(binding["lineUid"]) + fmt.Sprintln(binding["bindingId"])))
			if len(m) != 1 || !strings.HasSuffix(cmd, `bash "$tmp" authorize-local `+fp+" 'entry.example' 18443)") || strings.Contains(cmd, binding["token"].(string)) {
				t.Fatal("wrong local service scope")
			}
		})
	}
}
