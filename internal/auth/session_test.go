package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewMintsHexTokenOfExpectedLength(t *testing.T) {
	s, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got, want := len(s.LaunchToken()), tokenBytes*2; got != want {
		t.Fatalf("LaunchToken length = %d, want %d (hex of %d bytes)", got, want, tokenBytes)
	}
	c := s.Cookie()
	if got, want := len(c.Value), tokenBytes*2; got != want {
		t.Fatalf("Cookie.Value length = %d, want %d", got, want)
	}
}

func TestExchangeSuccessThenConsumed(t *testing.T) {
	s, _ := New()
	tok := s.LaunchToken()
	ck, err := s.Exchange(tok)
	if err != nil {
		t.Fatalf("first Exchange: %v", err)
	}
	if ck != s.Cookie().Value {
		t.Fatalf("cookie value drift: got %q want %q", ck, s.Cookie().Value)
	}
	if _, err := s.Exchange(tok); !errors.Is(err, ErrTokenConsumed) {
		t.Fatalf("second Exchange: got %v, want ErrTokenConsumed", err)
	}
}

func TestExchangeMismatch(t *testing.T) {
	s, _ := New()
	if _, err := s.Exchange("not-the-token"); !errors.Is(err, ErrTokenMismatch) {
		t.Fatalf("Exchange wrong: got %v, want ErrTokenMismatch", err)
	}
	// launch token must NOT be consumed by a failed exchange
	if s.LaunchToken() == "" {
		t.Fatal("launch token consumed by failed exchange")
	}
}

func TestCookieAttributes(t *testing.T) {
	s, _ := New()
	c := s.Cookie()
	if c.Name != CookieName {
		t.Errorf("Name = %q, want %q", c.Name, CookieName)
	}
	if c.Path != "/" {
		t.Errorf("Path = %q, want %q", c.Path, "/")
	}
	if !c.HttpOnly {
		t.Error("HttpOnly must be true")
	}
	if c.SameSite != http.SameSiteStrictMode {
		t.Errorf("SameSite = %v, want StrictMode", c.SameSite)
	}
}

func TestRequireCookieRejectsWithoutCookie(t *testing.T) {
	s, _ := New()
	h := s.RequireCookie(http.HandlerFunc(okHandler), nil)

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("no-cookie status = %d, want 401", w.Code)
	}
}

func TestRequireCookieRejectsWrongCookie(t *testing.T) {
	s, _ := New()
	h := s.RequireCookie(http.HandlerFunc(okHandler), nil)

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: CookieName, Value: "wrong"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-cookie status = %d, want 401", w.Code)
	}
}

func TestRequireCookieAcceptsCorrectCookie(t *testing.T) {
	s, _ := New()
	// simulate a successful exchange
	tok := s.LaunchToken()
	cookieVal, err := s.Exchange(tok)
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	h := s.RequireCookie(http.HandlerFunc(okHandler), nil)

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(&http.Cookie{Name: CookieName, Value: cookieVal})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("with-cookie status = %d, want 200", w.Code)
	}
}

func TestRequireCookieSkipBypasses(t *testing.T) {
	s, _ := New()
	skip := func(r *http.Request) bool { return r.URL.Path == "/_/login" }
	h := s.RequireCookie(http.HandlerFunc(okHandler), skip)

	r := httptest.NewRequest(http.MethodGet, "/_/login", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("skip path status = %d, want 200 (bypass)", w.Code)
	}
}

func okHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}
