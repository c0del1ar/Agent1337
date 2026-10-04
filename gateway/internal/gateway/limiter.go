package gateway

// Limiter — fixed-window per key, in-memory (authoritative; GATEWAY-PLAN
// §6). rpmLimit per key menimpa default global.

import (
	"sync"
	"time"
)

type window struct {
	start time.Time
	count int
}

type Limiter struct {
	mu      sync.Mutex
	defRPM  int
	windows map[string]*window
}

func NewLimiter(defRPM int) *Limiter {
	return &Limiter{defRPM: defRPM, windows: map[string]*window{}}
}

// Allow mencatat 1 request; false berarti over limit (→ 429).
func (l *Limiter) Allow(keyID string, rpmLimit *int) bool {
	limit := l.defRPM
	if rpmLimit != nil && *rpmLimit > 0 {
		limit = *rpmLimit
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	w := l.windows[keyID]
	if w == nil || now.Sub(w.start) >= time.Minute {
		// Window baru. Prune kasar: map kecil (≤ jumlah key aktif), hapus
		// entri usang saat melewati 4× ukuran.
		if len(l.windows) > 4096 {
			for k, v := range l.windows {
				if now.Sub(v.start) >= time.Minute {
					delete(l.windows, k)
				}
			}
		}
		l.windows[keyID] = &window{start: now, count: 1}
		return true
	}
	if w.count >= limit {
		return false
	}
	w.count++
	return true
}
