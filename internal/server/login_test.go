package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/johnweldon/nats-portal/internal/auth"
)

func TestLoginGETServesHTML(t *testing.T) {
	ts := newTestServer(t, nil)
	w := ts.do(http.MethodGet, "/_/login", nil, false)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", got)
	}
	body := w.Body.String()
	if !strings.Contains(body, `src="/static/js/login.js"`) {
		t.Errorf("login page missing login.js reference: %s", body)
	}
	if strings.Contains(body, "<script>") && !strings.Contains(body, `src="`) {
		t.Errorf("login page contains inline <script> (must be CSP-strict): %s", body)
	}
}

func TestLoginPOSTValidTokenSetsCookie(t *testing.T) {
	// Build a fresh server but DON'T pre-consume the launch token.
	ts := newServerKeepingLaunchToken(t)
	tok := ts.Session.LaunchToken()

	r := newRequest(t, http.MethodPost, "/_/login", strBody(tok))
	r.Header.Set("Content-Type", "text/plain")
	w := recorder()
	ts.Handler().ServeHTTP(w, r)

	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", w.Code)
	}
	cookies := w.Result().Cookies()
	var found *http.Cookie
	for _, c := range cookies {
		if c.Name == auth.CookieName {
			found = c
		}
	}
	if found == nil {
		t.Fatal("session cookie not set")
	}
	if !found.HttpOnly {
		t.Error("cookie should be HttpOnly")
	}
	if found.SameSite != http.SameSiteStrictMode {
		t.Error("cookie should be SameSite=Strict")
	}
}

func TestLoginPOSTInvalidTokenReturns401(t *testing.T) {
	ts := newServerKeepingLaunchToken(t)
	r := newRequest(t, http.MethodPost, "/_/login", strBody("not-the-token"))
	r.Header.Set("Content-Type", "text/plain")
	w := recorder()
	ts.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
}

func TestLoginPOSTReplayReturns401(t *testing.T) {
	ts := newServerKeepingLaunchToken(t)
	tok := ts.Session.LaunchToken()
	body := func() *strings.Reader { return strings.NewReader(tok) }

	first := recorder()
	r1 := httpReqWithBody(http.MethodPost, "/_/login", body())
	ts.Handler().ServeHTTP(first, r1)
	if first.Code != http.StatusNoContent {
		t.Fatalf("first status = %d, want 204", first.Code)
	}

	second := recorder()
	r2 := httpReqWithBody(http.MethodPost, "/_/login", body())
	ts.Handler().ServeHTTP(second, r2)
	if second.Code != http.StatusUnauthorized {
		t.Fatalf("replay status = %d, want 401 (token consumed)", second.Code)
	}
}

// newServerKeepingLaunchToken returns a server whose session token has
// NOT been pre-exchanged, so login_test can drive the exchange itself.
func newServerKeepingLaunchToken(t *testing.T) *Server {
	t.Helper()
	// Reuse newTestServer and then re-mint a session that hasn't been
	// consumed. Cleaner than copy-pasting the helper.
	ts := newTestServer(t, nil)
	fresh, err := auth.New()
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	ts.Session = fresh
	return ts.Server
}

// httpReqWithBody mirrors httptest.NewRequest but adds the
// Content-Type header in a single call so tests stay tight.
func httpReqWithBody(method, path string, body *strings.Reader) *http.Request {
	r := httptest.NewRequest(method, path, body)
	r.Header.Set("Content-Type", "text/plain")
	return r
}
