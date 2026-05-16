package server

import (
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"

	"github.com/johnweldon/nats-portal/internal/mounts"
	"github.com/johnweldon/nats-portal/internal/natsclient"
)

// dispatchMount is called by handlePage when the URL doesn't resolve
// to a static page. It tries:
//
//  1. Index page match (URL == mount.IndexAt) -> generated index
//  2. Mount-prefix match -> KV-as-page or OS-download
//
// Returns true if the request was handled (response written).
func (s *Server) dispatchMount(w http.ResponseWriter, r *http.Request, urlPath string) bool {
	if s.Mounts == nil {
		return false
	}
	canon := "/" + urlPath
	if entry := s.Mounts.LookupIndex(canon); entry != nil {
		s.handleMountIndex(w, r, entry)
		return true
	}
	entry := s.Mounts.Lookup(canon)
	if entry == nil {
		return false
	}
	suffix := strings.TrimPrefix(canon, entry.Mount.Prefix)
	if suffix == "" {
		// `/wiki/` with no IndexAt match falls here too; render the
		// index as a default.
		s.handleMountIndex(w, r, entry)
		return true
	}
	switch {
	case entry.Mount.KV != nil:
		s.handleKVMountPage(w, r, entry, suffix)
	case entry.Mount.OS != nil:
		s.handleOSMountObject(w, r, entry, suffix)
	default:
		http.NotFound(w, r)
	}
	return true
}

// handleMountIndex enumerates the mount's items and renders a
// generated index page. Caps enumeration at Entry.MaxItems(); shows a
// "first N of M" notice when truncation occurs.
func (s *Server) handleMountIndex(w http.ResponseWriter, r *http.Request, e *mounts.Entry) {
	if s.NATS == nil || !s.NATS.Available() {
		http.Error(w, "NATS unavailable", http.StatusServiceUnavailable)
		return
	}
	max := e.MaxItems()
	page := mounts.IndexPage{Title: e.IndexTitle()}

	switch {
	case e.Mount.KV != nil:
		// fetch one extra so we can detect truncation
		keys, err := s.NATS.KVListKeys(r.Context(), e.Mount.KV.Bucket, max+1)
		if err != nil {
			s.writeMountListError(w, r, err)
			return
		}
		page.Total = len(keys)
		page.Truncated = len(keys) > max
		if page.Truncated {
			keys = keys[:max]
		}
		for _, k := range keys {
			path, ok := e.PathMap.KeyToPath(k)
			if !ok {
				slog.Debug("mount key rejected", "bucket", e.Mount.KV.Bucket, "key", k)
				continue
			}
			item := mounts.IndexItem{
				URL:   e.Mount.Prefix + path,
				Label: k,
			}
			if e.Mount.PublishedBy != "" {
				item.Provenance = "Published by: " + e.Mount.PublishedBy
			}
			page.Items = append(page.Items, item)
		}
	case e.Mount.OS != nil:
		infos, err := s.NATS.OSList(r.Context(), e.Mount.OS.Bucket, max+1)
		if err != nil {
			s.writeMountListError(w, r, err)
			return
		}
		page.Total = len(infos)
		page.Truncated = len(infos) > max
		if page.Truncated {
			infos = infos[:max]
		}
		for _, info := range infos {
			if !e.PathMap.AllowKey(info.Name) {
				slog.Debug("mount object rejected", "bucket", e.Mount.OS.Bucket, "name", info.Name)
				continue
			}
			provenance := fmt.Sprintf("From bucket: %s  ·  Object: %s  ·  Updated: %s",
				e.Mount.OS.Bucket, info.Name, info.UpdatedAt.UTC().Format("2006-01-02 15:04:05 UTC"))
			if author := info.Metadata["Nats-Author"]; author != "" {
				provenance += "  ·  Author: " + author
			}
			if e.Mount.PublishedBy != "" {
				provenance += "  ·  Published by: " + e.Mount.PublishedBy
			}
			page.Items = append(page.Items, mounts.IndexItem{
				URL:        e.Mount.Prefix + info.Name,
				Label:      info.Name,
				Note:       fmt.Sprintf("%d bytes", info.Size),
				Provenance: provenance,
			})
		}
	}

	body := mounts.RenderIndexHTML(page)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, pageWrapperHeadFmt, html.EscapeString(page.Title), s.reloadMetaTag())
	_, _ = w.Write(body)
	_, _ = w.Write([]byte(s.pageWrapperSuffix()))
}

