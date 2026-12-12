package transport

import (
	"sync"
	"time"
)

type RateWindow struct {
	ResetAt time.Time
	Count   int
}

type RateLimiter struct {
	Mu      sync.Mutex
	Windows map[string]RateWindow
}

func rateLimitPrune(limiter *RateLimiter, now time.Time) {
	keys := make([]string, 0, len(limiter.Windows))
	for key := range limiter.Windows {
		keys = append(keys, key)
	}
	for _, key := range keys {
		item := limiter.Windows[key]
		if now.After(item.ResetAt) {
			delete(limiter.Windows,
				key,
			)
		}
	}
}

func rateLimitRecord(limiter *RateLimiter, key string, limit int, window time.Duration, now time.Time) bool {
	limiter.Mu.Lock()
	defer limiter.Mu.Unlock()
	item := limiter.Windows[key]
	if now.After(item.ResetAt) {
		item.ResetAt = now.Add(window)
		item.Count = 0
	}
	item.Count++
	if limiter.Windows == nil {
		limiter.Windows = make(map[string]RateWindow)
	}
	limiter.Windows[key] = item
	if int64(len(limiter.Windows)) >
		8192 {
		rateLimitPrune(limiter, now)
	}
	return item.Count <= limit
}

func NewRateLimiter() *RateLimiter {
	limiter := new(RateLimiter)
	if limiter.Windows == nil {
		limiter.Windows = make(map[string]RateWindow)
	}
	return limiter
}

func RateLimitAllow(limiter *RateLimiter, key string, limit int, window time.Duration) bool {
	if key == "" || limit <= 0 || int64(window) <= 0 {
		return true
	}
	return rateLimitRecord(limiter, key, limit, window, time.Now())
}
