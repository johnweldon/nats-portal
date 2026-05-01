package server

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/johnweldon/nats-portal/content"
)

// Handler returns the assembled http.Handler for the server.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()

	r.Use(noCORS)
	r.Use(cspMiddleware)
	r.Use(originCheck(s.ListenAt))

	// Public (no cookie required): the login exchange and the static
	// asset subtree. The static path must be reachable before auth so
	// login.js can load.
	r.Get(loginPath, s.handleLoginGet)
	r.Post(loginPath, s.handleLoginPost)
	r.Mount("/static/", staticFileServer(s.Layered))

	// Authenticated: everything else.
	authed := s.Session.RequireCookie(
		http.HandlerFunc(s.dispatchAuthed),
		nil, // skip handled by the public routes above; chi already split them
	)
	r.Handle("/*", authed)

	return r
}

// dispatchAuthed routes authenticated requests to the right handler.
// Kept separate from Handler() so the auth middleware wraps a single
// http.Handler (cleaner than per-route Use calls when most routes share
// the same protection).
func (s *Server) dispatchAuthed(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/_/reload":
		s.handleReload(w, r)
	case strings.HasPrefix(r.URL.Path, "/_/"):
		http.NotFound(w, r) // reserved namespace; nothing else here yet (v1)
	default:
		s.handlePage(w, r)
	}
}

// staticFileServer serves the embedded `static/` subtree. Override-dir
// content also wins here because the layered fs.FS is the source.
func staticFileServer(layered fs.FS) http.Handler {
	sub, err := fs.Sub(layered, "static")
	if err != nil {
		// embed.FS guarantees `static/` exists per content/embed.go's
		// //go:embed directive; an error here means a developer error.
		panic("server: static subtree missing: " + err.Error())
	}
	return http.StripPrefix("/static/", http.FileServer(http.FS(sub)))
}

// staticContentFS exposes the layered FS in a way mountable callers
// can wrap in fs.Sub. Exported for tests.
var _ = content.FS // keep the import alive for the embed type reference
