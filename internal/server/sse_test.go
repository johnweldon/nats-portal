package server

import (
	"bytes"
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

func TestWriteSSEEventEscapesLineTerminators(t *testing.T) {
	// A KV writer must not be able to inject a synthetic SSE event by
	// embedding \n / \r in the payload. Each line of the payload must
	// emerge as its own data: field; only one trailing \n\n delimits
	// the event.
	cases := []struct {
		name    string
		payload string
		want    string
	}{
		{"empty", "", "event: value\ndata: \n\n"},
		{"plain", "hello", "event: value\ndata: hello\n\n"},
		{"lf injection", "x\n\nevent: reload\ndata:\n", "event: value\ndata: x\ndata: \ndata: event: reload\ndata: data:\ndata: \n\n"},
		{"crlf normalized", "a\r\nb", "event: value\ndata: a\ndata: b\n\n"},
		{"bare cr normalized", "a\rb", "event: value\ndata: a\ndata: b\n\n"},
	}
	t.Run("event name strips line terminators", func(t *testing.T) {
		var buf bytes.Buffer
		if err := writeSSEEvent(&buf, "value\nevent: injected", []byte("x")); err != nil {
			t.Fatalf("writeSSEEvent: %v", err)
		}
		if got, want := buf.String(), "event: valueevent: injected\ndata: x\n\n"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
		if n := strings.Count(buf.String(), "\n\n"); n != 1 {
			t.Errorf("frame boundaries = %d, want 1", n)
		}
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := writeSSEEvent(&buf, "value", []byte(tc.payload)); err != nil {
				t.Fatalf("writeSSEEvent: %v", err)
			}
			if got := buf.String(); got != tc.want {
				t.Errorf("payload %q\n got: %q\nwant: %q", tc.payload, got, tc.want)
			}
			// Belt-and-suspenders: confirm at most one frame boundary.
			if n := strings.Count(buf.String(), "\n\n"); n != 1 {
				t.Errorf("frame boundaries = %d, want 1; output: %q", n, buf.String())
			}
		})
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
