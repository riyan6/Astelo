package agent

import (
	"astral/internal/protocol"
	"astral/internal/server"
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEndToEnd(t *testing.T)      { testEndToEnd(t, false) }
func TestFixedEndToEnd(t *testing.T) { testEndToEnd(t, true) }
func testEndToEnd(t *testing.T, fixed bool) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	s, e := server.Open(filepath.Join(dir, "db"))
	must(e)
	defer s.DB.Close()
	pub, signingKey, e := ed25519.GenerateKey(rand.Reader)
	must(e)
	must(s.SetSigningKey(pub, signingKey))
	pass := "test-only-secret"
	must(s.Admin("test@example.org", pass, false))
	s.Static = "../../dist"
	ts := httptest.NewTLSServer(s.Handler())
	defer ts.Close()
	s.Origin = ts.URL
	var cookie *http.Cookie
	var csrf string
	var revision int
	var key int
	call := func(method, path string, body any, expect int) server.M {
		t.Helper()
		b, _ := json.Marshal(body)
		req, e := http.NewRequest(method, ts.URL+"/api/v1/"+path, bytes.NewReader(b))
		must(e)
		req.Header.Set("Origin", ts.URL)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		req.Header.Set("If-Match", fmt.Sprintf("\"%d\"", revision))
		key++
		req.Header.Set("Idempotency-Key", fmt.Sprint(key))
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res, e := ts.Client().Do(req)
		must(e)
		defer res.Body.Close()
		if len(res.Cookies()) > 0 {
			cookie = res.Cookies()[0]
		}
		var out server.M
		must(json.NewDecoder(res.Body).Decode(&out))
		if res.StatusCode != expect {
			t.Fatalf("%s %d %#v", path, res.StatusCode, out)
		}
		if v, ok := out["revision"].(float64); ok {
			revision = int(v)
		}
		return out
	}
	call("GET", "network", nil, 401)
	csrf = call("POST", "auth/login", server.M{"email": "test@example.org", "password": pass}, 200)["csrfToken"].(string)
	call("POST", "lines", server.M{"id": "L", "name": "入口", "region": "日本", "type": "VLESS", "host": "entry.example"}, 200)
	listen := func() *net.TCPListener {
		l, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		must(e)
		t.Cleanup(func() { l.Close() })
		return l
	}
	port := func(l *net.TCPListener) int { return l.Addr().(*net.TCPAddr).Port }
	profiles := map[string]string{}
	portsByExit := map[string]int{}
	for _, id := range []string{"A", "B", "C"} {
		l := listen()
		portsByExit[id] = port(l)
		if !fixed {
			// The landing serves both real kernel protocols at the same numeric endpoint.
			u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port(l)})
			must(err)
			t.Cleanup(func() { u.Close() })
			go func() {
				var b [65535]byte
				for {
					n, peer, err := u.ReadFromUDPAddrPort(b[:])
					if err != nil {
						return
					}
					u.WriteToUDPAddrPort(append([]byte(id+"|"), b[:n]...), peer)
				}
			}()
		}
		go func() {
			for {
				c, e := l.Accept()
				if e != nil {
					return
				}
				go func() {
					defer c.Close()
					scan := bufio.NewScanner(c)
					for scan.Scan() {
						io.WriteString(c, id+"|"+scan.Text()+"\n")
					}
				}()
			}
		}()
		group := "g"
		if id == "C" {
			group = "other"
		}
		call("POST", "exits", server.M{"id": id, "host": id + ".example", "name": id, "protocol": "TCP", "ipType": "VLESS", "region": "日本", "port": port(l), "compatGroup": group}, 200)
		host, targetPort := id+".example", port(l)
		if id == "B" {
			// 模拟复制协议后忘记更改另一落地的真实地址。
			host, targetPort = "A.example", portsByExit["A"]
		}
		out := call("POST", "profiles", server.M{"exitId": id, "protocol": "Shadowsocks", "method": "aes-256-gcm", "password": group, "host": host, "port": targetPort}, 200)
		profiles[id] = out["ids"].([]any)[0].(string)
	}
	call("GET", "network", nil, 200)
	binding, e := s.Binding("issue", "L")
	must(e)
	if fixed {
		version := protocol.BuildVersion
		t.Cleanup(func() { protocol.BuildVersion = version })
		protocol.BuildVersion = "v0.1.0-beta.11"
		// 用同一个标准面板绑定；安装兑换、旧库识别由 server 测试另验。
		_, e = s.DB.Exec("update agents set panel_enrolled=1 where line_uid=?", binding["lineUid"])
		must(e)
	}
	token := filepath.Join(dir, "token")
	must(os.WriteFile(token, []byte(binding["token"].(string)), 0600))
	cfg := Config{ServerURL: ts.URL, TokenFile: token, StateDir: dir, Line: binding["lineUid"].(string), Binding: binding["bindingId"].(string), Listen: "127.0.0.1", PublicKey: base64.RawStdEncoding.EncodeToString(pub), Ports: [][2]int{{1024, 65535}}}
	start := func() func() {
		a, e := New(cfg)
		must(e)
		a.client = ts.Client()
		a.resolve = func(context.Context, protocol.Target) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- a.Run(ctx) }()
		return func() { cancel(); must(<-done) }
	}
	p, q := listen(), listen()
	p.Close()
	line := server.M{"id": "L", "name": "入口", "region": "日本", "type": "VLESS", "host": "entry.example", "entryHost": "iepl.example", "entryPort": 443, "listenPort": port(p)}
	if fixed {
		cfg.Ports = [][2]int{{port(p), port(p)}}
		cfg.ManagedMappings = &fixed
		call("PUT", "lines/L", line, 200)
	} else {
		q.Close()
	}
	for i, l := range []*net.TCPListener{p, q} {
		if fixed && i == 1 {
			break
		}
		call("POST", "rules", server.M{"id": fmt.Sprint(i), "udp": !fixed && i == 0, "lineId": "L", "exitId": "A", "port": port(l), "enabled": true, "profileId": profiles["A"], "profileIds": []string{profiles["A"], profiles["B"]}}, 202)
	}
	stop := start()
	wait := func() {
		for i := 0; i < 100; i++ {
			net := call("GET", "network", nil, 200)
			st := net["lineStates"].([]any)[0].(map[string]any)
			if st["sync"] == "applied" {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("not applied")
	}
	wait()
	dial := func(l *net.TCPListener) net.Conn {
		c, e := net.DialTimeout("tcp", l.Addr().String(), time.Second)
		must(e)
		t.Cleanup(func() { c.Close() })
		return c
	}
	echo := func(c net.Conn, id string) {
		t.Helper()
		must(c.SetDeadline(time.Now().Add(2 * time.Second)))
		_, e := io.WriteString(c, "ok\n")
		must(e)
		v, e := bufio.NewReader(c).ReadString('\n')
		must(e)
		if v != id+"|ok\n" {
			t.Fatal(v)
		}
	}
	var uc *net.UDPConn
	udpEcho := func(id string) {
		t.Helper()
		if fixed {
			return
		}
		must(uc.SetDeadline(time.Now().Add(2 * time.Second)))
		_, err := uc.Write([]byte{0, 7, 255})
		must(err)
		var b [32]byte
		n, err := uc.Read(b[:])
		must(err)
		if !bytes.Equal(b[:n], append([]byte(id+"|"), 0, 7, 255)) {
			t.Fatal("wrong UDP landing", b[:n])
		}
	}
	if !fixed {
		uc, e = net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port(p)})
		must(e)
		t.Cleanup(func() { uc.Close() })
		udpEcho("A")
	}
	c1 := dial(p)
	if fixed {
		echo(c1, "A")
		line["additionalMappings"] = []server.M{{"entryHost": "iepl.example", "entryPort": 8443, "listenPort": port(q), "type": "Vless"}}
		call("PUT", "lines/L", line, 200)
		call("POST", "rules", server.M{"id": "1", "lineId": "L", "exitId": "A", "port": port(q), "enabled": true, "profileId": profiles["A"], "profileIds": []string{profiles["A"], profiles["B"]}}, 202)
		// 先占住新增端口，整版拒绝时原长连接必须继续工作。
		for i := 0; ; i++ {
			st := call("GET", "network", nil, 200)["lineStates"].([]any)[0].(map[string]any)
			if st["sync"] == "failed" {
				if st["errorCode"] != "PORT_IN_USE" {
					t.Fatal(st)
				}
				echo(c1, "A")
				q.Close()
				call("POST", "lines/L/retry", server.M{"failedRev": st["failedRev"]}, 202)
				break
			}
			if i > 100 {
				t.Fatal("expected occupied listener")
			}
			time.Sleep(100 * time.Millisecond)
		}
		wait()
	}
	c2 := dial(q)
	echo(c1, "A")
	echo(c2, "A")
	// 两条规则仍引用 B 作为候选；直接修正其地址不应下发快照或切断 A。
	before := call("GET", "network", nil, 200)["lineStates"].([]any)[0].(map[string]any)
	edit := server.M{"exitId": "B", "protocol": "Shadowsocks", "method": "aes-256-gcm", "host": "B.example", "port": portsByExit["B"]}
	call("PUT", "profiles/"+profiles["B"], edit, 200)
	after := call("GET", "network", nil, 200)["lineStates"].([]any)[0].(map[string]any)
	if before["desiredRev"] != after["desiredRev"] || after["sync"] != "applied" {
		t.Fatal("editing an inactive candidate changed active listeners")
	}
	echo(c1, "A")
	echo(c2, "A")
	udpEcho("A")
	call("POST", "rules/0/switch", server.M{"profileId": profiles["C"], "exitId": "C"}, 422)
	call("POST", "rules/0/switch", server.M{"profileId": profiles["B"], "exitId": "B"}, 202)
	wait()
	checkClosed := func(c net.Conn) {
		t.Helper()
		c.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := c.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
			t.Fatal("old session survived destination change", err)
		}
	}
	checkClosed(c1)
	c3 := dial(p)
	echo(c2, "A")
	echo(c3, "B")
	udpEcho("B")
	call("POST", "rules/0/switch", server.M{"profileId": profiles["A"], "exitId": "A", "mode": "force"}, 202)
	wait()
	checkClosed(c3)
	echo(c2, "A")
	fresh := dial(p)
	echo(fresh, "A")
	fresh.Close()
	job := call("POST", "latency/refresh", server.M{}, 202)
	for i := 0; ; i++ {
		if call("GET", "latency/refresh/"+job["jobId"].(string), nil, 200)["finished"] == true {
			break
		}
		if i > 80 {
			t.Fatal("refresh timeout")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if call("GET", "latency/matrix", nil, 200)["items"].([]any)[0].(map[string]any)["status"] != "ok" {
		t.Fatal("no measurement")
	}
	if !fixed && os.Getenv("ASTRAL_BROWSER_TEST") == "1" {
		t.Log("isolated fixture", ts.URL, port(p), port(q))
		time.Sleep(8 * time.Minute)
	}
	live := dial(p)
	echo(live, "A")
	call("POST", "rules/0/enabled", server.M{"enabled": false}, 202)
	wait()
	live.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := live.Read(make([]byte, 1)); err == nil || os.IsTimeout(err) {
		t.Fatal("stop did not close", err)
	}
	if c, err := net.DialTimeout("tcp", p.Addr().String(), time.Second); err == nil {
		c.Close()
		t.Fatal("listener remains open")
	}
	echo(c2, "A")
	call("POST", "rules/0/enabled", server.M{"enabled": true}, 202)
	wait()
	ts.Close()
	echo(c2, "A")
	c2.Close()
	// 关闭客户端后恢复已提交版本，管理端仍不可用。
	stop()
	stop = start()
	var c4 net.Conn
	for i := 0; i < 50; i++ {
		c4, e = net.DialTimeout("tcp", p.Addr().String(), time.Second)
		if e == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	must(e)
	echo(c4, "A")
	udpEcho("A")
	c4.Close()
	if fixed {
		echo(dial(q), "A")
	}
	stop()
}
