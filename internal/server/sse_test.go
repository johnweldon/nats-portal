package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSourceSSEWithoutQueryReturns400(t *testing.T) {
	ts := newTestServer(t, nil)
	w := ts.do(http.MethodGet, "/_/sse", nil, true)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestSourceSSEUnknownPageReturns404(t *testing.T) {
	ts := newTestServer(t, nil)
	w := ts.do(http.MethodGet, "/_/sse?page=/no-such&id=x", nil, true)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestSourceSSEUndeclaredIDReturns404(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/p.md": `---
schemaVersion: 1
title: P
live:
  - id: known
    kv: { bucket: a, key: b }
---

x
`,
	})
	w := ts.do(http.MethodGet, "/_/sse?page=/p&id=unknown", nil, true)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestSourceSSEWrongKindReturns400(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/p.md": `---
schemaVersion: 1
title: P
live:
  - id: pdf
    os: { bucket: a, object: b }
---

x
`,
	})
	w := ts.do(http.MethodGet, "/_/sse?page=/p&id=pdf", nil, true)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (OS source has no SSE)", w.Code)
	}
}

func TestSourceSSEWithoutNATSReturns503(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/p.md": `---
schemaVersion: 1
title: P
live:
  - id: notes
    kv: { bucket: a, key: b }
---

x
`,
	})
	// Server has no NATS client wired (newTestServer leaves NATS == nil).
	w := ts.do(http.MethodGet, "/_/sse?page=/p&id=notes", nil, true)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
}

func TestReloadSSEServesEventStream(t *testing.T) {
	ts := newTestServer(t, nil)
	srv := httptest.NewServer(ts.Handler())
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/_/reload", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(ts.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type = %q, want text/event-stream", got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache", got)
	}
	// Read the heartbeat line (": connected\n\n") then context cancels.
	buf := make([]byte, 64)
	n, _ := resp.Body.Read(buf)
	if !strings.Contains(string(buf[:n]), "connected") {
		t.Errorf("first SSE frame missing heartbeat: %q", buf[:n])
	}
}
