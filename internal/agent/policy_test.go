package agent

import (
	"astral/internal/protocol"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
)

func TestPolicy(t *testing.T) {
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	a := Agent{Config: Config{Line: "L", Ports: [][2]int{{10000, 11000}}}, key: pub, control: "panel.example"}
	a.resolve = a.addresses
	if _, err := a.validateIPs([]netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("::ffff:127.0.0.1")}); err != denied {
		t.Fatal("mixed DNS allowed")
	}
	for _, h := range []string{"127.0.0.1", "::1", "::ffff:169.254.169.254", "10.0.0.1", "100.64.0.1", "fc00::1", "panel.example", "0.0.0.0"} {
		x := protocol.Target{Host: h, Port: 443}
		x.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, x.Message()))
		if _, e = a.addresses(context.Background(), x); e == nil {
			t.Fatal(h)
		}
	}
	x := protocol.Target{Host: "approved.example", Port: 443}
	x.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, x.Message()))
	snap := protocol.Snapshot{Line: "L", Schema: 1, Routes: []protocol.Route{{Listen: 10001, Rule: "R", Target: x}}}
	test := func(valid bool) {
		b, e := json.Marshal(snap)
		if e != nil {
			t.Fatal(e)
		}
		_, err := a.validate(b, &protocol.Version{Hash: protocol.Hash(b)})
		if valid != (err == nil) {
			t.Fatal(err, snap)
		}
	}
	test(true)
	snap.Routes[0].Port++
	test(false)
	snap.Routes[0].Port--
	snap.Routes[0].Listen = 22
	test(false)
	snap.Routes[0].Listen = 10001
	snap.Line = "other"
	test(false)
}

func TestCrashBoundary(t *testing.T) {
	// 模拟 rename 成功，尚未提交路由也未上报时进程丢失内存。
	dir := t.TempDir()
	a := Agent{Config: Config{Line: "L", Binding: "b", StateDir: dir}}
	raw := []byte(`{"schema":1,"lineUid":"L","revision":7,"listeners":[]}`)
	saved := state{Binding: "b", Upper: 1024, Snapshot: raw, Current: &protocol.Version{Rev: 7, Hash: protocol.Hash(raw)}}
	if e := a.save(saved); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, ".new-interrupted"), raw[:7], 0600); e != nil {
		t.Fatal(e)
	}
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recovered state
	if e := protocol.Strict(data, &recovered); e != nil {
		t.Fatal(e)
	}
	if _, e := a.validate(recovered.Snapshot, recovered.Current); e != nil || recovered.Current.Rev != 7 {
		t.Fatal(e)
	}
	recovered.Snapshot[1] = 'x'
	if _, e := a.validate(recovered.Snapshot, recovered.Current); e == nil {
		t.Fatal("accepted corrupted snapshot")
	}
}

func TestExplicitListenPort(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte(base64.RawURLEncoding.EncodeToString(make([]byte, 32))), 0600); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{ServerURL: "https://127.0.0.1", Listen: "127.0.0.1", Line: "L", Binding: "B", TokenFile: token, StateDir: dir, PublicKey: base64.RawStdEncoding.EncodeToString(pub)}
	for _, ports := range [][][2]int{{{0, 0}}, {{1, 1023}}, {{1023, 1024}}, {{1, 65535}}, {{443, 443}, {443, 443}}, {{65536, 65536}}} {
		cfg.Ports = ports
		if _, err = New(cfg); err == nil {
			t.Fatalf("accepted invalid range: %v", ports)
		}
	}
	cfg.Ports = [][2]int{{1, 1}, {443, 443}, {1023, 1023}, {1024, 65535}}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	target := protocol.Target{Host: "landing.example", Port: 8443}
	target.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, target.Message()))
	for _, port := range []int{1, 443, 1023, 65535, 442, 444} {
		body, err := json.Marshal(protocol.Snapshot{Line: "L", Schema: 1, Routes: []protocol.Route{{Listen: port, Rule: "R", Target: target}}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.validate(body, &protocol.Version{Hash: protocol.Hash(body)})
		if (port == 442 || port == 444) != (err != nil) {
			t.Fatal(port, err)
		}
	}
}
