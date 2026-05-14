package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/johnweldon/nats-portal/internal/natsclient"
	"github.com/johnweldon/nats-portal/internal/render"
)

// errSourceNotDeclared signals "this id is not in the page's live: list".
var errSourceNotDeclared = errors.New("source id not declared on page")

// sseHeartbeat is how often idle SSE handlers write a SSE comment line
// to the wire. The write fails when the client has closed the
// connection, which lets the handler exit promptly even when the OS
// hasn't yet surfaced the disconnect via r.Context(). Without this,
// stale SSE connections can sit in the browser's per-origin pool and
// starve subsequent navigation requests.
const sseHeartbeat = 15 * time.Second

// handleReload streams a single SSE event whenever the override
// directory changes. Authors save a markdown file -> tab reloads.
//
// SSE format is intentionally minimal: one event named "reload" with
// empty data. site.js opens this stream and calls location.reload() on
// receipt.
func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	flusher, ok := startSSE(w)
	if !ok {
		return
	}
	sub := s.Watcher.Subscribe()
	ctx := r.Context()
	tick := time.NewTicker(sseHeartbeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case <-sub:
			if _, err := fmt.Fprint(w, "event: reload\ndata:\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// handleSourceSSE streams updates for one declared source on a page.
//
//	GET /_/sse?page=<urlpath>&id=<sourceid>
//
// The handler re-parses the page's frontmatter at request time; an id
// not declared on the page returns 404. KV sources stream "value"
// events. OS and req sources don't have a watch model; the handler
// returns 400 for those.
func (s *Server) handleSourceSSE(w http.ResponseWriter, r *http.Request) {
	pagePath := r.URL.Query().Get("page")
	id := r.URL.Query().Get("id")
	if pagePath == "" || id == "" {
		http.Error(w, "missing page or id", http.StatusBadRequest)
		return
	}
	src, err := s.lookupSource(pagePath, id)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errSourceNotDeclared) {
			http.NotFound(w, r)
			return
		}
		slog.Error("sse lookup", "page", pagePath, "id", id, "err", err)
		http.Error(w, "internal", http.StatusInternalServerError)
		return
	}
	if src.KV == nil {
		http.Error(w, "source kind does not support SSE", http.StatusBadRequest)
		return
	}
	if s.NATS == nil || !s.NATS.Available() {
		http.Error(w, "NATS unavailable", http.StatusServiceUnavailable)
		return
	}

	flusher, ok := startSSE(w)
	if !ok {
		return
	}
	ctx := r.Context()
	updates, err := s.NATS.KVWatch(ctx, src.KV.Bucket, src.KV.Key)
	if err != nil {
		_ = writeSSEEvent(w, "status", []byte(natsclient.Classify(err)))
		flusher.Flush()
		return
	}
	tick := time.NewTicker(sseHeartbeat)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": heartbeat\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case v, ok := <-updates:
			if !ok {
				return
			}
			if err := writeSSEEvent(w, "value", v.Data); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// writeSSEEvent emits one SSE event, splitting payload on any line
// terminator into multiple data: fields per the SSE spec. A KV value
// can otherwise inject a frame boundary via embedded \n / \r and
// fabricate a synthetic event in the browser.
func writeSSEEvent(w io.Writer, event string, payload []byte) error {
	safeEvent := strings.NewReplacer("\r", "", "\n", "").Replace(event)
	if _, err := fmt.Fprintf(w, "event: %s\n", safeEvent); err != nil {
		return err
	}
	normalized := bytes.ReplaceAll(payload, []byte("\r\n"), []byte("\n"))
	normalized = bytes.ReplaceAll(normalized, []byte("\r"), []byte("\n"))
	for line := range bytes.SplitSeq(normalized, []byte("\n")) {
		if _, err := fmt.Fprintf(w, "data: %s\n", line); err != nil {
			return err
		}
	}
	_, err := fmt.Fprint(w, "\n")
	return err
}

// startSSE writes the SSE response headers and an initial heartbeat,
// returning the http.Flusher for the handler to use. If the underlying
// ResponseWriter does not support flushing, it writes a 500 and returns
// ok=false; the caller should return immediately.
func startSSE(w http.ResponseWriter) (http.Flusher, bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return nil, false
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	return flusher, true
}

// lookupSource resolves a (pagePath, id) pair to the declared Source.
// pagePath may arrive with or without a leading "/" since it comes from
// a query string. Returns errSourceNotDeclared when the id is not in
// the page's live: list, or fs.ErrNotExist when the page itself doesn't
// exist; both translate to HTTP 404.
func (s *Server) lookupSource(pagePath, id string) (*render.Source, error) {
	urlPath := strings.TrimPrefix(pagePath, "/")
	src, _, err := s.loadPage(urlPath)
	if err != nil {
		return nil, err
	}
	fmBytes, _, err := render.SplitFrontmatter(src)
	if err != nil {
		return nil, err
	}
	fm, err := render.Parse(fmBytes)
	if err != nil {
		return nil, err
	}
	found := fm.FindSource(id)
	if found == nil {
		return nil, errSourceNotDeclared
	}
	return found, nil
}
