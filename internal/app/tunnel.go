package app

import (
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Enable only for an origin reachable exclusively via cloudflared.
// The map resets every 10 seconds and has a fixed upper bound.
type tunnelLimits struct {
	mu     sync.Mutex
	window int64
	hits   map[netip.Addr][4]int
}

func newTunnelLimits() *tunnelLimits { return &tunnelLimits{hits: make(map[netip.Addr][4]int)} }
func (g *tunnelLimits) allow(r *http.Request) bool {
	path := r.URL.Path
	if path == "/readyz" || path == "/healthz" {
		return true
	}
	ip, err := netip.ParseAddr(r.Header.Get("CF-Connecting-IP"))
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	if ip.Is6() {
		ip = netip.PrefixFrom(ip, 64).Masked().Addr()
	}
	bucket := 0
	switch {
	case strings.HasPrefix(path, "/auth/"):
		bucket = 1
	case path == "/api/media":
		bucket = 2
	case r.URL.Query().Has("q"):
		bucket = 3
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if epoch := time.Now().Unix() / 10; epoch != g.window {
		clear(g.hits)
		g.window = epoch
	}
	n, ok := g.hits[ip]
	if !ok && len(g.hits) >= 16384 {
		return false
	}
	n[0]++
	if bucket != 0 {
		n[bucket]++
	}
	g.hits[ip] = n
	return n[0] <= 200 && n[bucket] <= [4]int{200, 12, 6, 40}[bucket]
}
