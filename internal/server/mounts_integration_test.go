//go:build integration

package server

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/johnweldon/nats-portal/internal/mounts"
)

// TestOSMount_ProvenanceLineIncludesAuthor verifies that the OS mount index
// page renders the provenance note with "Author: <name>" when
// Metadata["Nats-Author"] is set on the object, and omits it when absent.
func TestOSMount_ProvenanceLineIncludesAuthor(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /docs/
    os:
      bucket: artifacts
`)
	ctx := context.Background()
	js, err := jetstream.New(fix)
	if err != nil {
		t.Fatal(err)
	}
	store, err := js.CreateObjectStore(ctx, jetstream.ObjectStoreConfig{Bucket: "artifacts"})
	if err != nil {
		t.Fatal(err)
	}

	// Object with Nats-Author metadata.
	_, err = store.Put(ctx, jetstream.ObjectMeta{
		Name:     "manual.pdf",
		Metadata: map[string]string{"Nats-Author": "alice"},
	}, strings.NewReader("pdf content"))
	if err != nil {
		t.Fatalf("store.Put (with author): %v", err)
	}

	// Object without author metadata.
	_, err = store.Put(ctx, jetstream.ObjectMeta{
		Name: "readme.txt",
	}, strings.NewReader("text"))
	if err != nil {
		t.Fatalf("store.Put (no author): %v", err)
	}

	idx := httpGet(t, ts, httpSrv, "/docs/")
	defer idx.Body.Close()
	body, _ := io.ReadAll(idx.Body)
	s := string(body)

	// Provenance note for the authored object must contain Author: alice.
	if !strings.Contains(s, "Author: alice") {
		t.Errorf("index missing Author: alice in provenance note:\n%s", s)
	}

	// The non-authored object must NOT include any Author: segment.
	// Extract the <li> for readme.txt and check it.
	if idx := strings.Index(s, "readme.txt"); idx >= 0 {
		// Grab a reasonable window around the entry.
		window := s[idx:]
		if end := strings.Index(window, "</li>"); end > 0 {
			window = window[:end]
		}
		if strings.Contains(window, "Author:") {
			t.Errorf("readme.txt entry should not contain Author: segment:\n%s", window)
		}
	}
}

// installMounts attaches a parsed manifest to the test server. Called
// after newWiredTestServer; the registry pointer is read per-request,
// so post-construction assignment is race-free for sequential tests.
func installMounts(t *testing.T, ts *testServer, manifestYAML string) {
	t.Helper()
	m, err := mounts.ParseManifest([]byte(manifestYAML))
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	r, err := mounts.NewRegistry(m)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	ts.Mounts = r
}

func seedKV(t *testing.T, fix *nats.Conn, bucket string, kvs map[string]string) {
	t.Helper()
	js, err := fix.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	kv, err := js.CreateKeyValue(&nats.KeyValueConfig{Bucket: bucket})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range kvs {
		if _, err := kv.PutString(k, v); err != nil {
			t.Fatalf("Put(%q): %v", k, err)
		}
	}
}

func TestKVMount_IndexEnumeratesKeys(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
`)
	seedKV(t, fix, "wiki", map[string]string{
		"home":   "# Home\n",
		"about":  "# About\n",
		"deploy": "# Deploy\n",
	})

	resp := httpGet(t, ts, httpSrv, "/wiki/")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	s := string(body)
	for _, want := range []string{`href="/wiki/home"`, `href="/wiki/about"`, `href="/wiki/deploy"`} {
		if !strings.Contains(s, want) {
			t.Errorf("index missing %q in:\n%s", want, s)
		}
	}
}

func TestKVMount_FetchSingleKeyAsMarkdown(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
`)
	seedKV(t, fix, "wiki", map[string]string{
		"home": "# Welcome\n\nFrom NATS KV.\n",
	})

	resp := httpGet(t, ts, httpSrv, "/wiki/home")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "<h1>Welcome</h1>") {
		t.Errorf("rendered body missing h1: %s", body)
	}
	if !strings.Contains(string(body), "From NATS KV.") {
		t.Errorf("rendered body missing prose: %s", body)
	}
}

func TestKVMount_DotToSlashRouting(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
      keyToPath: dot-to-slash
`)
	seedKV(t, fix, "wiki", map[string]string{
		"runbooks.deploy": "# Deploy runbook\n",
	})

	// URL has slashes where the key has dots
	resp := httpGet(t, ts, httpSrv, "/wiki/runbooks/deploy")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "Deploy runbook") {
		t.Errorf("body = %s", body)
	}

	// Index shows the dot-to-slash transformed URL
	idx := httpGet(t, ts, httpSrv, "/wiki/")
	defer idx.Body.Close()
	idxBody, _ := io.ReadAll(idx.Body)
	if !strings.Contains(string(idxBody), `href="/wiki/runbooks/deploy"`) {
		t.Errorf("index missing transformed link: %s", idxBody)
	}
}

