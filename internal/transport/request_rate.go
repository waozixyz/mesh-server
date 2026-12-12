package transport

import "time"

func RequestRateAllow(limiter *RateLimiter, counters *ServerMetrics, key string, limit int, window time.Duration) bool {
	if limiter == nil {
		return true
	}
	allowed := RateLimitAllow(limiter, key, limit, window)
	if !allowed {
		counters.RateLimitedRequests.Add(1)
	}
	return allowed
}
