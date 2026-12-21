package httpapi

import("testing";"time")
func TestRateLimiterWindowAndCapacity(t *testing.T){now:=time.Unix(100,0);l:=NewRateLimiter(2);if !l.allow("a",2,time.Minute,now)||!l.allow("a",2,time.Minute,now.Add(time.Second)){t.Fatal("first two requests should pass")};if l.allow("a",2,time.Minute,now.Add(2*time.Second)){t.Fatal("third request should be blocked")};if !l.allow("a",2,time.Minute,now.Add(time.Minute)){t.Fatal("expired window should reset")};if !l.allow("b",1,time.Minute,now.Add(time.Minute)){t.Fatal("second key should pass")};if l.allow("c",1,time.Minute,now.Add(time.Minute)){t.Fatal("full limiter must fail closed")};if !l.allow("c",1,time.Minute,now.Add(2*time.Minute)){t.Fatal("expired entries should be reclaimed")}}
