package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateBuckets(t *testing.T) {
	var limits requestLimits
	now := time.Now()
	key := rateKey{"ip", "login"}
	for range 30 {
		if limits.wait(key, 30, now) != 0 {
			t.Fatal("unexpected throttle")
		}
	}
	if limits.wait(key, 30, now) != 2 || limits.wait(key, 30, now.Add(2*time.Second)) != 0 {
		t.Fatal("bad refill")
	}
	limits.wait(rateKey{"ip", "upload"}, 180, now.Add(2*time.Minute))
	if len(limits.buckets) != 1 {
		t.Fatal("stale buckets")
	}
}
func TestLoginThrottleAndProxy(t *testing.T) {
	s := albumServer(t)
	for i := 0; i <= 30; i++ {
		r := httptest.NewRequest("GET", "/login", nil)
		r.Header.Set("X-Forwarded-For", "203.0.113.1")
		r.Header.Set("X-Kinframe-Client-IP", "203.0.113.2")
		l := requestLimits{trustCaddy: true}
		if l.client(r) != "203.0.113.2" {
			t.Fatal("proxy address ignored")
		}
		l.trustCaddy = false
		if l.client(r) != "192.0.2.1" {
			t.Fatal("unexpected header trust")
		}
		w := httptest.NewRecorder()
		s.http.Handler.ServeHTTP(w, r)
		if i == 30 && (w.Code != 429 || w.Header().Get("Retry-After") == "") {
			t.Fatal(w.Code)
		}
	}
	if w := albumRequest(s, "GET", "/api/v1/me", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
}
