package httpx

import (
	"testing"
	"time"

	"golang.org/x/time/rate"
)

func TestIPLimiter(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	limiter := &ipLimiter{every: time.Second, burst: 2, limiters: map[string]*rate.Limiter{}}
	expect := func(ip string, at time.Time, want bool) {
		t.Helper()
		if limiter.allow(ip, at) != want {
			t.Errorf("allow(%s) at %s = %v, want %v", ip, at.Format(time.TimeOnly), !want, want)
		}
	}

	expect("192.0.2.1", now, true)
	expect("192.0.2.1", now, true)
	expect("192.0.2.1", now, false)
	expect("192.0.2.2", now, true)
	expect("192.0.2.1", now.Add(time.Second), true)

	expect("2001:db8::1", now, true)
	expect("2001:db8::2", now, true)
	expect("2001:db8::3", now, false)
	expect("2001:db8:0:1::1", now, true)

	expect("192.0.2.9", now.Add(2*sweepEvery), true)
	if len(limiter.limiters) != 1 {
		t.Errorf("kept %d limiters after everyone else went quiet, want 1", len(limiter.limiters))
	}
}
