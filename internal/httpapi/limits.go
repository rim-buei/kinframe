package httpapi

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

type rateKey struct{ client, group string }
type bucket struct {
	tokens  float64
	updated time.Time
}

// One app process owns the buckets. Forget idle clients and cap memory even
// when a large number of unrelated addresses arrive in a short interval.
type requestLimits struct {
	mu         sync.Mutex
	buckets    map[rateKey]bucket
	sweep      time.Time
	trustCaddy bool
}

func (l *requestLimits) client(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if l.trustCaddy {
		if addr, err := netip.ParseAddr(r.Header.Get("X-Kinframe-Client-IP")); err == nil {
			return addr.Unmap().String()
		}
	}
	return host
}

func (l *requestLimits) wait(key rateKey, perMinute int, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !now.Before(l.sweep) {
		for k, b := range l.buckets {
			if now.Sub(b.updated) >= time.Minute {
				delete(l.buckets, k)
			}
		}
		l.sweep = now.Add(30 * time.Second)
	}
	b, ok := l.buckets[key]
	capacity := float64(perMinute)
	if !ok {
		if len(l.buckets) >= 16384 {
			return 30
		}
		b = bucket{capacity, now}
		if l.buckets == nil {
			l.buckets = make(map[rateKey]bucket)
		}
	}
	b.tokens = min(capacity, b.tokens+now.Sub(b.updated).Minutes()*capacity)
	b.updated = now
	wait := 0
	if b.tokens >= 1 {
		b.tokens--
	} else {
		wait = max(1, int(math.Ceil((1-b.tokens)*60/capacity)))
	}
	l.buckets[key] = b
	return wait
}

func rateGroup(r *http.Request) (string, int) {
	path := r.URL.Path
	switch {
	case path == "/healthz" || strings.HasPrefix(path, "/themes/"):
		return "", 0
	case path == "/login" || strings.HasPrefix(path, "/auth/"):
		return "login", 30
	case strings.HasPrefix(path, "/invite/") || strings.Contains(path, "/invites"):
		return "invite", 30
	case r.Method == "PUT" && strings.Contains(path, "/media/chunks/"):
		return "chunks", 600
	case r.Method == "POST" && (strings.HasSuffix(path, "/upload") || strings.HasSuffix(path, "/media")):
		return "upload", 180
	case strings.HasSuffix(path, "/compatible"):
		return "transcode", 12
	case strings.HasSuffix(path, "/file"):
		return "files", 1200
	default:
		return "requests", 600
	}
}

func (l *requestLimits) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		group, rate := rateGroup(r)
		if rate > 0 {
			if seconds := l.wait(rateKey{l.client(r), group}, rate, time.Now()); seconds > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(seconds))
				const message = "Too many requests. Please retry shortly."
				if strings.HasPrefix(r.URL.Path, "/api/v1/") {
					writeJSON(w, 429, map[string]string{"error": message})
				} else {
					http.Error(w, message, 429)
				}
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
