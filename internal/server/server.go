// Package server wires the chi router, login flow, page handler, and
// reload broadcast into a single http.Handler.
package server

import (
	"github.com/johnweldon/nats-portal/internal/auth"
	"github.com/johnweldon/nats-portal/internal/content"
	"github.com/johnweldon/nats-portal/internal/render"
)

// Server holds the long-lived dependencies. NATS-related deps are added
// in a later phase; this struct exists so the wiring stays explicit
// rather than hidden behind package-level globals.
type Server struct {
	Layered  *content.Layered
	Watcher  *content.Watcher
	Renderer *render.Renderer
	Session  *auth.Session
	ListenAt string // host:port the binary actually bound (for Origin checks)
}
