package conn

import (
	"context"
	"sync"
	"time"
)

// limiter is a sliding-window rate limiter: at most n events per window.
type limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	events []time.Time
	now    func() time.Time
}

func newLimiter(n int, window time.Duration) *limiter {
	return &limiter{n: n, window: window, now: time.Now}
}

// Wait blocks until an event is allowed or ctx is done.
func (l *limiter) Wait(ctx context.Context) error {
	for {
		l.mu.Lock()
		now := l.now()
		cut := 0
		for cut < len(l.events) && now.Sub(l.events[cut]) >= l.window {
			cut++
		}
		l.events = l.events[cut:]
		if len(l.events) < l.n {
			l.events = append(l.events, now)
			l.mu.Unlock()
			return nil
		}
		wait := l.window - now.Sub(l.events[0])
		l.mu.Unlock()

		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}
