package agent

import (
	"astral/internal/protocol"
	"astral/internal/server"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// 独立隔离库。主动调用同步循环以测量提交至 ACK 的处理开销，不含页面、轮询等待或公网 RTT。
func TestScale(t *testing.T) {
	if os.Getenv("ASTRAL_SCALE") != "1" {
		t.Skip("set ASTRAL_SCALE=1 for isolated seven-day dataset")
	}
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, e := server.Open(filepath.Join(dir, "scale.db"))
	must(e)
	defer s.DB.Close()
	pub, signingKey, e := ed25519.GenerateKey(rand.Reader)
	must(e)
	must(s.SetSigningKey(pub, signingKey))
	must(s.Admin("admin@example.org", "test-only-password", false))
	s.Measure = false
	ts := httptest.NewTLSServer(s.Handler())
	defer ts.Close()
	s.Origin = ts.URL
	var cookie *http.Cookie
	csrf := ""
	request := func(method, path string, body any, rev int) (server.M, error) {
		b, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		req, e := http.NewRequest(method, ts.URL+"/api/v1/"+path, bytes.NewReader(b))
		if e != nil {
			return nil, e
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", ts.URL)
		if cookie != nil {
			req.AddCookie(cookie)
			req.Header.Set("X-CSRF-Token", csrf)
		}
		req.Header.Set("If-Match", fmt.Sprintf("\"%d\"", rev))
		req.Header.Set("Idempotency-Key", fmt.Sprintf("request-%d", rev))
		res, e := ts.Client().Do(req)
		if e != nil {
			return nil, e
		}
		defer res.Body.Close()
		if res.StatusCode >= 300 {
			return nil, fmt.Errorf("%s HTTP %d", path, res.StatusCode)
		}
		if path == "auth/login" {
			cookie = res.Cookies()[0]
		}
		var out server.M
		e = json.NewDecoder(res.Body).Decode(&out)
		return out, e
	}
	user, e := request("POST", "auth/login", server.M{"email": "admin@example.org", "password": "test-only-password"}, 0)
	must(e)
	csrf = user["csrfToken"].(string)
	lines, exits := []server.M{}, []server.M{}
	for i := range 4 {
		lines = append(lines, server.M{"id": fmt.Sprint("L", i), "host": fmt.Sprintf("l%d.example", i), "name": "line", "region": "日本", "type": "VLESS"})
	}
	for i := range 14 {
		exits = append(exits, server.M{"id": fmt.Sprint("E", i), "host": fmt.Sprintf("e%d.example", i), "name": "exit", "region": "日本", "protocol": "TCP", "ipType": "VLESS", "compatGroup": "g", "port": 443})
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	must(e)
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	_, e = request("POST", "restore", server.M{"schemaVersion": 2, "lines": lines, "exits": exits, "rules": []server.M{{"id": "R", "lineId": "L0", "port": port, "enabled": true, "exitId": "E0", "compatGroup": "g"}}}, 0)
	must(e)
	var ids []string
	for i := range 2 {
		x := exits[i]
		p, err := request("POST", "profiles", server.M{"exitId": x["id"], "host": x["host"], "port": 443, "protocol": "Shadowsocks", "method": "aes-128-gcm", "password": "fixture"}, i+1)
		must(err)
		ids = append(ids, p["ids"].([]any)[0].(string))
	}
	_, e = request("PUT", "rules/R", server.M{"id": "R", "lineId": "L0", "port": port, "enabled": true, "exitId": "E0", "profileId": ids[0], "profileIds": ids}, 3)
	must(e)
	binding, e := s.Binding("issue", "L0")
	must(e)
	token := filepath.Join(dir, "token")
	must(os.WriteFile(token, []byte(binding["token"].(string)), 0600))
	a, e := New(Config{ServerURL: ts.URL, TokenFile: token, Line: binding["lineUid"].(string), Binding: binding["bindingId"].(string), StateDir: dir, PublicKey: base64.RawStdEncoding.EncodeToString(pub), Listen: "127.0.0.1", Ports: [][2]int{{1024, 65535}}})
	must(e)
	a.client = ts.Client()
	a.state.Binding = a.Binding
	a.resolve = func(context.Context, protocol.Target) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	defer a.engine.Stop(0)
	_, e = s.DB.Exec(`with recursive minutes(m) as (values(0) union all select m+1 from minutes where m<10079)
 insert into samples select l.uid,x.uid,1,?-m,'ok',1000+m,?,? from lines l cross join exits x cross join minutes`, time.Now().UnixMilli()/60000, time.Now().UnixMilli(), time.Now().UnixMilli())
	must(e)
	var count int
	must(s.DB.QueryRow("select count(*) from samples").Scan(&count))
	if count != 564480 {
		t.Fatal(count)
	}
	syncOnce := func() {
		for range 2 {
			_, _, e := a.step(context.Background())
			must(e)
		}
	}
	syncOnce()
	var durations []time.Duration
	var peak uint64
	var failures int
	for i := range 100 {
		read := make(chan error, 1)
		go func() { _, err := request("GET", "latency/history?lineId=L0&exitId=E0&range=7d", nil, -1); read <- err }()
		start := time.Now()
		o, err := request("POST", "rules/R/switch", server.M{"exitId": fmt.Sprint("E", 1-i%2), "profileId": ids[1-i%2]}, 4+i)
		if err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
		syncOnce()
		op, e := request("GET", "operations/"+o["operationId"].(string), nil, -1)
		if e != nil || op["state"] != "applied" {
			failures++
		}
		durations = append(durations, time.Since(start))
		if err := <-read; err != nil {
			failures++
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		peak = max(peak, m.HeapAlloc)
	}
	slices.Sort(durations)
	t.Logf("samples=%d n=100 p50=%s p95=%s failures=%d heap_sample_max=%d", count, durations[49], durations[94], failures, peak)
	if failures > 0 {
		t.Fail()
	}
}
