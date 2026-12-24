package forward

import (
	"astral/internal/protocol"
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"
)

func udpAddr(port int) *net.UDPAddr { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port} }
func udpSocket(t *testing.T, n int) *net.UDPConn {
	t.Helper()
	s, err := net.ListenUDP("udp4", udpAddr(n))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func udpClient(t *testing.T, n int) *net.UDPConn {
	t.Helper()
	s, err := net.DialUDP("udp4", nil, udpAddr(n))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
func udpEngine(total, per int) *Engine {
	return NewDual("127.0.0.1", func(_ context.Context, t protocol.Target) (*net.TCPConn, error) {
		return net.DialTCP("tcp4", nil, &net.TCPAddr{IP: udpAddr(0).IP, Port: t.Port})
	}, func(_ context.Context, t protocol.Target) (*net.UDPConn, error) {
		return net.DialUDP("udp4", nil, udpAddr(t.Port))
	}, total, per)
}
func freeDual(t *testing.T) int {
	t.Helper()
	for range 40 {
		l := listener(t)
		n := l.Addr().(*net.TCPAddr).Port
		u, err := net.ListenUDP("udp4", udpAddr(n))
		l.Close()
		if err == nil {
			u.Close()
			return n
		}
	}
	t.Fatal("no free dual listener")
	return 0
}
func recvUDP(t *testing.T, c *net.UDPConn) ([]byte, netip.AddrPort) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	v := make([]byte, 65535)
	n, src, e := c.ReadFromUDPAddrPort(v)
	if e != nil {
		t.Fatal(e)
	}
	return v[:n], src
}
func sendTo(t *testing.T, c *net.UDPConn, b []byte, src netip.AddrPort) {
	t.Helper()
	if _, err := c.WriteToUDPAddrPort(b, src); err != nil {
		t.Fatal(err)
	}
}
func emit(t *testing.T, c *net.UDPConn, b []byte) {
	t.Helper()
	if _, err := c.Write(b); err != nil {
		t.Fatal(err)
	}
}
func checkPacket(t *testing.T, c *net.UDPConn, expected []byte) netip.AddrPort {
	t.Helper()
	b, addr := recvUDP(t, c)
	if !bytes.Equal(b, expected) {
		t.Fatalf("want %d bytes, got %d; payload mismatch", len(expected), len(b))
	}
	return addr
}
func quiet(t *testing.T, c *net.UDPConn) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(75 * time.Millisecond))
	var b [64]byte
	_, _, err := c.ReadFromUDPAddrPort(b[:])
	var e net.Error
	if !errors.As(err, &e) || !e.Timeout() {
		t.Fatalf("unexpected datagram or read error: %v", err)
	}
}
func TestUDPPerClientAndPortCutover(t *testing.T) {
	a, b := udpSocket(t, 0), udpSocket(t, 0)
	pa, pb := a.LocalAddr().(*net.UDPAddr).Port, b.LocalAddr().(*net.UDPAddr).Port
	one, two := freeDual(t), freeDual(t)
	if one == two {
		t.Skip("ephemeral port reused")
	}
	routes := []protocol.Route{{Listen: one, Rule: "r1", UDP: true, Target: protocol.Target{Port: pa}}, {Listen: two, Rule: "r2", UDP: true, Target: protocol.Target{Port: pa}}}
	e := udpEngine(16, 8)
	defer e.Stop(0)
	apply := func() {
		t.Helper()
		if _, err := e.Apply(routes, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	apply()
	c1, c2, c3 := udpClient(t, one), udpClient(t, one), udpClient(t, two)
	large := bytes.Repeat([]byte{1, 7, 2, 3}, 15000)
	emit(t, c1, large)
	s1 := checkPacket(t, a, large)
	emit(t, c2, []byte{})
	s2 := checkPacket(t, a, []byte{})
	emit(t, c3, []byte("other"))
	s3 := checkPacket(t, a, []byte("other"))
	if s1 == s2 || s1 == s3 || s2 == s3 {
		t.Fatal("mixed client associations")
	}
	sendTo(t, a, []byte("two"), s2)
	checkPacket(t, c2, []byte("two"))
	sendTo(t, a, []byte{}, s1)
	checkPacket(t, c1, []byte{})
	sendTo(t, a, large, s3)
	checkPacket(t, c3, large)
	// Delayed old-target replies and stale upstream sockets must never reach new clients.
	routes[0].Port = pb
	routes[0].Epoch++
	apply()
	sendTo(t, a, []byte("old"), s1)
	quiet(t, c1)
	emit(t, c1, []byte("new"))
	next := checkPacket(t, b, []byte("new"))
	sendTo(t, b, []byte("B"), next)
	checkPacket(t, c1, []byte("B"))
	emit(t, c3, []byte("still"))
	if got := checkPacket(t, a, []byte("still")); got != s3 {
		t.Fatal("second listener's association was dropped")
	}
	routes[0].UDP = false
	apply()
	rebound := udpSocket(t, one)
	rebound.Close()
	tcp, err := net.DialTimeout("tcp", udpAddr(one).String(), time.Second)
	if err != nil {
		t.Fatal("disabling UDP closed TCP", err)
	}
	tcp.Close()
}
func TestUDPBindRollbackAndColdRepair(t *testing.T) {
	p, other := freeDual(t), freeDual(t)
	if p == other {
		t.Skip("ephemeral port reused")
	}
	occupied := udpSocket(t, p)
	e := udpEngine(4, 2)
	defer e.Stop(0)
	old := []protocol.Route{{Listen: other, Rule: "keep"}}
	if _, err := e.Apply(old, false, nil); err != nil {
		t.Fatal(err)
	}
	dual := append(old, protocol.Route{Listen: p, UDP: true, Rule: "new"})
	persisted := false
	if _, err := e.Apply(dual, false, func() error { persisted = true; return nil }); !errors.Is(err, ErrPort) || persisted {
		t.Fatal(err, persisted)
	}
	if e.Listening(p) || !e.Listening(other) {
		t.Fatal("partially committed change")
	}
	// The staged TCP handle must also have been rolled back.
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: udpAddr(0).IP, Port: p})
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	missing, err := e.Apply(dual, true, nil)
	if err != nil || len(missing) != 1 || missing[0] != p || len(e.Issues(dual)) != 1 {
		t.Fatal(missing, err)
	}
	c, err := net.DialTimeout("tcp", udpAddr(p).String(), time.Second)
	if err != nil {
		t.Fatal("healthy TCP lost on cold start", err)
	}
	c.Close()
	occupied.Close()
	if _, err := e.Apply(dual, false, func() error { return errors.New("disk") }); !errors.Is(err, ErrDisk) {
		t.Fatal(err)
	}
	probe := udpSocket(t, p)
	probe.Close()
	if _, err := e.Apply(dual, true, nil); err != nil || len(e.Issues(dual)) != 0 {
		t.Fatal(err, e.Issues(dual))
	}
}
func TestUDPBoundedSessionsAndIdleExpiry(t *testing.T) {
	dst := udpSocket(t, 0)
	p := freeDual(t)
	e := udpEngine(1, 1)
	e.udpIdle = 350 * time.Millisecond
	defer e.Stop(0)
	r := []protocol.Route{{Listen: p, Rule: "r", UDP: true, Target: protocol.Target{Port: dst.LocalAddr().(*net.UDPAddr).Port}}}
	if _, err := e.Apply(r, false, nil); err != nil {
		t.Fatal(err)
	}
	a, b := udpClient(t, p), udpClient(t, p)
	emit(t, a, []byte("a"))
	from := checkPacket(t, dst, []byte("a"))
	emit(t, b, []byte("drop"))
	quiet(t, dst)
	// Another client cannot inject replies from another upstream port.
	spoof := udpSocket(t, 0)
	sendTo(t, spoof, []byte("foreign"), from)
	quiet(t, a)
	deadline := time.Now().Add(2 * time.Second)
	for {
		e.mu.Lock()
		empty := e.udpCount == 0
		e.mu.Unlock()
		if empty {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("association did not expire")
		}
		time.Sleep(5 * time.Millisecond)
	}
	emit(t, b, []byte("b"))
	resp := checkPacket(t, dst, []byte("b"))
	sendTo(t, dst, []byte("ok"), resp)
	checkPacket(t, b, []byte("ok"))
}
