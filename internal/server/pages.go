package server

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

// pageWrapperHeadFmt is the part of the page chrome up to and including
// <title>. Format args: title, optional `<meta name="np-reload" ...>`.
const pageWrapperHeadFmt = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>%s</title>%s
<link rel="stylesheet" href="/static/css/site.css">
</head>
<body>
<nav class="site-nav">
  <a href="/">home</a>
  <a href="/about">about</a>
  <a href="/release-notes">demo</a>
</nav>
`

const pageWrapperSuffix = `
<script src="/static/js/site.js"></script>
</body>
</html>
`

// reloadMetaTag returns the marker site.js looks for to decide whether
// to open the long-lived /_/reload SSE. We only emit it when the
// watcher is actually watching something — otherwise every page would
// hold a browser connection slot for an SSE that can never fire,
// which on HTTP/1.1 burns one of the browser's 6 per-origin slots.
func (s *Server) reloadMetaTag() string {
	if s.Watcher != nil && s.Watcher.Active() {
		return "\n<meta name=\"np-reload\" content=\"1\">"
	}
	return ""
}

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
			// Static page didn't match. Try dynamic mounts before
			// giving up. (static-beats-dynamic precedence per plan.)
			if s.dispatchMount(w, r, urlPath) {
				return
			}
			http.NotFound(w, r)
			return
		}
		slog.Error("page load", "path", urlPath, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	classes := s.classify(r.Context(), src)
	out, err := s.Renderer.Render(src, classes)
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
	body := injectPageParam(out.HTML, "/"+strings.TrimPrefix(r.URL.Path, "/"))

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, pageWrapperHeadFmt, html.EscapeString(title), s.reloadMetaTag())
	_, _ = w.Write(body)
	_, _ = w.Write([]byte(pageWrapperSuffix))
}

// injectPageParam rewrites shortcode-emitted endpoint URLs to include
// the current page's URL path. Shortcodes don't know which page they're
// being rendered for, so they emit URLs like `/_/dl?id=pdf`; the page
// handler injects `page=<urlpath>&` here so SSE/download/req handlers
// can resolve (page, id) against the page's frontmatter at request time.
func injectPageParam(htmlBytes []byte, pagePath string) []byte {
	enc := url.QueryEscape(pagePath)
	rewrites := [][2][]byte{
		{[]byte(`href="/_/dl?id=`), []byte(`href="/_/dl?page=` + enc + `&id=`)},
		{[]byte(`action="/_/req?id=`), []byte(`action="/_/req?page=` + enc + `&id=`)},
	}
	out := htmlBytes
	for _, r := range rewrites {
		out = bytes.ReplaceAll(out, r[0], r[1])
	}
	return out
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
