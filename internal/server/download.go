package server

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/johnweldon/nats-portal/internal/natsclient"
)

// handleDownload streams an Object Store object identified by a
// declared OS source on a page.
//
//	GET /_/dl?page=<urlpath>&id=<sourceid>
//
// The handler re-parses the page's frontmatter; an id not declared on
// the page returns 404. NATS-side denial returns 403; not-found returns
// 404; transient errors return 503.
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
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
		slog.Error("download lookup", "page", pagePath, "id", id, "err", err)
		http.Error(w, "internal", http.StatusInternalServerError)
		return
	}
	if src.OS == nil {
		http.Error(w, "source kind is not os", http.StatusBadRequest)
		return
	}
	if s.NATS == nil || !s.NATS.Available() {
		http.Error(w, "NATS unavailable", http.StatusServiceUnavailable)
		return
	}

	ctx := r.Context()
	info, err := s.NATS.OSInfo(ctx, src.OS.Bucket, src.OS.Object)
	if err != nil {
		writeNATSStatus(w, err)
		return
	}

	if info.ContentType != "" {
		w.Header().Set("Content-Type", info.ContentType)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if info.Size > 0 {
		w.Header().Set("Content-Length", strconv.FormatUint(info.Size, 10))
	}
	if info.Digest != "" {
		w.Header().Set("ETag", `"`+info.Digest+`"`)
	}
	// inline by default; let the browser preview PDFs/images. Authors who
	// want force-download semantics can set onChange/onload patterns later.
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`inline; filename=%q`, src.OS.Object))

	if err := s.NATS.OSGet(ctx, src.OS.Bucket, src.OS.Object, w); err != nil {
		// We've already written headers, so we can't change the status
		// now; the connection just closes. Log so it isn't silent.
		slog.Error("download stream", "page", pagePath, "id", id, "err", err)
	}
}

// writeNATSStatus maps a NATS-side error to the appropriate HTTP status
// before any response body has been written.
func writeNATSStatus(w http.ResponseWriter, err error) {
	switch natsclient.Classify(err) {
	case natsclient.ClassDenied:
		http.Error(w, "Forbidden", http.StatusForbidden)
	case natsclient.ClassMissing:
		http.Error(w, "Not Found", http.StatusNotFound)
	default:
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
	}
}
