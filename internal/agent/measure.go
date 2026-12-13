package agent

import (
	"astral/internal/protocol"
	"context"
	"errors"
	"log"
	"net"
	"net/netip"
	"slices"
	"sync"
	"syscall"
	"time"
)

func (a *Agent) probe(ctx context.Context, t protocol.Target, offset time.Duration) protocol.Sample {
	s := protocol.Sample{UID: t.UID, Rev: t.Rev, At: time.Now().Add(offset).UnixMilli(), Status: "blocked"}
	if !t.Approved(a.key) {
		return s
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := a.resolve(ctx, t)
	if err != nil {
		if !errors.Is(err, denied) {
			s.Status = "dns_error"
		}
		return s
	}
	slices.SortFunc(ips, netip.Addr.Compare)
	start := time.Now()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", protocol.Address(ips[0].String(), t.Port))
	us := time.Since(start).Microseconds()
	switch {
	case err == nil:
		c.Close()
		s.Status = "ok"
		s.Delay = &us
	case errors.Is(err, context.DeadlineExceeded):
		s.Status = "timeout"
	case errors.Is(err, syscall.ECONNREFUSED):
		s.Status = "refused"
	case errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH):
		s.Status = "unreachable"
	default:
		s.Status = "local_error"
	}
	return s
}

const roundBudget = 50 * time.Second

// 同步间隔加抖动会跨过原先的 5 秒窗口。每分钟只启动一轮，并为整轮留足时间。
func periodicDue(at, lastMinute int64) bool {
	return at/60000 > lastMinute && at%60000 < (time.Minute-roundBudget).Milliseconds()
}

func (a *Agent) measure(ctx context.Context, updates <-chan protocol.Reply) {
	var catalog protocol.Catalog
	var lastJob string
	var minute int64
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-updates:
			offset := time.Until(time.UnixMilli(r.Time))
			if offset.Abs() > 30*time.Second {
				log.Print("clock skew exceeds 30s, measurement paused")
				continue
			}
			if !r.Measure || offset.Abs() > 15*time.Second {
				continue
			}
			if catalog.Targets == nil || catalog.Rev != r.Catalog {
				var next protocol.Catalog
				if e := a.request(ctx, "targets", nil, &next); e != nil {
					log.Print(e)
					continue
				}
				if next.Rev != r.Catalog {
					continue
				}
				catalog = next
			}
			at := time.Now().Add(offset).UnixMilli()
			m := at / 60000
			job := ""
			if r.Job != "" && r.Job != lastJob {
				job = r.Job
				lastJob = job
			} else if periodicDue(at, minute) {
				minute = m
			} else {
				continue
			}
			b := protocol.Batch{Binding: a.Binding, Catalog: r.Catalog, Minute: m, Job: job, Items: []protocol.Sample{}}
			round, cancel := context.WithTimeout(ctx, roundBudget)
			var mu sync.Mutex
			var wg sync.WaitGroup
			slots := make(chan struct{}, 4)
			for _, t := range catalog.Targets {
				slots <- struct{}{}
				select {
				case recent := <-updates:
					if !recent.Measure || recent.Catalog != r.Catalog {
						cancel()
					} else {
						r.Time = recent.Time
					}
				default:
				}
				if time.Now().Add(offset).UnixMilli()-r.Time > 15000 {
					cancel()
				}
				if round.Err() != nil {
					<-slots
					break
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer func() { <-slots }()
					s := a.probe(round, t, offset)
					if round.Err() == nil {
						mu.Lock()
						b.Items = append(b.Items, s)
						mu.Unlock()
					}
				}()
			}
			wg.Wait()
			aborted := round.Err() == context.Canceled
			cancel()
			if aborted {
				continue
			}
			for i := 0; i < 2; i++ {
				if e := a.request(ctx, "samples", b, nil); e != nil {
					log.Print(e)
				} else {
					break
				}
			}
		}
	}
}
