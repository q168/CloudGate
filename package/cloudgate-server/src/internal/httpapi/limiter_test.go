package httpapi

import (
	"testing"
	"time"
)

func TestRateLimiterWindowAndCapacity(t *testing.T) {
	now := time.Unix(100, 0)
	l := NewRateLimiter(2)
	if !l.allow("a", 2, time.Minute, now) || !l.allow("a", 2, time.Minute, now.Add(time.Second)) {
		t.Fatal("first two requests should pass")
	}
	if l.allow("a", 2, time.Minute, now.Add(2*time.Second)) {
		t.Fatal("third request should be blocked")
	}
	if !l.allow("a", 2, time.Minute, now.Add(time.Minute)) {
		t.Fatal("expired window should reset")
	}
	if !l.allow("b", 1, time.Minute, now.Add(time.Minute)) {
		t.Fatal("second key should pass")
	}
	if l.allow("c", 1, time.Minute, now.Add(time.Minute)) {
		t.Fatal("full limiter must fail closed")
	}
	if !l.allow("c", 1, time.Minute, now.Add(2*time.Minute)) {
		t.Fatal("expired entries should be reclaimed")
	}
}

func TestRateLimiterKeepsIndependentWindowDurations(t *testing.T) {
	limiter := NewRateLimiter(8)
	start := time.Unix(1000, 0)
	if !limiter.allow("register:ip:127.0.0.1", 5, time.Hour, start) {
		t.Fatal("first registration attempt should pass")
	}
	if !limiter.allow("login:ip:127.0.0.1", 10, 10*time.Minute, start.Add(11*time.Minute)) {
		t.Fatal("login attempt should pass")
	}
	if !limiter.allow("register:ip:127.0.0.1", 5, time.Hour, start.Add(30*time.Minute)) {
		t.Fatal("registration window must not be shortened by login window")
	}
	if got := limiter.entries["register:ip:127.0.0.1"].count; got != 2 {
		t.Fatalf("registration count = %d, want 2", got)
	}
}
