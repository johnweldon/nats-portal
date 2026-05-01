package server

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

// Handler returns the assembled http.Handler for the server.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()

	r.Use(requestTiming)
	r.Use(cspMiddleware)
	r.Use(originCheck(s.ListenAt))

	// Public (no cookie required): the login exchange and the static
	// asset subtree. The static path must be reachable before auth so
	// login.js can load.
	r.Get(loginPath, s.handleLoginGet)
	r.Post(loginPath, s.handleLoginPost)
	r.Mount("/static/", staticFileServer(s.Layered))

	// Authenticated: everything else.
	r.Handle("/*", s.Session.RequireCookie(http.HandlerFunc(s.dispatchAuthed)))

	return r
}

// dispatchAuthed routes authenticated requests to the right handler.
func (s *Server) dispatchAuthed(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/_/reload":
		s.handleReload(w, r)
		return
	case "/_/sse":
		s.handleSourceSSE(w, r)
		return
	case "/_/dl":
		s.handleDownload(w, r)
		return
	case "/_/req":
		s.handleReq(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/_/") {
		http.NotFound(w, r) // reserved namespace; nothing else here yet (v1)
		return
	}
	s.handlePage(w, r)
}

// staticFileServer serves the embedded `static/` subtree. Override-dir
// content wins because the layered fs.FS is the source.
func staticFileServer(layered fs.FS) http.Handler {
	sub, err := fs.Sub(layered, "static")
	if err != nil {
		// embed.FS guarantees `static/` exists per content/embed.go's
		// //go:embed directive; an error here means a developer error.
		panic("server: static subtree missing: " + err.Error())
	}
	return http.StripPrefix("/static/", http.FileServer(http.FS(sub)))
}
