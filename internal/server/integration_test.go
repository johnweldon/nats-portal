//go:build integration

package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/johnweldon/nats-portal/internal/auth"
	"github.com/johnweldon/nats-portal/internal/content"
	"github.com/johnweldon/nats-portal/internal/natsclient"
	"github.com/johnweldon/nats-portal/internal/natstest"
	"github.com/johnweldon/nats-portal/internal/render"
)

// newWiredTestServer assembles a Server connected to an embedded
// nats-server. Returns the *testServer (for cookie + helpers), the
// httptest.Server URL the handler is mounted on, and a fixture
// nats.Conn callers can use to seed buckets and responders.
func newWiredTestServer(t *testing.T, files map[string]string) (*testServer, *httptest.Server, *nats.Conn) {
	t.Helper()
	natsURL, stopNATS := natstest.Start(t)
	t.Cleanup(stopNATS)

	mfs := fstest.MapFS{}
	for path, body := range files {
		mfs[path] = &fstest.MapFile{Data: []byte(body)}
	}
	if _, ok := mfs["static/css/site.css"]; !ok {
		mfs["static/css/site.css"] = &fstest.MapFile{Data: []byte("/* test */")}
	}
	layered, err := content.NewLayered("", mfs)
	if err != nil {
		t.Fatalf("NewLayered: %v", err)
	}
	watcher, err := content.NewWatcher("")
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	t.Cleanup(func() { _ = watcher.Close() })

	session, err := auth.New()
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	cookie, err := session.Exchange(session.LaunchToken())
	if err != nil {
		t.Fatalf("Exchange: %v", err)
	}

	cli := natsclient.New(natsclient.Auth{URL: natsURL})
	t.Cleanup(cli.Close)

	srv := &Server{
		Layered:  layered,
		Watcher:  watcher,
		Renderer: render.NewRenderer(),
		Session:  session,
		NATS:     cli,
		Probe:    natsclient.NewProbeCache(),
		ListenAt: "127.0.0.1:0",
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)

	fix, err := nats.Connect(natsURL)
	if err != nil {
		t.Fatalf("fixture conn: %v", err)
	}
	t.Cleanup(fix.Close)

	srv.ListenAt = strings.TrimPrefix(httpSrv.URL, "http://")
	return &testServer{Server: srv, cookie: cookie}, httpSrv, fix
}

// httpGet does a GET with the test cookie and returns the response.
func httpGet(t *testing.T, ts *testServer, srv *httptest.Server, path string) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(ts.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return resp
}

func TestSSE_KV_StreamsInitialAndUpdate(t *testing.T) {
	files := map[string]string{
		"pages/notes.md": `---
schemaVersion: 1
title: Notes
live:
  - id: notes
    kv: { bucket: docs, key: rn }
---
x
`,
	}
	ts, httpSrv, fix := newWiredTestServer(t, files)

	js, _ := fix.JetStream()
	kv, err := js.CreateKeyValue(&nats.KeyValueConfig{Bucket: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kv.PutString("rn", `{"updated":"first"}`); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		httpSrv.URL+"/_/sse?page=/notes&id=notes", nil)
	req.AddCookie(ts.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Errorf("Content-Type = %q", got)
	}

	// First frames: heartbeat + first value
	first, err := readSSEEvent(resp.Body, 2*time.Second)
	if err != nil {
		t.Fatalf("read first frame: %v", err)
	}
	if !strings.Contains(first, `"updated":"first"`) {
		t.Errorf("first frame missing initial value: %q", first)
	}

	// Update -> next "value" event
	if _, err := kv.PutString("rn", `{"updated":"second"}`); err != nil {
		t.Fatal(err)
	}
	second, err := readSSEEvent(resp.Body, 2*time.Second)
	if err != nil {
		t.Fatalf("read second frame: %v", err)
	}
	if !strings.Contains(second, `"updated":"second"`) {
		t.Errorf("second frame missing update: %q", second)
	}
}

// readSSEEvent reads up to one full SSE event (terminated by "\n\n")
// or returns an error / timeout. On timeout the body is closed explicitly
// so the dispatching goroutine unblocks immediately rather than waiting
// for the caller's defer to run.
func readSSEEvent(r io.ReadCloser, timeout time.Duration) (string, error) {
	type res struct {
		s   string
		err error
	}
	ch := make(chan res, 1)
	go func() {
		var b strings.Builder
		buf := make([]byte, 256)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				b.Write(buf[:n])
				if strings.Contains(b.String(), "\n\n") &&
					strings.Contains(b.String(), "event: value") {
					ch <- res{s: b.String()}
					return
				}
			}
			if err != nil {
				ch <- res{s: b.String(), err: err}
				return
			}
		}
	}()
	select {
	case r := <-ch:
		return r.s, r.err
	case <-time.After(timeout):
		r.Close()
		return "", context.DeadlineExceeded
	}
}

