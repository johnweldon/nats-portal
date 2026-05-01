package server

import (
	"log/slog"
	"net/http"
)

// cspMiddleware applies a strict Content-Security-Policy. style-src needs
// 'unsafe-inline' until chroma is switched to a class-only formatter (v2
// item per plan).
func cspMiddleware(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self' 'unsafe-inline'; " +
		"connect-src 'self'; " +
		"img-src 'self' data:; " +
		"frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// originCheck enforces same-origin on state-changing requests. For
// methods other than GET/HEAD/OPTIONS, an Origin header that doesn't
// match the bound listen address is rejected. Combined with the
// SameSite=Strict session cookie this is the v1 anti-CSRF posture.
func originCheck(listenAt string) func(http.Handler) http.Handler {
	expected := "http://" + listenAt
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			origin := r.Header.Get("Origin")
			if origin != "" && origin != expected {
				slog.Warn("origin rejected", "origin", origin, "expected", expected, "path", r.URL.Path)
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
