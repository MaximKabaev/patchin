package relay

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// limiter counts wrong codes per address, so codes cannot be guessed.
type limiter struct {
	mu   sync.Mutex
	max  int
	per  time.Duration
	seen map[string]*window
}

type window struct {
	start time.Time
	n     int
}

func newLimiter(max int, per time.Duration) *limiter {
	return &limiter{max: max, per: per, seen: map[string]*window{}}
}

func (l *limiter) ok(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.seen[ip]
	return w == nil || time.Since(w.start) > l.per || w.n < l.max
}

func (l *limiter) miss(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.seen[ip]
	if w == nil || time.Since(w.start) > l.per {
		w = &window{start: time.Now()}
		l.seen[ip] = w
	}
	w.n++
}

func (l *limiter) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ip, w := range l.seen {
		if now.Sub(w.start) > l.per {
			delete(l.seen, ip)
		}
	}
}

// clientIP trusts X-Client-IP, which the reverse proxy in front always
// overwrites. The public port must not be reachable any other way.
func clientIP(req *http.Request) string {
	if ip := net.ParseIP(req.Header.Get("X-Client-IP")); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
		return ip.Mask(net.CIDRMask(64, 128)).String()
	}
	host, _, _ := net.SplitHostPort(req.RemoteAddr)
	return host
}
