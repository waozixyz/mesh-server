package main

type RateWindow struct {
	ResetAt Time
	Count   int
}

type RateLimiter struct {
	Mu      Mutex
	Windows map[string]RateWindow
}

func rateLimitPrune(limiter *RateLimiter, now Time) {
	var value_0 = limiter.Windows
	var value_1 = make([]string, 0, len(value_0))
	for value_2 := range value_0 {
		value_1 = append(value_1, value_2)
	}
	keys := value_1
	for _, key := range keys {
		item := limiter.Windows[key]
		if timeAfter(now, item.ResetAt) {
			delete(limiter.Windows,
				key,
			)
		}
	}
}

func rateLimitRecord(limiter *RateLimiter, key string, limit int, window Duration, now Time) bool {
	syncLock(&limiter.Mu)
	item := limiter.Windows[key]
	if timeAfter(now, item.ResetAt) {
		item.ResetAt = timeAdd(now, window)
		item.Count = 0
	}
	item.Count++
	var value_7 = &limiter.Windows
	value_8 := key
	var value_9 = item
	if (*value_7) == nil {
		(*value_7) = make(map[string]RateWindow)
	}
	(*value_7)[value_8] = value_9
	if int64(len(limiter.Windows)) >
		8192 {
		rateLimitPrune(limiter, now)
	}
	cleanup_return_0 := item.Count <= limit
	syncUnlock(&limiter.Mu)
	return cleanup_return_0
}

func rateLimitNew() *RateLimiter {
	limiter := new(RateLimiter)
	var value_0 = &limiter.Windows
	if (*value_0) == nil {
		(*value_0) = make(map[string]RateWindow)
	}
	return limiter
}

func rateLimitAllow(limiter *RateLimiter, key string, limit int, window Duration) bool {
	if key == "" || limit <= 0 || int64(window) <= 0 {
		return true
	}
	return rateLimitRecord(limiter, key, limit, window, timeNow())
}