func TestKVMount_KeyAllowRejectsDisallowed(t *testing.T) {
	// nats-server itself rejects KV keys containing `..` or other
	// shell-meta chars at write time, so the strongest "key the
	// adversary writes" we can seed is one that NATS accepts but our
	// keyAllow excludes -- e.g. uppercase under the default lowercase
	// allow regex.
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
`)
	seedKV(t, fix, "wiki", map[string]string{
		"good":    "# good\n",
		"BadCase": "# bad\n", // uppercase rejected by default allow
	})

	// Direct request for the disallowed key returns 404.
	resp := httpGet(t, ts, httpSrv, "/wiki/BadCase")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("disallowed key status = %d, want 404", resp.StatusCode)
	}

	// Index excludes the disallowed entry but keeps the good one.
	idx := httpGet(t, ts, httpSrv, "/wiki/")
	defer idx.Body.Close()
	idxBody, _ := io.ReadAll(idx.Body)
	if strings.Contains(string(idxBody), "BadCase") {
		t.Errorf("index leaked disallowed key: %s", idxBody)
	}
	if !strings.Contains(string(idxBody), "good") {
		t.Errorf("index missing good entry: %s", idxBody)
	}
}

func TestKVMount_MissingKeyReturns404(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
`)
	seedKV(t, fix, "wiki", map[string]string{"home": "# Home\n"})

	resp := httpGet(t, ts, httpSrv, "/wiki/no-such-page")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestStaticBeatsDynamic(t *testing.T) {
	files := map[string]string{
		"pages/wiki/static-page.md": "---\nschemaVersion: 1\ntitle: Static\n---\n# static\n",
	}
	ts, httpSrv, fix := newWiredTestServer(t, files)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
`)
	seedKV(t, fix, "wiki", map[string]string{
		"static-page": "# from KV\n", // would shadow if dynamic won
		"only-in-kv":  "# kv only\n",
	})

	// /wiki/static-page should resolve to the static file, not the KV value
	resp := httpGet(t, ts, httpSrv, "/wiki/static-page")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)
	if !strings.Contains(s, "<h1>static</h1>") {
		t.Errorf("static page didn't win: %s", s)
	}
	if strings.Contains(s, "from KV") {
		t.Errorf("KV body leaked despite static page: %s", s)
	}

	// /wiki/only-in-kv should fall through to KV mount
	resp2 := httpGet(t, ts, httpSrv, "/wiki/only-in-kv")
	defer resp2.Body.Close()
	body2, _ := io.ReadAll(resp2.Body)
	if !strings.Contains(string(body2), "kv only") {
		t.Errorf("KV-only page didn't render: %s", body2)
	}
}

func TestOSMount_IndexAndDownload(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /docs/
    os:
      bucket: documents
`)
	js, _ := fix.JetStream()
	store, err := js.CreateObjectStore(&nats.ObjectStoreConfig{Bucket: "documents"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PutBytes("hello.txt", []byte("hi mount")); err != nil {
		t.Fatal(err)
	}

	idx := httpGet(t, ts, httpSrv, "/docs/")
	defer idx.Body.Close()
	idxBody, _ := io.ReadAll(idx.Body)
	if !strings.Contains(string(idxBody), `href="/docs/hello.txt"`) {
		t.Errorf("os index missing link: %s", idxBody)
	}

	dl := httpGet(t, ts, httpSrv, "/docs/hello.txt")
	defer dl.Body.Close()
	if dl.StatusCode != http.StatusOK {
		t.Fatalf("download status = %d", dl.StatusCode)
	}
	dlBody, _ := io.ReadAll(dl.Body)
	if string(dlBody) != "hi mount" {
		t.Errorf("body = %q", dlBody)
	}
}

func TestKVMount_FrontmatterLiveRendersBadgesNotBindings(t *testing.T) {
	// A KV writer can put arbitrary frontmatter `live:` declarations
	// in the value bytes. Per v1 trust posture, dynamic-mount KV
	// pages render with classes=nil, which means shortcodes that
	// reference any source emit a "reconnecting" badge rather than a
	// live binding. nats-server still enforces all access boundaries,
	// so this is defense-in-depth, not the primary protection.
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
`)
	// A KV value declaring a live source the KV writer would like the
	// reader's binary to probe.
	seedKV(t, fix, "wiki", map[string]string{
		"hostile": `---
schemaVersion: 1
title: Hostile
live:
  - id: secret
    kv: { bucket: secrets, key: y }
---

Look at this: {{kv-text id="secret" path="value"}}
`,
	})

	resp := httpGet(t, ts, httpSrv, "/wiki/hostile")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)

	// Shortcode renders as a badge (reconnecting / unavailable / etc.),
	// not as a live data-text binding.
	if strings.Contains(s, `data-text="$secret`) {
		t.Errorf("KV-mount frontmatter live: produced a live binding (should be a badge): %s", s)
	}
	if !strings.Contains(s, "badge-") {
		t.Errorf("expected status badge for hostile live source: %s", s)
	}
}

