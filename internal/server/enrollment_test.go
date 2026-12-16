package server

import (
	"astral/internal/protocol"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func releaseFixture(t *testing.T) {
	tag, sha := protocol.BuildVersion, protocol.AgentSetupSHA256
	t.Cleanup(func() { protocol.BuildVersion, protocol.AgentSetupSHA256 = tag, sha })
	protocol.BuildVersion = "v0.1.0-beta.17"
	protocol.AgentSetupSHA256 = strings.Repeat("a", 64)
}

func installationCode(t *testing.T, command string) string {
	t.Helper()
	m := regexp.MustCompile(`'([A-Za-z0-9_-]{43})'`).FindStringSubmatch(command)
	if len(m) != 2 || !strings.Contains(command, "sha256sum -c -;") || !strings.Contains(command, protocol.AgentSetupSHA256) ||
		!strings.Contains(command, "/agent-setup.sh;") || len(command) > 500 || strings.Contains(command, "\n") {
		t.Fatal("missing ticket or installer verification")
	}
	return m[1]
}

func TestEnrollment(t *testing.T) {
	t.Run("single", func(t *testing.T) { testEnrollment(t, false) })
	t.Run("multiple", func(t *testing.T) { testEnrollment(t, true) })
}

func testEnrollment(t *testing.T, multi bool) {
	releaseFixture(t)
	s := database(t)
	if err := s.Admin("admin@example.org", "local-only-pass", false); err != nil {
		t.Fatal(err)
	}
	verify(t, s, "", func(x tx) {
		line := M{"id": "L", "name": "test'; untrusted", "region": "日本", "type": "VLESS", "host": "vps.example", "entryHost": "external.example", "entryPort": 35896, "listenPort": 18986}
		if multi {
			line["entryPort"], line["listenPort"] = 443, 443
			line["additionalMappings"] = []M{{"entryHost": "external.example", "entryPort": 18443, "listenPort": 8443, "type": "Shadowsocks"}}
		}
		x.mutate("POST", "lines", encode(line))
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
	want := "[18986]"
	if multi {
		want = "[443 8443]"
	}
	if fmt.Sprint(plan["ports"]) != want || fmt.Sprint(plan["denyHosts"]) != "[external.example other.example panel.example vps.example]" || plan["token"] != nil {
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
	call(path, `{"action":"authorize-local","host":"vps.example","port":18443}`, csrf, "", match, s.Origin, 400)
	call(path, `{"action":"authorize-local","host":"vps.example';echo BAD","port":18443}`, csrf, "", match, s.Origin, 400)
	call(path, `{"action":"redeploy","host":"vps.example","port":18443}`, csrf, "", match, s.Origin, 400)
	fingerprint := protocol.Hash([]byte(fmt.Sprintln(data["lineUid"]) + fmt.Sprintln(data["bindingId"])))
	for _, action := range []string{"redeploy", "uninstall", "redeploy"} {
		body := fmt.Sprintf(`{"action":"%s"}`, action)
		result := call(path, body, csrf, "", match, s.Origin, 200)
		cmd := result["command"].(string)
		if len(result) != 1 || !strings.Contains(cmd, protocol.AgentSetupSHA256) || !strings.Contains(cmd, "/agent-setup.sh") || len(cmd) > 500 ||
			!strings.HasSuffix(cmd, `sha256sum -c -; sh "$f" `+action+" "+fingerprint+")") {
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
		state := x.network()["lineStates"].([]M)[0]
		if !state["agentBound"].(bool) || !state["panelEnrolled"].(bool) {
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

func TestLocalPortNotAvailableForEnrollment(t *testing.T) {
	releaseFixture(t)
	s := database(t)
	verify(t, s, "", func(x tx) {
		x.mutate("POST", "lines", []byte(`{"id":"L","host":"entry.example","type":"VLESS","region":"日本","name":"line"}`))
		x.mutate("POST", "exits", []byte(`{"id":"X","host":"entry.example","ipType":"VLESS","protocol":"TCP","port":18443,"compatGroup":"jp","region":"日本","name":"service"}`))
	})
	verify(t, s, "LISTENER_CONFLICT", func(x tx) {
		x.enrollment("L", fmt.Sprintf(`"%d"`, x.revision()), []byte(`{"listenPort":18443}`))
	})
}

func TestAgentSetupDownloader(t *testing.T) {
	releaseFixture(t)
	const origin = "https://panel.example"
	const ticket = "0011223344556677889900112233445566778899001"
	const good = "#!/bin/sh\nIFS= read -r ticket\nprintf 'ENTRYPOINT:%s:%s:%s\\n' \"$1\" \"$2\" \"$ticket\"\n"
	protocol.AgentSetupSHA256 = protocol.Hash([]byte(good))
	for _, tc := range []struct {
		tool   string
		tamper bool
	}{{"curl", false}, {"wget", false}, {"curl", true}, {"wget", true}} {
		t.Run(fmt.Sprintf("%s/tampered=%t", tc.tool, tc.tamper), func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range []string{"mktemp", "rm", "sha256sum", "sh", "cp"} {
				path, err := exec.LookPath(name)
				if err != nil {
					t.Skipf("POSIX fixture requires %s", name)
				}
				if err := os.Symlink(path, filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			fake := `#!/bin/sh
set -eu
while [ "$#" -gt 0 ]; do
  case $1 in
    -o|-O) out=$2; shift ;;
    https://*) url=$1 ;;
  esac
  shift
done
printf '%s' "$url" > "$LOG"
cp "$PAYLOAD" "$out"
`
			if err := os.WriteFile(filepath.Join(dir, tc.tool), []byte(fake), 0700); err != nil {
				t.Fatal(err)
			}
			content := good
			if tc.tamper {
				content += "# modified\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "payload"), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/bin/sh", "-c", installCommand(origin, ticket))
			cmd.Env = append(os.Environ(), "PATH="+dir, "TMPDIR="+dir, "LOG="+filepath.Join(dir, "log"), "PAYLOAD="+filepath.Join(dir, "payload"))
			out, err := cmd.CombinedOutput()
			want := fmt.Sprintf("ENTRYPOINT:join:%s:%s", origin, ticket)
			if !tc.tamper && (err != nil || !strings.Contains(string(out), want)) ||
				tc.tamper && (err == nil || strings.Contains(string(out), "ENTRYPOINT:")) {
				t.Fatalf("unexpected verification/entrypoint result: %v %s", err, out)
			}
			request, err := os.ReadFile(filepath.Join(dir, "log"))
			if err != nil || string(request) != "https://github.com/riyan6/Astelo/releases/download/v0.1.0-beta.17/agent-setup.sh" {
				t.Fatalf("unexpected bootstrap download or leaked ticket: %v %q", err, request)
			}
		})
	}
}
