package lookup

import (
	"context"
	"sync"
	"time"
)

const (
	defaultMinInterval = 4 * time.Second // <= 15 req/min
	defaultRetryBase   = 1 * time.Second
	defaultMaxRetries  = 2
)

type rateLimiter struct {
	mu          sync.Mutex
	minInterval time.Duration
	next        time.Time
}

func (l *rateLimiter) wait(ctx context.Context) error {
	return l.waitInterval(ctx, 0)
}

// Never hold the lock while sleeping. A concurrent 429 may extend the deadline.
func (l *rateLimiter) waitInterval(ctx context.Context, interval time.Duration) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		now := time.Now()
		delay := l.next.Sub(now)
		if delay <= 0 {
			l.next = now.Add(max(interval, l.minInterval))
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
		if err := sleepWithContext(ctx, delay); err != nil {
			return err
		}
	}
}

func (l *rateLimiter) coolDown(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if until := time.Now().Add(d); until.After(l.next) {
		l.next = until
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
