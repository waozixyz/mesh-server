package main

func requestRateAllow(limiter *RateLimiter, counters *ServerMetrics, key string, limit int, window Duration) bool {
	if limiter == nil {
		return true
	}
	allowed := rateLimitAllow(limiter, key, limit, window)
	if !allowed {
		atomicAdd(&counters.RateLimitedRequests, 1)
	}
	return allowed
}
