package middleware

import (
	"net/http"

	"github.com/piresc/gokit/ratelimit"
	"github.com/piresc/gokit/response"
)

// RateLimiter returns a net/http middleware that enforces per-client-IP rate
// limiting. The store is created lazily on first call and reused across requests.
// The client IP is resolved using cfg.TrustedProxies (nil means the defaults, a
// non-nil empty slice trusts no proxy) and, when cfg.CloudflareProxies is set,
// Cloudflare's CF-Connecting-IP (see CloudflareClientIP).
func (m *Middleware) RateLimiter(cfg RateLimitConfig) func(http.Handler) http.Handler {
	m.mu.Lock()
	if m.rateStore == nil {
		m.rateStore = ratelimit.NewStore(cfg)
	}
	store := m.rateStore
	m.mu.Unlock()

	trusted := cfg.TrustedProxies
	if trusted == nil {
		trusted = ratelimit.DefaultTrustedProxies()
	}

	cloudflare := cfg.CloudflareProxies

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !store.Allow(CloudflareClientIP(r, trusted, cloudflare)) {
				response.Error(w, http.StatusTooManyRequests, response.CodeRateLimited, "Rate limit exceeded")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
