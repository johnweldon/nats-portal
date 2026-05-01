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
// methods other than GET/HEAD, an Origin header that doesn't match the
// bound listen address (or is absent on a same-origin browser) is
// rejected. This is the loopback-specific equivalent of CORS deny.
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

// noCORS removes any inherited Access-Control-Allow-* headers and never
// sets them. Defense in depth: even if a future handler accidentally
// emits one, this middleware strips it before the response goes out.
func noCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := &corsStripper{ResponseWriter: w}
		next.ServeHTTP(ww, r)
	})
}

type corsStripper struct {
	http.ResponseWriter
}

func (w *corsStripper) WriteHeader(status int) {
	h := w.Header()
	for k := range h {
		if hasPrefixCI(k, "access-control-allow-") {
			delete(h, k)
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func hasPrefixCI(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != prefix[i] {
			return false
		}
	}
	return true
}
