package forward

import (
	"astral/internal/protocol"
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"
)

// Each association is scoped to a particular listener, client source and selected target.
type UDPDial func(context.Context, protocol.Target) (*net.UDPConn, error)
type udpPort struct {
	write sync.Mutex
	conn  *net.UDPConn
	peers map[netip.AddrPort]*udpPeer
}

func newUDPPort(c *net.UDPConn) *udpPort {
	return &udpPort{conn: c, peers: make(map[netip.AddrPort]*udpPeer)}
}

type udpPeer struct {
	client  netip.AddrPort
	ctx     context.Context
	cancel  context.CancelFunc
	out     *net.UDPConn // protected by Engine.mu
	queued  int
	packets chan []byte
	sending sync.Mutex // only guards a datagram being returned to this client
}

func (s *udpPeer) drain() { s.sending.Lock(); s.sending.Unlock() }

// Called with Engine.mu held. Delete before releasing the lock so a new target
// never inherits a client's old upstream socket, even on rapid A→B→A changes.
func (e *Engine) removePeer(u *udpPort, s *udpPeer) {
	if u.peers[s.client] != s {
		return
	}
	delete(u.peers, s.client)
	s.cancel()
	if s.out != nil {
		s.out.Close()
	}
}
func (e *Engine) retireUDP(u *udpPort) []*udpPeer {
	peers := make([]*udpPeer, 0, len(u.peers))
	for _, s := range u.peers {
		e.removePeer(u, s)
		peers = append(peers, s)
	}
	return peers
}
func (e *Engine) serveUDP(n int, p *port, u *udpPort) {
	defer e.wg.Done()
	var buf [65535]byte
	for {
		size, src, err := u.conn.ReadFromUDPAddrPort(buf[:])
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if temporary, ok := err.(net.Error); ok && temporary.Temporary() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			e.apply.Lock()
			e.mu.Lock()
			if e.ports[n] == p && p.udp == u {
				p.udp = nil
				e.retireUDP(u)
			}
			e.mu.Unlock()
			u.conn.Close()
			e.apply.Unlock()
			return
		}
		e.mu.Lock()
		if e.closed || e.ports[n] != p || p.udp != u {
			e.mu.Unlock()
			continue
		}
		s := u.peers[src]
		if s == nil {
			// Keep a separate bounded UDP budget; idle UDP peers cannot starve TCP.
			if e.udpCount >= e.total || len(u.peers) >= e.per {
				e.mu.Unlock()
				continue
			}
			ctx, cancel := context.WithCancel(context.Background())
			s = &udpPeer{client: src, ctx: ctx, cancel: cancel, packets: make(chan []byte, 8)}
			u.peers[src] = s
			e.udpCount++
			e.wg.Add(1)
			go e.runUDP(u, s, p.route.Target)
		}
		// Do not wait for DNS or an unrelated, slow peer on the port read loop.
		// Bound both sizes: an empty UDP datagram is valid, not end-of-stream.
		if len(s.packets) < cap(s.packets) && s.queued+size <= 65535 {
			s.queued += size
			s.packets <- bytes.Clone(buf[:size])
		}
		e.mu.Unlock()
	}
}
func (e *Engine) runUDP(u *udpPort, s *udpPeer, target protocol.Target) {
	defer e.wg.Done()
	defer func() { e.mu.Lock(); e.removePeer(u, s); e.udpCount--; e.mu.Unlock() }()
	ctx, stop := context.WithTimeout(s.ctx, 5*time.Second)
	out, err := e.dialUDP(ctx, target)
	stop()
	if err != nil {
		return
	}
	defer out.Close()
	e.mu.Lock()
	if s.ctx.Err() != nil {
		e.mu.Unlock()
		return
	}
	s.out = out
	e.mu.Unlock()
	idle := e.udpIdle
	out.SetReadDeadline(time.Now().Add(idle))
	done := make(chan struct{})
	go func() {
		defer close(done)
		var b [65535]byte
		for {
			n, err := out.Read(b[:])
			if err != nil {
				return
			}
			u.write.Lock()
			s.sending.Lock()
			if s.ctx.Err() != nil {
				s.sending.Unlock()
				u.write.Unlock()
				return
			}
			// Bound shutdown/switch even if the host's send buffer is full.
			u.conn.SetWriteDeadline(time.Now().Add(time.Second))
			_, err = u.conn.WriteToUDPAddrPort(b[:n], s.client)
			s.sending.Unlock()
			u.write.Unlock()
			if err != nil {
				return
			}
			out.SetReadDeadline(time.Now().Add(idle))
		}
	}()
	defer func() { out.Close(); <-done }()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-done:
			return
		case b := <-s.packets:
			e.mu.Lock()
			s.queued -= len(b)
			e.mu.Unlock()
			if s.ctx.Err() != nil {
				return
			}
			out.SetWriteDeadline(time.Now().Add(time.Second))
			if _, err := out.Write(b); err != nil {
				return
			}
			out.SetReadDeadline(time.Now().Add(idle))
		}
	}
}
