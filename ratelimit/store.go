package ratelimit

import (
	"fmt"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Config holds rate limiter configuration.
type Config struct {
	RequestsPerSecond int
	BurstSize         int
	CleanupInterval   time.Duration
	// TrustedProxies lists the proxy networks whose forwarding headers are
	// honoured when resolving the client IP. nil means DefaultTrustedProxies();
	// a non-nil empty slice means trust no proxy.
	TrustedProxies []netip.Prefix
	// CloudflareProxies lists Cloudflare's edge networks. When set, a request
	// whose resolved client address is a Cloudflare edge, reached through a
	// trusted proxy, is keyed by its CF-Connecting-IP instead. Empty turns
	// this off.
	CloudflareProxies []netip.Prefix
}

// DefaultConfig returns sane defaults: 100 req/s, burst 200, cleanup every 5m,
// and the private/loopback ranges as trusted proxies.
func DefaultConfig() Config {
	return Config{
		RequestsPerSecond: 100,
		BurstSize:         200,
		CleanupInterval:   5 * time.Minute,
		TrustedProxies:    DefaultTrustedProxies(),
	}
}

// DefaultTrustedProxies returns the loopback and private address ranges.
func DefaultTrustedProxies() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("::1/128"),
		netip.MustParsePrefix("fc00::/7"),
	}
}

// ParseTrustedProxies parses CIDR strings. nil or empty input yields
// DefaultTrustedProxies(); exactly ["none"] yields a non-nil empty slice
// (trust no proxy).
func ParseTrustedProxies(cidrs []string) ([]netip.Prefix, error) {
	if len(cidrs) == 0 {
		return DefaultTrustedProxies(), nil
	}
	if len(cidrs) == 1 && cidrs[0] == "none" {
		return []netip.Prefix{}, nil
	}
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", c, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// ParseCloudflareProxies parses Cloudflare edge CIDRs. nil or empty input
// yields nil (Cloudflare support off).
func ParseCloudflareProxies(cidrs []string) ([]netip.Prefix, error) {
	if len(cidrs) == 0 {
		return nil, nil
	}
	out := make([]netip.Prefix, 0, len(cidrs))
	for _, c := range cidrs {
		p, err := netip.ParsePrefix(c)
		if err != nil {
			return nil, fmt.Errorf("invalid Cloudflare proxy CIDR %q: %w", c, err)
		}
		out = append(out, p)
	}
	return out, nil
}

type entry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// Store is a thread-safe in-memory per-key token-bucket rate limiter store.
type Store struct {
	mu       sync.Mutex
	limiters map[string]*entry
	cfg      Config
	stopCh   chan struct{}
}

// NewStore creates a Store and starts the background cleanup goroutine when
// cfg.CleanupInterval > 0.
func NewStore(cfg Config) *Store {
	s := &Store{
		limiters: make(map[string]*entry),
		cfg:      cfg,
		stopCh:   make(chan struct{}),
	}
	if cfg.CleanupInterval > 0 {
		go s.cleanup(cfg.CleanupInterval)
	}
	return s
}

// Allow returns true if the key is within the rate limit.
func (s *Store) Allow(key string) bool {
	s.mu.Lock()
	e, exists := s.limiters[key]
	if !exists {
		e = &entry{
			limiter:  rate.NewLimiter(rate.Limit(s.cfg.RequestsPerSecond), s.cfg.BurstSize),
			lastSeen: time.Now(),
		}
		s.limiters[key] = e
	} else {
		e.lastSeen = time.Now()
	}
	s.mu.Unlock()
	return e.limiter.Allow()
}

// Stop halts the background cleanup goroutine.
func (s *Store) Stop() {
	close(s.stopCh)
}

func (s *Store) cleanup(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.mu.Lock()
			now := time.Now()
			for key, e := range s.limiters {
				if now.Sub(e.lastSeen) > 2*interval {
					delete(s.limiters, key)
				}
			}
			s.mu.Unlock()
		case <-s.stopCh:
			return
		}
	}
}
