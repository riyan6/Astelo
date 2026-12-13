package server

import (
	"astral/internal/approval"
	"astral/internal/protocol"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPanelApproval(t *testing.T) {
	s := database(t)
	s.Origin = "https://panel.example"
	if err := s.Admin("test@example.org", "temporary-test-password", false); err != nil {
		t.Fatal(err)
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	if err = os.WriteFile(filepath.Join(dir, "approval.key"), key, 0600); err != nil {
		t.Fatal(err)
	}
	s.Approver = &approval.Client{Path: filepath.Join(dir, "approve.sock"), PublicKey: pub}
	// 增加一个已按旧流程批准的目标，再添加两个待审目标，入口不绑定 Agent。
	verify(t, s, "", func(x tx) {
		x.addLine(Line{Asset: Asset{ID: "L", Name: "line", Host: "entry.example", Region: "日本"}})
		x.addExit(Exit{Asset: Asset{ID: "OLD", Name: "old", Host: "old.example", Region: "日本"}, Port: 443, Protocol: "TCP", Group: "jp"})
	})
	_, digest, err := s.Review(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Review(key, digest); err != nil {
		t.Fatal(err)
	}
	var old protocol.Target
	verify(t, s, "", func(x tx) {
		old = x.approvalTarget("OLD")
		for _, id := range []string{"A", "B"} {
			x.addExit(Exit{Asset: Asset{ID: id, Name: id, Host: id + ".example", Region: "日本"}, Port: 443, Protocol: "TCP", Group: "jp"})
		}
	})
	h := s.Handler()
	var cookie *http.Cookie
	var csrf string
	request := func(method, path, match, id string, body []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, bytes.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", s.Origin)
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("If-Match", match)
		r.Header.Set("Idempotency-Key", id)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	const path = "exits/A/approve"
	const rev = `"1"`
	request("POST", path, rev, "test", nil, 401)
	w := request("POST", "auth/login", "", "", encode(M{"email": "test@example.org", "password": "temporary-test-password"}), 200)
	cookie = w.Result().Cookies()[0]
	var auth M
	decode(w.Body.Bytes(), &auth)
	request("POST", path, rev, "test", nil, 403)
	csrf = auth["csrfToken"].(string)
	request("POST", path, rev, "test", nil, 403)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- approval.Run(ctx, s.Approver.Path) }()
	defer func() {
		cancel()
		if e := <-done; e != nil {
			t.Error(e)
		}
	}()
	for deadline := time.Now().Add(2 * time.Second); !s.Approver.Enabled() && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	var n struct {
		Online bool `json:"panelApproval"`
		Exits  []struct {
			ID, ApprovalDigest string
			Approved           bool
		}
	}
	if err = json.Unmarshal(request("GET", "network", "", "", nil, 200).Body.Bytes(), &n); err != nil || !n.Online || len(n.Exits) != 3 || n.Exits[1].ID != "A" || n.Exits[1].Approved || n.Exits[1].ApprovalDigest == "" {
		t.Fatal("missing pending target", err, n)
	}
	body := M{"host": "a.example", "port": 443, "endpointRev": 1, "digest": n.Exits[1].ApprovalDigest}
	request("POST", path, `"0"`, "stale", encode(body), 412)
	request("POST", "exits/B/approve", rev, "wrong", encode(body), 409)
	body["port"] = 80
	request("POST", path, rev, "tamper", encode(body), 409)
	body["port"] = 443
	s.Approver.PublicKey = make(ed25519.PublicKey, 32)
	request("POST", path, rev, "mismatch", encode(body), 503)
	s.Approver.PublicKey = pub
	for range 2 {
		request("POST", path, rev, "approve", encode(body), 200)
	}
	verify(t, s, "", func(x tx) {
		if x.revision() != 2 || x.approvalTarget("OLD") != old || !old.Approved(pub) || !x.approvalTarget("A").Approved(pub) || x.approvalTarget("B").Signature != "" {
			t.Fatal("wrong target, signature or revision")
		}
		var n int
		x.scan("select count(*) from audit where actor='test@example.org' and action='面板批准落地'", nil, &n)
		if n != 1 {
			t.Fatal("expected a single audit entry")
		}
	})
	request("POST", "rules", `"2"`, "save", encode(M{"id": "R", "lineId": "L", "exitId": "A", "port": 10001, "enabled": true, "compatGroup": "jp"}), 202)
	request("PUT", "exits/A", `"3"`, "edit", encode(M{"id": "A", "host": "a.example", "region": "日本", "name": "A", "port": 8443, "protocol": "TCP", "compatGroup": "jp"}), 202)
	request("POST", path, `"4"`, "replay", encode(body), 409)
	verify(t, s, "", func(x tx) {
		if x.approvalTarget("A").Signature != "" {
			t.Fatal("endpoint edit kept signature")
		}
	})
}
