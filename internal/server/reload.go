package server

import (
	"fmt"
	"net/http"
)

// handleReload streams a single SSE event whenever the override
// directory changes. Authors save a markdown file -> tab reloads.
//
// SSE format is intentionally minimal: one event named "reload" with
// empty data. The browser-side static/js JS that opens this stream
// just calls location.reload() on receipt.
func (s *Server) handleReload(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	// initial heartbeat so the client can confirm the connection
	_, _ = fmt.Fprintf(w, ": connected\n\n")
	flusher.Flush()

	sub := s.Watcher.Subscribe()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sub:
			if _, err := fmt.Fprintf(w, "event: reload\ndata:\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
