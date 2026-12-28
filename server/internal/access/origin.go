package access

import (
	"net/http"
	"strings"
)

// OriginChecker rejects cross-origin browser requests on unsafe HTTP methods and WebSocket upgrades (§6.1).
type OriginChecker struct {
	allowed map[string]struct{}
}

// NewOriginChecker creates an OriginChecker for the configured allowed origins.
func NewOriginChecker(origins []string) *OriginChecker {
	m := make(map[string]struct{}, len(origins))
	for _, o := range origins {
		normalized := strings.TrimRight(strings.ToLower(strings.TrimSpace(o)), "/")
		if normalized != "" {
			m[normalized] = struct{}{}
		}
	}
	return &OriginChecker{allowed: m}
}

// Allowed reports whether an Origin header value is allowed for request r.
// Empty Origin is permitted only for non-browser clients when not a WebSocket upgrade.
func (c *OriginChecker) Allowed(r *http.Request) bool {
	origin := strings.TrimRight(strings.ToLower(strings.TrimSpace(r.Header.Get("Origin"))), "/")
	isWS := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")

	if origin == "" {
		// Non-browser API clients (curl, server tests, operator CLI) don't send Origin.
		return !isWS || len(c.allowed) == 0
	}

	// Same-origin match against request Host.
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	sameOrigin := strings.ToLower(scheme + "://" + r.Host)
	if origin == sameOrigin {
		return true
	}

	if c == nil || len(c.allowed) == 0 {
		return false
	}
	_, ok := c.allowed[origin]
	return ok
}

// Middleware enforces Origin checks on state-changing HTTP methods and WebSocket upgrades.
func (c *OriginChecker) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isWS := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
		unsafe := r.Method == http.MethodPost || r.Method == http.MethodPut ||
			r.Method == http.MethodPatch || r.Method == http.MethodDelete
		if unsafe || isWS {
			if !c.Allowed(r) {
				writeError(w, http.StatusForbidden, "invalid_origin", "Cross-origin request rejected.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
