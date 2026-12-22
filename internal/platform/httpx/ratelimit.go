package httpx

import (
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const sweepEvery = time.Minute

type ipLimiter struct {
	mu       sync.Mutex
	every    time.Duration
	burst    int
	limiters map[string]*rate.Limiter
	swept    time.Time
}

func (l *ipLimiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.swept) >= sweepEvery {
		for key, limiter := range l.limiters {
			if limiter.TokensAt(now) >= float64(l.burst) {
				delete(l.limiters, key)
			}
		}
		l.swept = now
	}
	key := network(ip)
	limiter, known := l.limiters[key]
	if !known {
		limiter = rate.NewLimiter(rate.Every(l.every), l.burst)
		l.limiters[key] = limiter
	}
	return limiter.AllowN(now, 1)
}

func network(ip string) string {
	address, err := netip.ParseAddr(ip)
	if err != nil || address.Unmap().Is4() {
		return ip
	}
	prefix, err := address.Prefix(64)
	if err != nil {
		return ip
	}
	return prefix.String()
}

func LimitByIP(every time.Duration, burst int) gin.HandlerFunc {
	limiter := &ipLimiter{every: every, burst: burst, limiters: map[string]*rate.Limiter{}}
	retryAfter := strconv.Itoa(max(1, int(every.Seconds())))
	return func(c *gin.Context) {
		if !limiter.allow(c.ClientIP(), time.Now()) {
			c.Header("Retry-After", retryAfter)
			Abort(c, http.StatusTooManyRequests, TypeBlank, "")
		}
	}
}
