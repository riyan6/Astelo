package forward

import (
	"astral/internal/protocol"
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func listener(t *testing.T) *net.TCPListener {
	l, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { l.Close() })
	return l
}
func TestSwitch(t *testing.T) {
	a, b, l1, l2, busy := listener(t), listener(t), listener(t), listener(t), listener(t)
	for label, l := range map[string]*net.TCPListener{"A": a, "B": b} {
		go func() {
			for {
				c, e := l.Accept()
				if e != nil {
					return
				}
				go func() {
					defer c.Close()
					sc := bufio.NewScanner(c)
					for sc.Scan() {
						io.WriteString(c, label+sc.Text())
					}
					time.Sleep(time.Millisecond * 30)
					io.WriteString(c, "end")
				}()
			}
		}()
	}
	e := New("127.0.0.1", func(ctx context.Context, x protocol.Target) (*net.TCPConn, error) {
		return net.DialTCP("tcp", nil, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: x.Port})
	}, 100, 50)
	defer e.Stop(0)
	num := func(l *net.TCPListener) int { return l.Addr().(*net.TCPAddr).Port }
	r := []protocol.Route{{Rule: "R1", Listen: num(l1), Target: protocol.Target{Port: num(a)}}, {Rule: "R2", Listen: num(l2), Target: protocol.Target{Port: num(a)}}}
	l1.Close()
	l2.Close()
	apply := func() {
		if _, err := e.Apply(r, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	apply()
	connect := func(l *net.TCPListener) *net.TCPConn {
		c, err := net.DialTCP("tcp", nil, l.Addr().(*net.TCPAddr))
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(3 * time.Second))
		t.Cleanup(func() { c.Close() })
		return c
	}
	echo := func(c net.Conn, label string) {
		t.Helper()
		io.WriteString(c, "x\n")
		v := make([]byte, 2)
		_, err := io.ReadFull(c, v)
		if err != nil || string(v) != label+"x" {
			t.Fatal(string(v), err)
		}
	}
	one, two := connect(l1), connect(l2)
	echo(one, "A")
	echo(two, "A")
	r[0].Port = num(b)
	apply()
	echo(one, "A")
	echo(two, "A")
	three := connect(l1)
	echo(three, "B")
	r[0].Epoch++
	r[0].Port = num(a)
	apply()
	for _, c := range []net.Conn{one, three} {
		if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	}
	four := connect(l1)
	echo(four, "A")
	apply()
	echo(four, "A")
	echo(two, "A")
	r[0].Port = num(b)
	if _, err := e.Apply(append(r, protocol.Route{Listen: num(busy)}), false, nil); !errors.Is(err, ErrPort) {
		t.Fatal(err)
	}
	if _, err := e.Apply(r, false, func() error { return errors.New("disk") }); !errors.Is(err, ErrDisk) {
		t.Fatal(err)
	}
	echo(connect(l1), "A")
	four.CloseWrite()
	v, err := io.ReadAll(four)
	if string(v) != "end" || err != nil {
		t.Fatal(string(v), err)
	}
	r = r[1:]
	apply()
	echo(two, "A")
}

func TestColdRecoveryAndCancellation(t *testing.T) {
	free, busy := listener(t), listener(t)
	n := free.Addr().(*net.TCPAddr).Port
	occupied := busy.Addr().(*net.TCPAddr).Port
	free.Close()
	entered := make(chan struct{})
	canceled := make(chan struct{})
	e := New("127.0.0.1", func(ctx context.Context, _ protocol.Target) (*net.TCPConn, error) {
		close(entered)
		<-ctx.Done()
		close(canceled)
		return nil, ctx.Err()
	}, 5, 5)
	defer e.Stop(0)
	routes := []protocol.Route{{Rule: "A", Listen: n}, {Rule: "B", Listen: occupied}}
	if _, err := e.Apply(routes, false, nil); !errors.Is(err, ErrPort) {
		t.Fatal(err)
	}
	check, err := net.ListenTCP("tcp", free.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal("staged listener leaked", err)
	}
	check.Close()
	missing, err := e.Apply(routes, true, nil)
	if err != nil || len(missing) != 1 || missing[0] != occupied {
		t.Fatal(missing, err)
	}
	c, err := net.Dial("tcp", free.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("dial not started")
	}
	busy.Close()
	if _, err = e.Apply(routes, true, nil); err != nil || len(e.Issues(routes)) != 0 {
		t.Fatal("recovery failed")
	}
	select {
	case <-canceled:
		t.Fatal("other listener interrupted")
	default:
	}
	if _, err = e.Apply(routes[1:], false, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("dial not canceled")
	}
}

func TestDuplexDuringSwitch(t *testing.T) {
	upstream, in := listener(t), listener(t)
	in.Close()
	e := New("127.0.0.1", func(ctx context.Context, x protocol.Target) (*net.TCPConn, error) {
		return net.DialTCP("tcp", nil, upstream.Addr().(*net.TCPAddr))
	}, 8, 8)
	defer e.Stop(0)
	routes := []protocol.Route{{Listen: in.Addr().(*net.TCPAddr).Port, Rule: "x"}}
	if _, err := e.Apply(routes, false, nil); err != nil {
		t.Fatal(err)
	}
	c, err := net.DialTCP("tcp", nil, in.Addr().(*net.TCPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	deadline := time.Now().Add(10 * time.Second)
	upstream.SetDeadline(deadline)
	other, err := upstream.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	c.SetDeadline(deadline)
	other.SetDeadline(deadline)
	a, b := bytes.Repeat([]byte{0, 127, 255, 3}, 1<<20), bytes.Repeat([]byte{3, 255, 127, 0}, 1<<20)
	results := make(chan error, 4)
	for _, v := range []struct {
		conn          *net.TCPConn
		send, receive []byte
	}{{c, a, b}, {other, b, a}} {
		go func() {
			_, err := io.Copy(v.conn, bytes.NewReader(v.send))
			if err == nil {
				err = v.conn.CloseWrite()
			}
			results <- err
		}()
		go func() {
			data, err := io.ReadAll(v.conn)
			if err == nil && !bytes.Equal(data, v.receive) {
				err = errors.New("byte mismatch")
			}
			results <- err
		}()
	}
	for i := 0; i < 100; i++ {
		routes[0].Port = 10001 + i
		if _, err := e.Apply(routes, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	for range 4 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	e.Stop(2 * time.Second)
	if e.count != 0 {
		t.Fatal("live sessions", e.count)
	}
}
