package server

import (
	"net/http"
	"strings"
	"testing"
)

func TestHandlePageRendersIndex(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/index.md": "# Hello\n",
	})
	w := ts.do(http.MethodGet, "/", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("Content-Type = %q", got)
	}
	body := w.Body.String()
	if !strings.Contains(body, "<h1>Hello</h1>") {
		t.Errorf("body missing rendered h1: %s", body)
	}
}

func TestHandlePageRendersNestedFile(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/foo/bar.md": "# bar\n",
	})
	w := ts.do(http.MethodGet, "/foo/bar", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "<h1>bar</h1>") {
		t.Errorf("missing rendered content: %s", w.Body.String())
	}
}

func TestHandlePageRendersNestedIndex(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/foo/index.md": "# foo-index\n",
	})
	w := ts.do(http.MethodGet, "/foo", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "<h1>foo-index</h1>") {
		t.Errorf("missing rendered content: %s", w.Body.String())
	}
}

func TestHandlePage404OnUnknown(t *testing.T) {
	ts := newTestServer(t, map[string]string{"pages/index.md": "# x"})
	w := ts.do(http.MethodGet, "/no-such-page", nil, true)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestHandlePageRedirectsTrailingSlash(t *testing.T) {
	ts := newTestServer(t, map[string]string{"pages/foo.md": "# foo"})
	w := ts.do(http.MethodGet, "/foo/", nil, true)
	if w.Code != http.StatusMovedPermanently {
		t.Fatalf("status = %d, want 301", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/foo" {
		t.Errorf("Location = %q, want /foo", loc)
	}
}

func TestHandlePageRejectsExplicitMDExtension(t *testing.T) {
	ts := newTestServer(t, map[string]string{"pages/foo.md": "# foo"})
	w := ts.do(http.MethodGet, "/foo.md", nil, true)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404 (.md should never be in URL)", w.Code)
	}
}

func TestHandlePageBadFrontmatterReturns500(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		// schemaVersion missing
		"pages/index.md": "---\ntitle: x\n---\n# hi\n",
	})
	w := ts.do(http.MethodGet, "/", nil, true)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("bad frontmatter status = %d, want 500", w.Code)
	}
}

func TestHandlePageInjectsPageParamForOSLink(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/notes.md": `---
schemaVersion: 1
title: Notes
live:
  - id: pdf
    os: { bucket: docs, object: latest.pdf }
---

{{os-link id="pdf" label="Get"}}
`,
	})
	// NATS unavailable in tests (no client wired) -> os-link renders a
	// status badge, not a download link. Switch to checking that the
	// injection function works in isolation.
	w := ts.do(http.MethodGet, "/notes", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	// transient badge expected (no NATS configured)
	if !strings.Contains(w.Body.String(), "badge-reconnecting") {
		t.Errorf("expected transient/reconnecting badge offline: %s", w.Body.String())
	}
}

func TestInjectPageParamRewrites(t *testing.T) {
	in := []byte(
		`<a href="/_/dl?id=pdf">Get</a>` +
			`<form method="post" action="/_/req?id=search"></form>`,
	)
	got := string(injectPageParam(in, "/foo/bar"))
	if !strings.Contains(got, `href="/_/dl?page=%2Ffoo%2Fbar&id=pdf"`) {
		t.Errorf("dl URL not rewritten: %s", got)
	}
	if !strings.Contains(got, `action="/_/req?page=%2Ffoo%2Fbar&id=search"`) {
		t.Errorf("req URL not rewritten: %s", got)
	}
}

func TestInjectPageParamLeavesOtherURLsAlone(t *testing.T) {
	in := []byte(`<a href="https://example.com/_/dl?id=pdf">external</a>`)
	got := string(injectPageParam(in, "/x"))
	// We only rewrite the literal `href="/_/dl?id=` prefix; an absolute
	// URL with the same query shape doesn't match.
	if !strings.Contains(got, `href="https://example.com/_/dl?id=pdf"`) {
		t.Errorf("external URL was rewritten: %s", got)
	}
}

// TestHandlePage_FooterIdentityTilePresent pins B1: every rendered page
// must include a <footer class="conn-identity"> tile. In offline mode
// (no NATS) the tile reads "offline"; with NATS it shows the resolved
// auth mode and connected URL. A regression would silently drop the
// tile and operators wouldn't notice without visual inspection.
func TestHandlePage_FooterIdentityTilePresent(t *testing.T) {
	ts := newTestServer(t, map[string]string{
		"pages/index.md": "# hi",
	})
	w := ts.do(http.MethodGet, "/", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `<footer class="conn-identity`) {
		t.Errorf("body missing footer identity tile:\n%s", body)
	}
	// newTestServer has no NATS wired -- expect the offline rendering.
	if !strings.Contains(body, "offline") {
		t.Errorf("expected offline mode in tile (no NATS configured):\n%s", body)
	}
}
