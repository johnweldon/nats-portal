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
}

func TestExchangeSuccessThenConsumed(t *testing.T) {
	s, _ := New()
	tok := s.LaunchToken()
	c, err := s.Exchange(tok)
	if err != nil {
		t.Fatalf("first Exchange: %v", err)
	}
	if len(c.Value) != tokenBytes*2 {
		t.Fatalf("cookie value length = %d, want %d", len(c.Value), tokenBytes*2)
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

func TestExchangedCookieHasSecureAttributes(t *testing.T) {
	s, _ := New()
	c, err := s.Exchange(s.LaunchToken())
	if err != nil {
		t.Fatal(err)
	}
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
	h := s.RequireCookie(http.HandlerFunc(okHandler))

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("no-cookie status = %d, want 401", w.Code)
	}
}

func TestRequireCookieRejectsWrongCookie(t *testing.T) {
	s, _ := New()
	h := s.RequireCookie(http.HandlerFunc(okHandler))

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
	tok := s.LaunchToken()
	c, err := s.Exchange(tok)
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}
	h := s.RequireCookie(http.HandlerFunc(okHandler))

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.AddCookie(c)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("with-cookie status = %d, want 200", w.Code)
	}
}

func okHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}
