package server

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// requestTiming logs a line per request with method, path, status, and
// duration. Long-lived streams (/_/reload, /_/sse) are skipped — their
// "duration" is the browser tab's lifetime, which would just be noise.
// Every non-stream request logs at INFO regardless of duration, so an
// observer can see the request even if it was fast (the absence of a
// log line is itself a useful signal: it means the slowness is on the
// browser/network side, not server-side).
func requestTiming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/_/sse") || strings.HasPrefix(r.URL.Path, "/_/reload") {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		ww := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(ww, r)
		slog.Info(
			"request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// statusRecorder wraps a ResponseWriter to capture the response status
// for logging. Forwards http.Flusher so SSE handlers downstream still
// flush correctly.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusRecorder) WriteHeader(status int) {
	if !s.wroteHeader {
		s.status = status
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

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
			// No-Origin POSTs are allowed: non-browser clients (curl, scripted health checks) on loopback don't send Origin.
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
