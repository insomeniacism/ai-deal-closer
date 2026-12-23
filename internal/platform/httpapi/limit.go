package httpapi

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Limiter membatasi jumlah kejadian per kunci dalam satu jendela waktu, di
// memori satu proses.
type Limiter struct {
	Max    int
	Window time.Duration

	mu     sync.Mutex
	starts time.Time
	counts map[string]int
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := time.Now(); l.counts == nil || now.Sub(l.starts) >= l.Window {
		l.starts, l.counts = now, map[string]int{} // jendela bersama, jadi memori ikut dilepas
	}
	if l.counts[key] >= l.Max {
		return false
	}
	l.counts[key]++
	return true
}

// ClientIP mengembalikan alamat klien. Header X-Forwarded-For hanya dipercaya
// bila server memang di belakang proxy; entri terakhir ditulis proxy itu.
func ClientIP(trustProxy bool) func(*http.Request) string {
	return func(r *http.Request) string {
		if hops := r.Header.Values("X-Forwarded-For"); trustProxy && len(hops) > 0 {
			last := hops[len(hops)-1]
			return strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		return host
	}
}
