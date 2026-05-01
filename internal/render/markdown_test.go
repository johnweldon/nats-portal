package render

import (
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/johnweldon/nats-portal/internal/natsclient"
)

func okClasses(ids ...string) Classes {
	c := Classes{}
	for _, id := range ids {
		c[id] = natsclient.ClassOK
	}
	return c
}

var (
	dataStarAny = regexp.MustCompile(`(?i)\sdata-[a-z-]+=`)
	onHandler   = regexp.MustCompile(`(?i)\son[a-z]+=`)
)

// hasAttrPrefix walks rendered HTML and reports whether any element has an
// attribute whose lowercase name begins with prefix.
func hasAttrPrefix(rendered, prefix string) bool {
	z := html.NewTokenizer(strings.NewReader(rendered))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return false
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		_, hasAttr := z.TagName()
		for hasAttr {
			var key, _ []byte
			key, _, hasAttr = z.TagAttr()
			if strings.HasPrefix(strings.ToLower(string(key)), prefix) {
				return true
			}
		}
	}
}

func TestRenderStripsDataStarFromAuthorBody(t *testing.T) {
	r := NewRenderer()
	in := []byte(`# title

This is <span data-on-click="alert(1)">danger</span> and
<a data-text="$x" href="https://example.com">a link</a>.

<form data-on-submit="@post('/x')"><input name="q"></form>
`)
	out, err := r.Render(in, nil)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	html := string(out.HTML)
	if dataStarAny.MatchString(html) {
		t.Fatalf("rendered HTML still contains data-* attributes: %s", html)
	}
	if onHandler.MatchString(html) {
		t.Fatalf("rendered HTML still contains on* event handlers: %s", html)
	}
}

func TestRenderShortcodeBindingsSurvive(t *testing.T) {
	r := NewRenderer()
	in := []byte(`---
schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
---

Updated: {{kv-text id="notes" path="updated"}}
`)
	out, err := r.Render(in, okClasses("notes"))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(string(out.HTML), `data-text="$notes.updated"`) {
		t.Fatalf("shortcode binding stripped or missing: %s", out.HTML)
	}
}

func TestRenderShortcodeAndAuthorContentDistinct(t *testing.T) {
	// author tries to inject data-text in body; should be stripped.
	// shortcode in same body should retain its data-text.
	r := NewRenderer()
	in := []byte(`---
schemaVersion: 1
title: t
live:
  - id: x
    kv: { bucket: a, key: b }
---

Author: <span data-text="$evil.x">x</span>
Shortcode: {{kv-text id="x" path="value"}}
`)
	out, err := r.Render(in, okClasses("x"))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	html := string(out.HTML)
	if strings.Contains(html, `data-text="$evil.x"`) {
		t.Fatal("author data-text survived sanitizer")
	}
	if !strings.Contains(html, `data-text="$x.value"`) {
		t.Fatal("shortcode data-text was stripped (should have survived)")
	}
}

func TestRenderHonorsCodeFences(t *testing.T) {
	r := NewRenderer()
	in := []byte("# t\n\n```go\nfmt.Println(\"hi\")\n```\n")
	out, err := r.Render(in, nil)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(string(out.HTML), `<pre`) {
		t.Errorf("expected <pre>: %s", out.HTML)
	}
}

func TestRenderEmptyFrontmatterOK(t *testing.T) {
	r := NewRenderer()
	in := []byte("# just markdown\n\nnothing fancy.\n")
	out, err := r.Render(in, nil)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if out.Frontmatter == nil {
		t.Fatal("Frontmatter should be non-nil even for no-frontmatter pages")
	}
	if !strings.Contains(string(out.HTML), "<h1>just markdown</h1>") {
		t.Errorf("expected h1: %s", out.HTML)
	}
}

// Property: for arbitrary author markdown, the rendered output never
// contains data-on-* attributes (the most dangerous Datastar binding).
func FuzzSanitizerNoDataOnAttrs(f *testing.F) {
	seeds := [][]byte{
		[]byte(`<div data-on-click="x">hi</div>`),
		[]byte(`<a onclick="alert(1)">x</a>`),
		[]byte("# md `data-on-load=\"x\"` more"),
		[]byte("plain text"),
		[]byte("<script>alert(1)</script>"),
	}
	for _, s := range seeds {
		f.Add(s)
	}
	r := NewRenderer()
	f.Fuzz(func(t *testing.T, body []byte) {
		out, err := r.Render(body, nil)
		if err != nil {
			return // malformed -> error is fine, just don't panic
		}
		if hasAttrPrefix(string(out.HTML), "data-on-") {
			t.Fatalf("sanitizer let through data-on-* attribute for input %q -> %s",
				body, out.HTML)
		}
	})
}
