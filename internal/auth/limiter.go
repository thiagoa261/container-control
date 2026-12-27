package auth

import (
	"sync"
	"time"
)

type Limiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu       sync.Mutex
	attempts map[string][]time.Time
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, now: time.Now, attempts: map[string][]time.Time{}}
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	for k, times := range l.attempts {
		for len(times) > 0 && now.Sub(times[0]) >= l.window {
			times = times[1:]
		}

		if len(times) == 0 {
			delete(l.attempts, k)
		} else {
			l.attempts[k] = times
		}
	}

	if len(l.attempts[key]) >= l.max {
		return false
	}

	l.attempts[key] = append(l.attempts[key], now)
	return true
}
