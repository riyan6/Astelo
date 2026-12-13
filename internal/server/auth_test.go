package server

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuth(t *testing.T) {
	s := database(t)
	s.Origin = "https://panel.example"
	if err := s.Admin("test@example.org", "private-test-password", false); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	var cookie *http.Cookie
	call := func(method, path, origin, csrf, auth, body string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		r.Header.Set("Authorization", auth)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w
	}
	raw := `{"email":"test@example.org","password":"private-test-password"}`
	call("POST", "/api/v1/auth/login", "https://wrong.example", "", "", raw, 403)
	w := call("POST", "/api/v1/auth/login", s.Origin, "", "", raw, 200)
	cookie = w.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("cookie")
	}
	var user M
	decode(w.Body.Bytes(), &user)
	csrf := user["csrfToken"].(string)
	call("POST", "/api/v1/lines", s.Origin, "wrong", "", "{}", 403)
	call("POST", "/api/v1/lines", "https://wrong.example", csrf, "", "{}", 403)
	call("GET", "/agent/v1/targets", "", "", "", "", 401)
	call("POST", "/api/v1/auth/logout", s.Origin, csrf, "", "{}", 204)
	call("GET", "/api/v1/network", "", "", "", "", 401)
	cookie = nil
	verify(t, s, "", func(x tx) {
		for _, id := range []string{"a", "b"} {
			x.addLine(Line{Asset: Asset{ID: id, Name: id, Host: id + ".example", Region: "日本"}})
		}
	})
	a, e := s.Binding("issue", "a")
	if e != nil {
		t.Fatal(e)
	}
	b, e := s.Binding("issue", "b")
	if e != nil {
		t.Fatal(e)
	}
	auth := "Bearer " + a["token"].(string)
	call("GET", "/api/v1/network", "", "", auth, "", 401)
	call("POST", "/agent/v1/sync", "", "", auth, string(encode(M{"seq": 1, "bindingId": b["bindingId"], "runtime": "unknown"})), 422)
	if _, e = s.Binding("revoke", "a"); e != nil {
		t.Fatal(e)
	}
	call("GET", "/agent/v1/targets", "", "", auth, "", 401)
}
