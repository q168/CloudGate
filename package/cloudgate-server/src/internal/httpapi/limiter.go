package httpapi

import (
	"sync"
	"time"
)

type rateLimiter struct {
	mu         sync.Mutex
	entries    map[string]rateWindow
	maxEntries int
}

type rateWindow struct {
	start  time.Time
	window time.Duration
	count  int
}

func NewRateLimiter(maxEntries int) *rateLimiter {
	if maxEntries < 1 {
		maxEntries = 1
	}
	return &rateLimiter{entries: make(map[string]rateWindow), maxEntries: maxEntries}
}

// allow uses bounded process-local fixed windows and fails closed at capacity.
// Each entry retains its own window duration so unrelated limits cannot shorten it.
func (l *rateLimiter) allow(key string, limit int, window time.Duration, now time.Time) bool {
	if l == nil || key == "" || limit < 1 || window <= 0 {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, v := range l.entries {
		if !now.Before(v.start.Add(v.window)) {
			delete(l.entries, k)
		}
	}
	v, ok := l.entries[key]
	if !ok {
		if len(l.entries) >= l.maxEntries {
			return false
		}
		l.entries[key] = rateWindow{start: now, window: window, count: 1}
		return true
	}
	if !now.Before(v.start.Add(v.window)) {
		l.entries[key] = rateWindow{start: now, window: window, count: 1}
		return true
	}
	if v.count >= limit {
		return false
	}
	v.count++
	l.entries[key] = v
	return true
}
