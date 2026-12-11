package middleware

import (
	"net/http"
	"net/netip"
	"strings"
)

func normalize(a netip.Addr) netip.Addr {
	return a.Unmap().WithZone("")
}

func isTrusted(a netip.Addr, trusted []netip.Prefix) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func parseAddr(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil {
		return netip.Addr{}, false
	}
	return normalize(a), true
}

// ClientIP resolves the client address of r. Forwarding headers are honoured
// only when the direct peer is inside one of the trusted prefixes; the
// X-Forwarded-For chain is then walked right to left and the first address not
// belonging to a trusted proxy is returned. The result is the canonical string
// form of the address. If RemoteAddr cannot be parsed it is returned unchanged.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	remote, ok := peerAddr(r)
	if !ok {
		return r.RemoteAddr
	}
	if !isTrusted(remote, trusted) {
		return remote.String()
	}

	if lines := r.Header.Values("X-Forwarded-For"); len(lines) > 0 {
		entries := strings.Split(strings.Join(lines, ","), ",")
		prev := remote
		for i := len(entries) - 1; i >= 0; i-- {
			a, ok := parseAddr(entries[i])
			if !ok {
				return prev.String()
			}
			if !isTrusted(a, trusted) {
				return a.String()
			}
			prev = a
		}
		return prev.String()
	}

	if a, ok := parseAddr(r.Header.Get("X-Real-IP")); ok {
		return a.String()
	}
	return remote.String()
}

// cfConnectingIP is the header in which Cloudflare passes the visitor's
// address. Cloudflare overwrites any value the visitor sends.
const cfConnectingIP = "CF-Connecting-IP"

// CloudflareClientIP is ClientIP for a service behind Cloudflare. It resolves
// the address with ClientIP over trusted first. When the direct peer is a
// trusted proxy and that address is a Cloudflare edge (inside one of the
// cloudflare prefixes), the request's single CF-Connecting-IP value is the
// visitor and is returned instead. A missing, repeated or unparseable header
// keeps the ClientIP result. With no cloudflare prefixes this is ClientIP.
//
// List Cloudflare's published ranges (https://www.cloudflare.com/ips/) in
// cloudflare, not in trusted: trusting them as proxies would make every
// X-Forwarded-For entry Cloudflare passes on look like a hop.
func CloudflareClientIP(r *http.Request, trusted, cloudflare []netip.Prefix) string {
	resolved := ClientIP(r, trusted)
	if len(cloudflare) == 0 {
		return resolved
	}
	peer, ok := peerAddr(r)
	if !ok || !isTrusted(peer, trusted) {
		return resolved
	}
	edge, ok := parseAddr(resolved)
	if !ok || !isTrusted(edge, cloudflare) {
		return resolved
	}
	values := r.Header.Values(cfConnectingIP)
	if len(values) != 1 {
		return resolved
	}
	visitor, err := netip.ParseAddr(strings.TrimSpace(values[0]))
	if err != nil || visitor.Zone() != "" {
		return resolved
	}
	return visitor.Unmap().String()
}

// peerAddr returns the normalised address of the direct peer.
func peerAddr(r *http.Request) (netip.Addr, bool) {
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return normalize(ap.Addr()), true
	}
	return parseAddr(r.RemoteAddr)
}