// handleKVMountPage fetches the KV value for the URL-derived key and
// renders it as a markdown page.
//
// v1 trust posture: dynamic-mount KV values are treated like any other
// markdown source by the renderer, but we render with classes=nil so
// any frontmatter-declared `live:` sources show as transient badges
// rather than opening live SSE connections. A KV writer can declare
// arbitrary `live:` entries; nats-server still enforces all access at
// the user's JWT/perms level, so this is at most an aggregation/UX
// nuisance, not a privilege escalation.
func (s *Server) handleKVMountPage(w http.ResponseWriter, r *http.Request, e *mounts.Entry, suffix string) {
	key, ok := e.PathMap.PathToKey(suffix)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if s.NATS == nil || !s.NATS.Available() {
		http.Error(w, "NATS unavailable", http.StatusServiceUnavailable)
		return
	}
	v, err := s.NATS.KVGet(r.Context(), e.Mount.KV.Bucket, key)
	if err != nil {
		switch natsclient.Classify(err) {
		case natsclient.ClassMissing:
			http.NotFound(w, r)
		case natsclient.ClassDenied:
			http.Error(w, "Forbidden", http.StatusForbidden)
		default:
			http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
		}
		return
	}
	out, err := s.Renderer.Render(v.Data, nil) // nil classes -> badges only
	if err != nil {
		slog.Error("mount kv render", "bucket", e.Mount.KV.Bucket, "key", key, "err", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	title := out.Frontmatter.Title
	if title == "" {
		title = key
	}
	provenance := fmt.Sprintf("From bucket: %s  ·  Key: %s  ·  Rev: %d",
		e.Mount.KV.Bucket, key, v.Rev)
	if e.Mount.PublishedBy != "" {
		provenance += "  ·  Published by: " + e.Mount.PublishedBy
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, pageWrapperHeadFmt, html.EscapeString(title), s.reloadMetaTag())
	_, _ = w.Write(out.HTML)
	fmt.Fprintf(w, "<p class=\"provenance\">%s</p>", html.EscapeString(provenance))
	_, _ = w.Write([]byte(s.pageWrapperSuffix()))
}

// handleOSMountObject streams an OS object as a download. Mirrors the
// /_/dl handler but with the bucket and object name resolved from the
// mount + URL suffix instead of frontmatter.
func (s *Server) handleOSMountObject(w http.ResponseWriter, r *http.Request, e *mounts.Entry, suffix string) {
	// Use PathToKey for consistency with handleKVMountPage. OS PathMap is
	// always identity mode so PathToKey(s) == AllowKey(s)+passthrough, but
	// routing through the same code path aids future drift detection.
	name, ok := e.PathMap.PathToKey(suffix)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if s.NATS == nil || !s.NATS.Available() {
		http.Error(w, "NATS unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx := r.Context()
	info, err := s.NATS.OSInfo(ctx, e.Mount.OS.Bucket, name)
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
		w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size))
	}
	if info.Digest != "" {
		w.Header().Set("ETag", `"`+info.Digest+`"`)
	}
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`inline; filename=%q`, name))

	if err := s.NATS.OSGet(ctx, e.Mount.OS.Bucket, name, w); err != nil {
		slog.Error("mount os stream", "bucket", e.Mount.OS.Bucket, "object", name, "err", err)
	}
}

// writeMountListError maps a list/enumeration error to a status code.
// A denied list yields a single placeholder index page rather than a
// bare 403 -- the user might still navigate to a sibling mount.
func (s *Server) writeMountListError(w http.ResponseWriter, r *http.Request, err error) {
	switch natsclient.Classify(err) {
	case natsclient.ClassDenied:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintf(w, pageWrapperHeadFmt, "Restricted", s.reloadMetaTag())
		_, _ = w.Write([]byte(`<p><span class="badge badge-restricted">[restricted]</span> ` +
			`This mount is not accessible with your current credentials.</p>`))
		_, _ = w.Write([]byte(s.pageWrapperSuffix()))
	case natsclient.ClassMissing:
		http.NotFound(w, r)
	default:
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
	}
}
