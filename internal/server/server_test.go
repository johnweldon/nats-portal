package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/johnweldon/nats-portal/internal/auth"
	"github.com/johnweldon/nats-portal/internal/content"
	"github.com/johnweldon/nats-portal/internal/render"
)

// testServer assembles a Server backed by an in-memory MapFS, ready
// to serve. The returned cookie has already been exchanged so callers
// can hit authenticated endpoints directly.
type testServer struct {
	*Server
	cookie *http.Cookie
}

func newTestServer(t *testing.T, files map[string]string) *testServer {
	t.Helper()
	mfs := fstest.MapFS{}
	for path, body := range files {
		mfs[path] = &fstest.MapFile{Data: []byte(body)}
	}
	// router calls fs.Sub(layered, "static"); ensure the dir exists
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

	srv := &Server{
		Layered:  layered,
		Watcher:  watcher,
		Renderer: render.NewRenderer(),
		Session:  session,
		ListenAt: "127.0.0.1:8080", // origin-check expects http://127.0.0.1:8080
	}
	return &testServer{Server: srv, cookie: cookie}
}

// do sends a request through the assembled handler. If withCookie is
// true, the test session cookie is attached.
func (ts *testServer) do(method, path string, body io.Reader, withCookie bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, body)
	if withCookie {
		r.AddCookie(ts.cookie)
	}
	w := httptest.NewRecorder()
	ts.Handler().ServeHTTP(w, r)
	return w
}

// strBody is a one-liner for body params on POSTs.
func strBody(s string) io.Reader { return bytes.NewReader([]byte(s)) }

// newRequest is a thin wrapper so tests can build a request and then
// add headers before sending it through the handler.
func newRequest(t *testing.T, method, path string, body io.Reader) *http.Request {
	t.Helper()
	return httptest.NewRequest(method, path, body)
}

// recorder is a one-line shorthand for httptest.NewRecorder.
func recorder() *httptest.ResponseRecorder { return httptest.NewRecorder() }
