package httpapi

import (
	"net/netip"
	"sync"
	"time"
)

// limiter counts events per key in fixed windows.
// shortcut: counts live in this process, move to shared storage when running several instances.
type limiter struct {
	mu      sync.Mutex
	windows map[string]window
	sweepAt time.Time
}

type window struct {
	count int
	ends  time.Time
}

func (l *limiter) allow(key string, limit int, per time.Duration) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.windows == nil {
		l.windows = map[string]window{}
	}
	if now.After(l.sweepAt) {
		for k, w := range l.windows {
			if now.After(w.ends) {
				delete(l.windows, k)
			}
		}
		l.sweepAt = now.Add(time.Minute)
	}
	w := l.windows[key]
	if now.After(w.ends) {
		w = window{ends: now.Add(per)}
	}
	w.count++
	l.windows[key] = w
	return w.count <= limit
}

// network groups IPv6 addresses by /64, the block a single customer controls.
func network(ip netip.Addr) string {
	if ip.Is6() {
		p, _ := ip.WithZone("").Prefix(64)
		return p.String()
	}
	return ip.String()
}
