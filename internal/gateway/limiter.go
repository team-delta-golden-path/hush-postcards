package gateway

import (
	"sync"
	"time"
)

// limiter allows so many things a minute for each name.
type limiter struct {
	limit int
	mu    sync.Mutex
	since time.Time
	count map[string]int
}

func newLimiter(limit int) *limiter { return &limiter{limit: limit, count: map[string]int{}} }

func (l *limiter) allow(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.since) > time.Minute {
		l.since = time.Now()
		clear(l.count)
	}
	l.count[name]++
	return l.count[name] <= l.limit
}
