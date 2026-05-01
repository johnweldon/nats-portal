package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestCSPHeaderPresent(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/index.md": "# hi\n",
	})
	w := ts.do(http.MethodGet, "/", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("Content-Security-Policy header missing")
	}
	for _, want := range []string{
		"default-src 'self'",
		"script-src 'self'",
		"connect-src 'self'",
		"frame-ancestors 'none'",
	} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP missing %q: %s", want, csp)
		}
	}
}

func TestSecurityHeadersPresent(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/index.md": "# hi\n",
	})
	w := ts.do(http.MethodGet, "/", nil, true)
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := w.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
}

func TestCORSAllowOriginNeverSet(t *testing.T) {
	ts := newTestServer(t, map[string]string{"pages/index.md": "# hi"})
	w := ts.do(http.MethodGet, "/", nil, true)
	for k := range w.Header() {
		if strings.HasPrefix(strings.ToLower(k), "access-control-allow-") {
			t.Errorf("forbidden CORS header set: %s = %q", k, w.Header().Get(k))
		}
	}
}

func TestOriginCheckRejectsForeignPOST(t *testing.T) {
	ts := newTestServer(t, map[string]string{"pages/index.md": "# hi"})
	r := newRequest(t, http.MethodPost, "/_/login", strBody("anything"))
	r.Header.Set("Origin", "http://evil.example.com")
	r.Header.Set("Content-Type", "text/plain")
	w := recorder()
	ts.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("foreign-origin POST status = %d, want 403", w.Code)
	}
}

func TestOriginCheckAllowsSameOriginPOST(t *testing.T) {
	ts := newTestServer(t, nil)
	// We can't reuse the launch token (already consumed in newTestServer);
	// just verify the origin-check passes through to the login handler
	// (which then 401s on the bad token). 401, not 403, proves origin
	// check passed.
	r := newRequest(t, http.MethodPost, "/_/login", strBody("not-the-token"))
	r.Header.Set("Origin", "http://"+ts.ListenAt)
	r.Header.Set("Content-Type", "text/plain")
	w := recorder()
	ts.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("same-origin POST status = %d, want 401 (origin OK, token bad)", w.Code)
	}
}

func TestCookieRequiredOnAuthedRoutes(t *testing.T) {
	ts := newTestServer(t, map[string]string{"pages/index.md": "# hi"})
	cases := []struct {
		method, path string
	}{
		{http.MethodGet, "/"},
		{http.MethodGet, "/_/reload"},
		{http.MethodGet, "/_/sse?page=/&id=x"},
		{http.MethodGet, "/_/dl?page=/&id=x"},
		{http.MethodPost, "/_/req?page=/&id=x"},
	}
	for _, tc := range cases {
		w := ts.do(tc.method, tc.path, nil, false)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without cookie = %d, want 401", tc.method, tc.path, w.Code)
		}
	}
}

func TestLoginAndStaticAreUnauthenticated(t *testing.T) {
	ts := newTestServer(t, map[string]string{"pages/index.md": "# hi"})
	// /_/login GET reachable without cookie
	w := ts.do(http.MethodGet, "/_/login", nil, false)
	if w.Code != http.StatusOK {
		t.Errorf("/_/login GET without cookie = %d, want 200", w.Code)
	}
	// /static/css/site.css reachable without cookie
	w = ts.do(http.MethodGet, "/static/css/site.css", nil, false)
	if w.Code != http.StatusOK {
		t.Errorf("/static/* without cookie = %d, want 200", w.Code)
	}
}

func TestReservedPathReturns404(t *testing.T) {
	ts := newTestServer(t, nil)
	w := ts.do(http.MethodGet, "/_/no-such-thing", nil, true)
	if w.Code != http.StatusNotFound {
		t.Errorf("/_/no-such-thing = %d, want 404", w.Code)
	}
}