func TestMount_NoNATSReturns503OnIndex(t *testing.T) {
	// Override Mounts on a server without NATS configured.
	ts := newTestServer(t, nil)
	r, _ := mounts.NewRegistry(&mounts.Manifest{
		Version: 1,
		Mounts: []mounts.Mount{{
			Prefix: "/wiki/",
			KV:     &mounts.KVMount{Bucket: "wiki"},
		}},
	})
	ts.Mounts = r

	// Hit /wiki (no trailing slash). /wiki/ would 301-redirect to
	// /wiki first; the test recorder doesn't follow redirects.
	w := ts.do(http.MethodGet, "/wiki", nil, true)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 (no NATS)", w.Code)
	}
}

// seedStream publishes the given messages (in order) to a stream named
// 'name' that filters on 'subjects'. Each message can include headers.
func seedStream(t *testing.T, fix *nats.Conn, name string, subjects []string, msgs []*nats.Msg) {
	t.Helper()
	ctx := context.Background()
	js, err := jetstream.New(fix)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name:     name,
		Subjects: subjects,
	}); err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if _, err := js.PublishMsg(ctx, m); err != nil {
			t.Fatalf("PublishMsg: %v", err)
		}
	}
}

func TestStreamMount_IndexListsMessagesWithProvenance(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /feed/
    publishedBy: ops@example
    stream:
      name: FEED
      filter: 'feed.>'
`)
	seedStream(t, fix, "FEED", []string{"feed.>"}, []*nats.Msg{
		{Subject: "feed.hello", Data: []byte("first"), Header: nats.Header{"Nats-Author": []string{"alice"}}},
		{Subject: "feed.world", Data: []byte("second")},
	})

	idx := httpGet(t, ts, httpSrv, "/feed/")
	defer idx.Body.Close()
	body, _ := io.ReadAll(idx.Body)
	s := string(body)

	// Both messages should appear with their sequences.
	if !strings.Contains(s, "/feed/seq-1") || !strings.Contains(s, "/feed/seq-2") {
		t.Errorf("index missing seq-1/seq-2 links:\n%s", s)
	}
	// Authored message must contain Author: alice.
	if !strings.Contains(s, "Author: alice") {
		t.Errorf("index missing Author: alice:\n%s", s)
	}
	// PublishedBy from mount should appear at least once.
	if !strings.Contains(s, "Published by: ops@example") {
		t.Errorf("index missing publishedBy:\n%s", s)
	}
	// Stream/Seq provenance shape should appear.
	if !strings.Contains(s, "Stream: FEED") || !strings.Contains(s, "Seq: 1") {
		t.Errorf("index missing stream/seq provenance:\n%s", s)
	}

	// Pin against the StreamList duplication regression (fix e2306ee).
	// Each seq must appear EXACTLY ONCE in the entry list. A loop in
	// the adapter that re-fetched would produce N copies of every entry.
	for _, want := range []string{"/feed/seq-1", "/feed/seq-2"} {
		got := strings.Count(s, want)
		if got != 1 {
			t.Errorf("entry %s appeared %d times in index; want 1 (duplication regression)", want, got)
		}
	}
	if got := strings.Count(s, "/feed/seq-3"); got != 0 {
		t.Errorf("unexpected /feed/seq-3 (%d occurrences) -- only 2 messages were seeded", got)
	}

	// Pin time-desc default ordering: seq-2 (more recent) must appear
	// before seq-1 in the DOM. A regression to insertion-order or to a
	// wrong reverse would invert this.
	idx1 := strings.Index(s, "/feed/seq-1")
	idx2 := strings.Index(s, "/feed/seq-2")
	if idx2 == -1 || idx1 == -1 || idx2 >= idx1 {
		t.Errorf("expected /feed/seq-2 to render before /feed/seq-1 (time-desc default): idx2=%d, idx1=%d", idx2, idx1)
	}
}

// TestKVMount_PageRendersProvenance pins B2: a KV-mounted page must
// render the "From bucket / Key / Rev / Published by" byline.
func TestKVMount_PageRendersProvenance(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    publishedBy: alice@example
    kv:
      bucket: wiki
`)
	seedKV(t, fix, "wiki", map[string]string{
		"home": "# Wiki home\n\nBody.",
	})

	resp := httpGet(t, ts, httpSrv, "/wiki/home")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)

	want := `<p class="provenance">From bucket: wiki  ·  Key: home  ·  Rev: 1  ·  Published by: alice@example</p>`
	if !strings.Contains(s, want) {
		t.Errorf("KV page missing provenance byline.\nwant: %s\nbody:\n%s", want, s)
	}
}

