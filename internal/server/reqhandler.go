package server

import (
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
)

// handleReq invokes a request/reply subject declared on a page.
//
//	POST /_/req?page=<urlpath>&id=<sourceid>
//
// The request body is forwarded as the NATS payload; the reply is
// returned verbatim (Content-Type: application/octet-stream unless the
// responder set its own). Per-request timeout comes from the source's
// frontmatter `req.timeout`, defaulting to 2s in the adapter.
func (s *Server) handleReq(w http.ResponseWriter, r *http.Request) {
	const maxBody = 1 << 16 // 64 KiB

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
		slog.Error("req lookup", "page", pagePath, "id", id, "err", err)
		http.Error(w, "internal", http.StatusInternalServerError)
		return
	}
	if src.Req == nil {
		http.Error(w, "source kind is not req", http.StatusBadRequest)
		return
	}
	if s.NATS == nil || !s.NATS.Available() {
		http.Error(w, "NATS unavailable", http.StatusServiceUnavailable)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}

	reply, err := s.NATS.RequestSubject(r.Context(), src.Req.Subject, body, src.Req.Timeout)
	if err != nil {
		writeNATSStatus(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(reply)
}
