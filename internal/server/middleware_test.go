package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// originCheck must allow POSTs that carry NO Origin header at all --
// non-browser clients (curl, scripted health checks) on loopback don't
// send Origin. A regression here would silently 403 every CLI POST.
// Pins the CLAUDE.md invariant + the C2b doc commitment.
func TestOriginCheck_AllowsNoOriginPost(t *testing.T) {
	mw := originCheck("127.0.0.1:8080")
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	h := mw(next)

	r := httptest.NewRequest(http.MethodPost, "/_/anything", strings.NewReader(""))
	// Intentionally NOT setting Origin.
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204 (no-Origin POST should pass)", w.Code)
	}
}

// originCheck must reject cross-origin POSTs that DO carry an Origin
// that doesn't match the bound listen address.
func TestOriginCheck_RejectsMismatchedOrigin(t *testing.T) {
	mw := originCheck("127.0.0.1:8080")
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	h := mw(next)

	r := httptest.NewRequest(http.MethodPost, "/_/anything", strings.NewReader(""))
	r.Header.Set("Origin", "http://evil.example")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403 (mismatched Origin should be rejected)", w.Code)
	}
}

// originCheck must accept POSTs whose Origin matches the listen address.
func TestOriginCheck_AllowsMatchingOrigin(t *testing.T) {
	mw := originCheck("127.0.0.1:8080")
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	h := mw(next)

	r := httptest.NewRequest(http.MethodPost, "/_/anything", strings.NewReader(""))
	r.Header.Set("Origin", "http://127.0.0.1:8080")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204 (matching Origin should pass)", w.Code)
	}
}

// GET / HEAD / OPTIONS must pass regardless of Origin -- only state-
// changing methods are gated.
func TestOriginCheck_AllowsSafeMethodsWithAnyOrigin(t *testing.T) {
	mw := originCheck("127.0.0.1:8080")
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := mw(next)

	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		r := httptest.NewRequest(method, "/anything", nil)
		r.Header.Set("Origin", "http://evil.example")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("%s with bad Origin got %d, want 200", method, w.Code)
		}
	}
}
