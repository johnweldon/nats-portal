package server

import (
	"net/http"
	"testing"
)

func TestReqWithoutQueryReturns400(t *testing.T) {
	ts := newTestServer(t, nil)
	w := ts.do(http.MethodPost, "/_/req", strBody("x"), true)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestReqUnknownPageReturns404(t *testing.T) {
	ts := newTestServer(t, nil)
	w := ts.do(http.MethodPost, "/_/req?page=/nope&id=x", strBody("x"), true)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestReqUndeclaredIDReturns404(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/p.md": `---
schemaVersion: 1
title: P
live:
  - id: known
    req: { subject: a }
---
x
`,
	})
	w := ts.do(http.MethodPost, "/_/req?page=/p&id=unknown", strBody("x"), true)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestReqWrongKindReturns400(t *testing.T) {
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
	w := ts.do(http.MethodPost, "/_/req?page=/p&id=notes", strBody("x"), true)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (KV source is not req)", w.Code)
	}
}

func TestReqWithoutNATSReturns503(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/p.md": `---
schemaVersion: 1
title: P
live:
  - id: search
    req: { subject: a.b }
---
x
`,
	})
	w := ts.do(http.MethodPost, "/_/req?page=/p&id=search", strBody("x"), true)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", w.Code)
	}
}