func TestDownload_OS_StreamsBytes(t *testing.T) {
	files := map[string]string{
		"pages/d.md": `---
schemaVersion: 1
title: D
live:
  - id: pdf
    os: { bucket: docs, object: hello.txt }
---
x
`,
	}
	ts, httpSrv, fix := newWiredTestServer(t, files)

	js, _ := fix.JetStream()
	store, err := js.CreateObjectStore(&nats.ObjectStoreConfig{Bucket: "docs"})
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("hello bytes")
	if _, err := store.PutBytes("hello.txt", payload); err != nil {
		t.Fatal(err)
	}

	resp := httpGet(t, ts, httpSrv, "/_/dl?page=/d&id=pdf")
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != string(payload) {
		t.Errorf("body = %q, want %q", body, payload)
	}
	if got := resp.Header.Get("Content-Disposition"); !strings.Contains(got, "hello.txt") {
		t.Errorf("Content-Disposition = %q", got)
	}
}

func TestReq_ReplyRoundTrip(t *testing.T) {
	files := map[string]string{
		"pages/r.md": `---
schemaVersion: 1
title: R
live:
  - id: search
    req: { subject: svc.echo }
---
x
`,
	}
	ts, httpSrv, fix := newWiredTestServer(t, files)

	sub, err := fix.Subscribe("svc.echo", func(m *nats.Msg) {
		_ = m.Respond(append([]byte("re:"), m.Data...))
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost,
		httpSrv.URL+"/_/req?page=/r&id=search", strings.NewReader("hi"))
	req.AddCookie(ts.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "re:hi" {
		t.Errorf("reply = %q, want re:hi", body)
	}
}

func TestPageRendersOSLinkWithPageParam(t *testing.T) {
	files := map[string]string{
		"pages/notes.md": `---
schemaVersion: 1
title: Notes
live:
  - id: pdf
    os: { bucket: docs, object: latest.pdf }
---

{{os-link id="pdf" label="Get"}}
`,
	}
	ts, httpSrv, fix := newWiredTestServer(t, files)

	js, _ := fix.JetStream()
	store, _ := js.CreateObjectStore(&nats.ObjectStoreConfig{Bucket: "docs"})
	if _, err := store.PutBytes("latest.pdf", []byte("pdf-bytes")); err != nil {
		t.Fatal(err)
	}

	resp := httpGet(t, ts, httpSrv, "/notes")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)
	if !strings.Contains(s, `href="/_/dl?page=%2Fnotes&id=pdf"`) {
		t.Errorf("os-link missing page=/notes injection: %s", s)
	}
}

func TestClassify_MissingRendersUnavailableBadge(t *testing.T) {
	// ClassMissing is exercised by probing a KV bucket that doesn't
	// exist. The shortcode that references it must be present in the
	// body for a badge to appear in the rendered HTML.
	files := map[string]string{
		"pages/p.md": `---
schemaVersion: 1
title: P
live:
  - id: nope
    kv: { bucket: nonexistent, key: x }
---

Status: {{kv-text id="nope" path="value"}}
`,
	}
	ts, httpSrv, _ := newWiredTestServer(t, files)
	resp := httpGet(t, ts, httpSrv, "/p")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "badge-unavailable") {
		t.Errorf("missing source should render unavailable badge: %s", body)
	}
}
