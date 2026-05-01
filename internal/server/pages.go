package server

import (
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
)

// pageWrapperHTML wraps the rendered page body with site chrome.
// Datastar is loaded for future SSE-driven reactivity; without it the
// shortcode-emitted bindings simply remain inert.
const pageWrapperPrefix = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>%s</title>
<link rel="stylesheet" href="/static/css/site.css">
<script type="module" src="/static/js/datastar.js"></script>
</head>
<body>
`

const pageWrapperSuffix = `
</body>
</html>
`

// handlePage resolves a URL path to a markdown page, renders it, and
// wraps it in the site shell. Reserved prefixes (`/_/`, `/static/`) are
// not handled here -- the router mounts those separately.
func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	urlPath := strings.TrimPrefix(r.URL.Path, "/")
	// canonicalize trailing slash to no-slash
	if strings.HasSuffix(urlPath, "/") && len(urlPath) > 0 {
		http.Redirect(w, r, "/"+strings.TrimRight(urlPath, "/"), http.StatusMovedPermanently)
		return
	}
	// .md extension never appears in URLs
	if strings.HasSuffix(urlPath, ".md") {
		http.NotFound(w, r)
		return
	}

	src, fsPath, err := s.loadPage(urlPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
		slog.Error("page load", "path", urlPath, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	out, err := s.Renderer.Render(src)
	if err != nil {
		slog.Error("page render", "path", fsPath, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	title := out.Frontmatter.Title
	if title == "" {
		title = urlPath
		if title == "" {
			title = "nats-portal"
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, pageWrapperPrefix, html.EscapeString(title))
	_, _ = w.Write(out.HTML)
	_, _ = w.Write([]byte(pageWrapperSuffix))
}

// loadPage maps a URL path like "foo/bar" to one of:
//   - pages/foo/bar.md
//   - pages/foo/bar/index.md
//   - pages/index.md (when urlPath is empty)
//
// Returns the loaded bytes and the resolved fs path, or fs.ErrNotExist.
func (s *Server) loadPage(urlPath string) ([]byte, string, error) {
	if urlPath == "" {
		urlPath = "index"
	}
	candidates := []string{
		"pages/" + urlPath + ".md",
		"pages/" + urlPath + "/index.md",
	}
	for _, p := range candidates {
		b, err := fs.ReadFile(s.Layered, p)
		if err == nil {
			return b, p, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, p, err
		}
	}
	return nil, candidates[0], fs.ErrNotExist
}
