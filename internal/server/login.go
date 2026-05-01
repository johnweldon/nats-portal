package server

import (
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/johnweldon/nats-portal/internal/auth"
)

const loginPath = "/_/login"

// loginPageHTML is the minimal page shown when the user opens the printed
// /_/login#<token> URL. It loads /static/js/login.js (CSP-compliant — no
// inline script) which reads the token from location.hash and POSTs it.
const loginPageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>nats-portal: login</title>
<link rel="stylesheet" href="/static/css/site.css">
</head>
<body>
<noscript>This page requires JavaScript to complete the one-shot login exchange.</noscript>
<p>Logging in&hellip;</p>
<script src="/static/js/login.js"></script>
</body>
</html>
`

// handleLoginGet serves the tiny login HTML page. Always 200; the actual
// auth happens via the POST below.
func (s *Server) handleLoginGet(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(loginPageHTML))
}

// handleLoginPost reads the token from the request body (text/plain) and
// exchanges it for the session cookie. After consumption, repeat POSTs
// fail with 401.
func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	const maxBody = 1024 // tokens are 64 hex chars; bound the read defensively
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	token := string(body)
	cookieValue, err := s.Session.Exchange(token)
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrTokenConsumed):
			slog.Warn("login: token reuse attempt")
		case errors.Is(err, auth.ErrTokenMismatch):
			slog.Warn("login: token mismatch")
		}
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	c := s.Session.Cookie()
	c.Value = cookieValue
	http.SetCookie(w, c)
	w.WriteHeader(http.StatusNoContent)
}
