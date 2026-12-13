package forward

import (
	"astral/internal/protocol"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"sync"
	"syscall"
	"time"
)

type Dial func(context.Context, protocol.Target) (*net.TCPConn, error)
type session struct {
	in, out *net.TCPConn
	cancel  context.CancelFunc
	ctx     context.Context
}
type port struct {
	listener *net.TCPListener
	route    protocol.Route
	live     map[*session]bool
}
type Engine struct {
	host        string
	dial        Dial
	total, per  int
	apply       sync.Mutex
	mu          sync.Mutex
	ports       map[int]*port
	count       int
	wg          sync.WaitGroup
	closed      bool
	lastWarning time.Time
}

func New(host string, d Dial, total, per int) *Engine {
	return &Engine{host: host, dial: d, total: total, per: per, ports: make(map[int]*port)}
}

var ErrPort = errors.New("PORT_IN_USE")
var ErrDisk = errors.New("STATE_WRITE_FAILED")

// 运行期先准备全部新监听再持久化。冷启动允许缺端口，后续按同一版本局部修复。
func (e *Engine) Apply(routes []protocol.Route, cold bool, persist func() error) ([]int, error) {
	e.apply.Lock()
	defer e.apply.Unlock()
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return nil, net.ErrClosed
	}
	old := e.ports
	next := make(map[int]*port)
	seen := map[int]bool{}
	for _, r := range routes {
		if r.Listen < 1 || r.Listen > 65535 || seen[r.Listen] || net.ParseIP(e.host) == nil {
			e.mu.Unlock()
			return nil, errors.New("invalid listener")
		}
		seen[r.Listen] = true
		if p := old[r.Listen]; p != nil && p.listener != nil {
			next[r.Listen] = p
		}
	}
	e.mu.Unlock()
	var staged []*port
	var missing []int
	rollback := func() {
		for _, p := range staged {
			p.listener.Close()
		}
	}
	for _, r := range routes {
		if next[r.Listen] != nil {
			continue
		}
		l, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.ParseIP(e.host), Port: r.Listen})
		if err != nil {
			if cold {
				missing = append(missing, r.Listen)
				continue
			}
			rollback()
			return nil, errors.Join(ErrPort, err)
		}
		p := &port{l, r, map[*session]bool{}}
		next[r.Listen] = p
		staged = append(staged, p)
	}
	if persist != nil {
		if err := persist(); err != nil {
			rollback()
			return nil, errors.Join(ErrDisk, err)
		}
	}
	var drop []*session
	var retired []*net.TCPListener
	// 和接收登记共用同一临界区，强制切换只捕获提交点之前的会话。
	e.mu.Lock()
	for n, p := range old {
		if p != next[n] {
			if p.listener != nil {
				retired = append(retired, p.listener)
			}
			for s := range p.live {
				drop = append(drop, s)
			}
		}
	}
	for _, r := range routes {
		p := next[r.Listen]
		if p == nil {
			continue
		}
		if p.route.Rule != r.Rule || p.route.Epoch != r.Epoch {
			for s := range p.live {
				drop = append(drop, s)
			}
		}
		p.route = r
	}
	e.ports = next
	for _, s := range drop {
		s.cancel()
	}
	e.mu.Unlock()
	for _, l := range retired {
		l.Close()
	}
	for _, p := range staged {
		e.wg.Add(1)
		go e.accept(p, p.listener, p.route.Listen)
	}
	for _, s := range drop {
		e.closePair(s)
	}
	return missing, nil
}

// 程序运行期间允许按固定映射增加精确监听；本机落地和测速都不能再拨回这些端口。
func (e *Engine) Listening(n int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.ports[n] != nil
}
func (e *Engine) Issues(routes []protocol.Route) []int {
	e.mu.Lock()
	defer e.mu.Unlock()
	issues := []int{}
	for _, r := range routes {
		if p := e.ports[r.Listen]; p == nil || p.listener == nil || p.route != r {
			issues = append(issues, r.Listen)
		}
	}
	return issues
}
func (e *Engine) accept(p *port, l *net.TCPListener, n int) {
	defer e.wg.Done()
	for {
		c, err := l.AcceptTCP()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if errors.Is(err, syscall.ECONNABORTED) {
				continue
			}
			if errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) || errors.Is(err, syscall.ENOBUFS) || errors.Is(err, syscall.ENOMEM) {
				log.Printf("accept resource pressure port=%d: %v", n, err)
				time.Sleep(time.Second)
				continue
			}
			log.Printf("accept failed port=%d: %v", n, err)
			e.apply.Lock()
			e.mu.Lock()
			if e.ports[n] == p {
				p.listener = nil
			}
			e.mu.Unlock()
			l.Close()
			e.apply.Unlock()
			return
		}
		e.mu.Lock()
		if e.closed || e.ports[n] != p || e.count >= e.total || len(p.live) >= e.per {
			e.mu.Unlock()
			c.Close()
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		s := &session{ctx: ctx, cancel: cancel, in: c}
		p.live[s] = true
		e.count++
		r := p.route
		e.wg.Add(1)
		e.mu.Unlock()
		go e.run(p, s, r)
	}
}
func (e *Engine) closePair(s *session) {
	s.cancel()
	s.in.Close()
	e.mu.Lock()
	out := s.out
	e.mu.Unlock()
	if out != nil {
		out.Close()
	}
}
func (e *Engine) run(p *port, s *session, r protocol.Route) {
	defer e.wg.Done()
	defer func() { e.closePair(s); e.mu.Lock(); delete(p.live, s); e.count--; e.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	out, err := e.dial(ctx, r.Target)
	cancel()
	if err != nil {
		e.mu.Lock()
		warn := s.ctx.Err() == nil && time.Since(e.lastWarning) > 10*time.Second
		if warn {
			e.lastWarning = time.Now()
		}
		e.mu.Unlock()
		if warn {
			log.Printf("dial failed rule=%s target=%s error=%T", r.Rule, r.ID, err)
		}
		return
	}
	e.mu.Lock()
	s.out = out
	expired := s.ctx.Err() != nil
	e.mu.Unlock()
	if expired {
		return
	}
	// 保留 TCPConn 类型以允许 Linux 标准库走 splice。单侧 EOF 后继续接收反向数据。
	done := make(chan error, 1)
	copySide := func(dst, src *net.TCPConn) error {
		_, err := io.Copy(dst, src)
		if err == nil {
			err = dst.CloseWrite()
		}
		if err != nil {
			e.closePair(s)
		} else {
			src.SetDeadline(time.Now().Add(30 * time.Minute))
			dst.SetDeadline(time.Now().Add(30 * time.Minute))
		}
		return err
	}
	go func() { done <- copySide(out, s.in) }()
	copySide(s.in, out)
	<-done
}
func (e *Engine) Stop(grace time.Duration) {
	e.apply.Lock()
	e.mu.Lock()
	e.closed = true
	ports := e.ports
	e.ports = nil
	e.mu.Unlock()
	for _, p := range ports {
		if p.listener != nil {
			p.listener.Close()
		}
	}
	e.apply.Unlock()
	done := make(chan struct{})
	go func() { e.wg.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-time.After(grace):
	}
	var drop []*session
	e.mu.Lock()
	for _, p := range ports {
		for s := range p.live {
			drop = append(drop, s)
		}
	}
	e.mu.Unlock()
	for _, s := range drop {
		e.closePair(s)
	}
	<-done
}
