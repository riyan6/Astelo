package agent

import (
	"astral/internal/forward"
	"astral/internal/protocol"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func TestSameVPSLocalTCP(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	listen := func() *net.TCPListener {
		s, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	service := listen()
	reservation := listen()
	endpoint := service.Addr().(*net.TCPAddr).Port
	ingress := reservation.Addr().(*net.TCPAddr).Port
	svc := protocol.LocalService{Host: "entry.example", Port: endpoint}
	a := Agent{Config: Config{Line: "lineA", Listen: "127.0.0.1", Ports: [][2]int{{ingress, ingress}}, LocalServices: []protocol.LocalService{svc}}, key: pub, control: "panel.example"}
	a.resolve = a.addresses
	sign := func(x protocol.Target) protocol.Target {
		x.Signature = base64.RawStdEncoding.EncodeToString(ed25519.Sign(priv, x.Message()))
		return x
	}
	target := sign(protocol.Target{ID: "X", UID: "target", Rev: 1, Host: svc.Host, Port: svc.Port, LocalLine: a.Line})
	for _, tc := range []protocol.Target{
		{LocalLine: "lineB", Host: svc.Host, Port: svc.Port},
		{LocalLine: a.Line, Host: "alias.example", Port: svc.Port},
		{LocalLine: a.Line, Host: svc.Host, Port: ingress},
		{LocalLine: a.Line, Host: svc.Host, Port: 22},
		{LocalLine: a.Line, Host: svc.Host, Port: 8080},
		{LocalLine: a.Line, Host: a.control, Port: svc.Port},
		{Host: "127.0.0.1", Port: svc.Port},
		{Host: "10.0.0.1", Port: svc.Port},
		{Host: "169.254.169.254", Port: svc.Port},
	} {
		if _, err := a.addresses(context.Background(), sign(tc)); err != denied {
			t.Fatalf("unexpected eligibility %#v %v", tc, err)
		}
	}
	tampered := target
	tampered.LocalLine = ""
	if _, err := a.addresses(context.Background(), tampered); err != denied {
		t.Fatal("removed scope without invalidating signature")
	}
	a.LocalServices = nil
	if _, err := a.addresses(context.Background(), target); err != denied {
		t.Fatal("missing explicit grant")
	}
	a.LocalServices = []protocol.LocalService{svc}
	if _, err := a.validateIPs([]netip.Addr{netip.MustParseAddr("127.0.0.1")}); err != denied {
		t.Fatal("ordinary DNS path accepted loopback")
	}
	raw, _ := json.Marshal(protocol.Snapshot{Schema: 1, Line: a.Line, Rev: 1, Routes: []protocol.Route{{Rule: "R", Listen: ingress, Target: target}}})
	routes, err := a.validate(raw, &protocol.Version{Rev: 1, Hash: protocol.Hash(raw)})
	if err != nil {
		t.Fatal(err)
	}
	a.engine = forward.New(a.Listen, a.dial, 4, 2)
	defer a.engine.Stop(time.Second)
	reservation.Close()
	if _, err := a.engine.Apply(routes, false, nil); err != nil {
		t.Fatal(err)
	}
	service.SetDeadline(time.Now().Add(3 * time.Second))
	go func() {
		c, e := service.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		_, _ = io.WriteString(c, "local-only")
	}()
	c, err := net.DialTimeout("tcp4", protocol.Address(a.Listen, ingress), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(3 * time.Second))
	out := make([]byte, len("local-only"))
	if _, err := io.ReadFull(c, out); err != nil || string(out) != "local-only" {
		t.Fatal("local TCP forward failed", string(out), err)
	}
}

func TestRejectInvalidLocalServiceConfig(t *testing.T) {
	u, _ := url.Parse("https://127.0.0.1:8443")
	a := Agent{Config: Config{Line: "L", Ports: [][2]int{{18888, 18899}}}, control: u.Hostname()}
	for _, port := range []int{0, 22, 8080, 8443, 18889, 65536, 23456} {
		a.LocalServices = []protocol.LocalService{{Host: "entry.example", Port: port}}
		if err := a.validateLocalConfig(u); err == nil {
			t.Fatal("permitted invalid service or co-located management", port)
		}
	}
	a.LocalServices = []protocol.LocalService{{Host: "entry.example", Port: 18889}}
	if a.allowedLocal(protocol.Target{LocalLine: "L", Host: "entry.example", Port: 18889}) {
		t.Fatal("allowed listener loop")
	}
}