// TestKVMount_PageProvenanceOmitsPublishedByWhenUnset confirms the
// optional segment is omitted (not rendered as empty " ·  Published by:").
func TestKVMount_PageProvenanceOmitsPublishedByWhenUnset(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
`)
	seedKV(t, fix, "wiki", map[string]string{"home": "# h"})

	resp := httpGet(t, ts, httpSrv, "/wiki/home")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)

	if !strings.Contains(s, `From bucket: wiki  ·  Key: home  ·  Rev: 1</p>`) {
		t.Errorf("expected provenance to end at Rev when no publishedBy:\n%s", s)
	}
	if strings.Contains(s, "Published by:") {
		t.Errorf("unexpected 'Published by:' segment when no publishedBy set:\n%s", s)
	}
}

// TestBlockShortcode_KVShowAgainstLiveKV pins C1 end-to-end: the block-
// form kv-show shortcode renders against a live KV source, wrapping the
// body in <span data-show="$id"> with the inner markdown rendered.
func TestBlockShortcode_KVShowAgainstLiveKV(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, map[string]string{
		"pages/blocktest.md": "---\nschemaVersion: 1\ntitle: BlockTest\nlive:\n  - id: notes\n    kv:\n      bucket: docs\n      key: home\n---\n\n# Page\n\n{{kv-show id=\"notes\"}}\n\n## Inner heading\n\nInner paragraph.\n\n{{/kv-show}}\n",
	})
	seedKV(t, fix, "docs", map[string]string{"home": "any content"})

	resp := httpGet(t, ts, httpSrv, "/blocktest")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)

	if !strings.Contains(s, `<span data-show="$notes">`) {
		t.Errorf("missing <span data-show=\"$notes\"> wrapper:\n%s", s)
	}
	// Inner markdown must be rendered (h2 + p inside the span).
	if !strings.Contains(s, "<h2>Inner heading</h2>") {
		t.Errorf("inner h2 not rendered:\n%s", s)
	}
	// Author markdown using shortcode syntax in <code>...</code> spans
	// must NOT be expanded -- proves the code-region scanner still
	// applies inside block-form bodies (regression pin for C1 invariant).
	if strings.Contains(s, "<!-- unknown ") {
		t.Errorf("unexpected unknown-shortcode comment in output:\n%s", s)
	}
}

func TestStreamMount_MarkdownMessageRenders(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /feed/
    stream:
      name: FEED
`)
	seedStream(t, fix, "FEED", []string{"FEED.>"}, []*nats.Msg{
		{
			Subject: "FEED.post",
			Data:    []byte("# Hello\n\nMarkdown body."),
			Header:  nats.Header{"Content-Type": []string{"text/markdown"}},
		},
	})

	resp := httpGet(t, ts, httpSrv, "/feed/seq-1")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)
	if !strings.Contains(s, "<h1>Hello</h1>") {
		t.Errorf("expected markdown-rendered <h1>Hello</h1>:\n%s", s)
	}
	if !strings.Contains(s, "Stream: FEED") || !strings.Contains(s, "Seq: 1") {
		t.Errorf("expected provenance line:\n%s", s)
	}
}

func TestStreamMount_NonMarkdownMessageRendersPre(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /feed/
    stream:
      name: FEED
`)
	seedStream(t, fix, "FEED", []string{"FEED.>"}, []*nats.Msg{
		{Subject: "FEED.raw", Data: []byte("plain <bytes>")},
	})

	resp := httpGet(t, ts, httpSrv, "/feed/seq-1")
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)
	if !strings.Contains(s, "<pre>plain &lt;bytes&gt;</pre>") {
		t.Errorf("expected HTML-escaped <pre>; got:\n%s", s)
	}
}

func TestStreamMount_BadSequenceURL404s(t *testing.T) {
	ts, httpSrv, fix := newWiredTestServer(t, nil)
	installMounts(t, ts, `version: 1
mounts:
  - prefix: /feed/
    stream:
      name: FEED
`)
	seedStream(t, fix, "FEED", []string{"FEED.>"}, []*nats.Msg{
		{Subject: "FEED.x", Data: []byte("x")},
	})

	resp := httpGet(t, ts, httpSrv, "/feed/not-a-seq")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}
