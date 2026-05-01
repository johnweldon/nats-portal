// Package auth provides the per-launch session token, the one-shot login
// exchange, and the cookie-required middleware that fronts every handler
// other than /_/login itself.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
)

const (
	CookieName = "nats-portal-session"
	tokenBytes = 32
)

// ErrTokenConsumed is returned when an Exchange is attempted after the launch
// token has already been redeemed.
var ErrTokenConsumed = errors.New("auth: launch token already consumed")

// ErrTokenMismatch is returned when an Exchange presents a token that does
// not match the launch token.
var ErrTokenMismatch = errors.New("auth: launch token mismatch")

// Session holds the launch token (single-use) and the cookie value that
// replaces it after a successful exchange. The launch token is the secret
// printed in the terminal URL fragment; the cookie value authenticates
// every subsequent request.
type Session struct {
	mu          sync.Mutex
	launchToken string // cleared on first successful Exchange
	cookieValue string // stable for the launch
}

// New mints a fresh launch token and a cookie value from crypto/rand.
func New() (*Session, error) {
	launch, err := randomHex(tokenBytes)
	if err != nil {
		return nil, err
	}
	cookie, err := randomHex(tokenBytes)
	if err != nil {
		return nil, err
	}
	return &Session{launchToken: launch, cookieValue: cookie}, nil
}

// LaunchToken returns the token to embed in the printed login URL fragment.
func (s *Session) LaunchToken() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.launchToken
}

// Exchange consumes the launch token if presented matches. Returns the
// cookie value to set, or an error. After success, subsequent calls return
// ErrTokenConsumed.
func (s *Session) Exchange(presented string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.launchToken == "" {
		return "", ErrTokenConsumed
	}
	// constant-time compare even though both are hex; defensive habit
	if subtle.ConstantTimeCompare([]byte(presented), []byte(s.launchToken)) != 1 {
		return "", ErrTokenMismatch
	}
	s.launchToken = ""
	return s.cookieValue, nil
}

// Cookie returns the *http.Cookie to set in the login POST response.
func (s *Session) Cookie() *http.Cookie {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &http.Cookie{
		Name:     CookieName,
		Value:    s.cookieValue,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	}
}

// RequireCookie wraps next with a middleware that returns 401 unless the
// request carries the session cookie with the expected value. If skip is
// non-nil and returns true for a request, the middleware passes through
// (used for /_/login and the static asset subtree referenced by it).
func (s *Session) RequireCookie(next http.Handler, skip func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if skip != nil && skip(r) {
			next.ServeHTTP(w, r)
			return
		}
		c, err := r.Cookie(CookieName)
		if err != nil || c.Value == "" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		s.mu.Lock()
		expected := s.cookieValue
		s.mu.Unlock()
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(expected)) != 1 {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
