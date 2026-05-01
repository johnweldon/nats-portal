package server

import (
	"net/http"
	"testing"
)

func TestDownloadWithoutQueryReturns400(t *testing.T) {
	ts := newTestServer(t, nil)
	w := ts.do(http.MethodGet, "/_/dl", nil, true)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestDownloadUnknownPageReturns404(t *testing.T) {
	ts := newTestServer(t, nil)
	w := ts.do(http.MethodGet, "/_/dl?page=/nope&id=x", nil, true)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestDownloadUndeclaredIDReturns404(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/p.md": `---
schemaVersion: 1
title: P
live:
  - id: known
    os: { bucket: a, object: b }
---
x
`,
	})
	w := ts.do(http.MethodGet, "/_/dl?page=/p&id=unknown", nil, true)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestDownloadWrongKindReturns400(t *testing.T) {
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
	w := ts.do(http.MethodGet, "/_/dl?page=/p&id=notes", nil, true)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (KV source has no download)", w.Code)
	}
}

func TestDownloadWithoutNATSReturns503(t *testing.T) {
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
	w := ts.do(http.MethodGet, "/_/dl?page=/p&id=pdf", nil, true)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
}
