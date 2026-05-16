package render

import (
	"strings"
	"testing"

	"github.com/johnweldon/nats-portal/internal/natsclient"
)

func mustParse(t *testing.T, src string) *Frontmatter {
	t.Helper()
	fm, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return fm
}

// allOK returns a Classes map marking every declared source as ok.
func allOK(fm *Frontmatter) Classes {
	out := Classes{}
	for _, s := range fm.Live {
		out[s.ID] = natsclient.ClassOK
	}
	return out
}

func TestExpandUnknownShortcode(t *testing.T) {
	r := NewShortcodeRegistry()
	out, holders, err := r.Expand([]byte(`pre {{nope id="x"}} post`), &Frontmatter{}, nil)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0 for unknown shortcode", len(holders))
	}
	if !strings.Contains(string(out), "unknown shortcode: nope") {
		t.Errorf("unknown shortcode output missing comment: %s", out)
	}
}

func TestKVTextShortcodeReferencesDeclaredSource(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
`)
	r := NewShortcodeRegistry()
	body := []byte(`Updated: {{kv-text id="notes" path="updated"}}`)
	out, holders, err := r.Expand(body, fm, allOK(fm))
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(holders) != 1 {
		t.Fatalf("holders = %d, want 1", len(holders))
	}
	final := Substitute(out, holders)
	if !strings.Contains(string(final), `data-text="$notes.updated"`) {
		t.Errorf("final missing data-text binding: %s", final)
	}
}

func TestKVTextShortcodeRendersBadgeWhenNotOK(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
`)
	r := NewShortcodeRegistry()
	body := []byte(`Updated: {{kv-text id="notes" path="updated"}}`)
	classes := Classes{"notes": natsclient.ClassDenied}
	out, holders, _ := r.Expand(body, fm, classes)
	final := Substitute(out, holders)
	if strings.Contains(string(final), `data-text=`) {
		t.Errorf("denied class should NOT emit binding: %s", final)
	}
	if !strings.Contains(string(final), `badge-restricted`) {
		t.Errorf("denied class should emit restricted badge: %s", final)
	}
}

func TestKVTextShortcodeFailsClosedOnUndeclaredID(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: known
    kv: { bucket: a, key: b }
`)
	r := NewShortcodeRegistry()
	body := []byte(`{{kv-text id="unknown" path="x"}}`)
	out, holders, err := r.Expand(body, fm, allOK(fm))
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0 for failed shortcode", len(holders))
	}
	if !strings.Contains(string(out), "not declared") {
		t.Errorf("error comment missing: %s", out)
	}
}

func TestKVTextShortcodeFailsClosedOnMissingID(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: x
    kv: { bucket: a, key: b }
`)
	r := NewShortcodeRegistry()
	body := []byte(`{{kv-text path="x"}}`)
	_, holders, _ := r.Expand(body, fm, allOK(fm))
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0", len(holders))
	}
}

func TestKVTextShortcodeFailsOnWrongKind(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: x
    os: { bucket: a, object: b }
`)
	r := NewShortcodeRegistry()
	out, holders, _ := r.Expand([]byte(`{{kv-text id="x"}}`), fm, allOK(fm))
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0", len(holders))
	}
	if !strings.Contains(string(out), "not a kv source") {
		t.Errorf("expected wrong-kind error: %s", out)
	}
}

func TestOSLinkShortcodeRendersDownloadLink(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: pdf
    os: { bucket: a, object: latest.pdf }
`)
	r := NewShortcodeRegistry()
	body := []byte(`{{os-link id="pdf" label="Get it"}}`)
	out, holders, _ := r.Expand(body, fm, allOK(fm))
	final := Substitute(out, holders)
	if !strings.Contains(string(final), `href="/_/dl?id=pdf"`) {
		t.Errorf("missing dl href: %s", final)
	}
	if !strings.Contains(string(final), `>Get it<`) {
		t.Errorf("missing label: %s", final)
	}
}

func TestReqFormShortcodeRendersForm(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: search
    req: { subject: catalog.search }
`)
	r := NewShortcodeRegistry()
	body := []byte(`{{req-form id="search" fields="q" submit="Go"}}`)
	out, holders, _ := r.Expand(body, fm, allOK(fm))
	final := Substitute(out, holders)
	s := string(final)
	if !strings.Contains(s, `method="post"`) {
		t.Errorf("missing method=post: %s", s)
	}
	if !strings.Contains(s, `action="/_/req?id=search"`) {
		t.Errorf("missing action URL: %s", s)
	}
	if !strings.Contains(s, `<input name="q"`) {
		t.Errorf("missing input: %s", s)
	}
	if !strings.Contains(s, `>Go<`) {
		t.Errorf("missing submit label: %s", s)
	}
	if strings.Contains(s, `data-on-submit`) || strings.Contains(s, `data-bind-`) {
		t.Errorf("v1 form should not emit Datastar bindings: %s", s)
	}
}

func TestNilClassesRendersAsTransient(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: a, key: b }
`)
	r := NewShortcodeRegistry()
	body := []byte(`{{kv-text id="notes"}}`)
	out, holders, _ := r.Expand(body, fm, nil)
	final := Substitute(out, holders)
	if !strings.Contains(string(final), `badge-reconnecting`) {
		t.Errorf("nil classes should treat as transient/reconnecting: %s", final)
	}
}

// --- block shortcode (kv-show) tests ---

// nopRenderBody is a minimal renderBody that passes markdown through
// unchanged (no goldmark) for tests that only care about the wrapping.
func nopRenderBody(md []byte) ([]byte, error) { return md, nil }

func TestKVShowBlockEmitsDataShow(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
`)
	r := NewShortcodeRegistry()
	body := []byte(`{{kv-show id="notes"}}This block is hidden when notes is empty.{{/kv-show}}`)
	out, holders, err := r.ExpandAll(body, fm, allOK(fm), nopRenderBody)
	if err != nil {
		t.Fatalf("ExpandAll: %v", err)
	}
	if len(holders) != 1 {
		t.Fatalf("holders = %d, want 1", len(holders))
	}
	final := Substitute(out, holders)
	s := string(final)
	if !strings.Contains(s, `data-show="$notes"`) {
		t.Errorf("missing data-show binding: %s", s)
	}
	if !strings.Contains(s, "This block is hidden") {
		t.Errorf("body content missing: %s", s)
	}
}

func TestKVShowBlockRendersBadgeWhenNotOK(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
`)
	r := NewShortcodeRegistry()
	body := []byte(`{{kv-show id="notes"}}hidden content{{/kv-show}}`)
	classes := Classes{"notes": natsclient.ClassDenied}
	out, holders, err := r.ExpandAll(body, fm, classes, nopRenderBody)
	if err != nil {
		t.Fatalf("ExpandAll: %v", err)
	}
	final := Substitute(out, holders)
	s := string(final)
	if strings.Contains(s, `data-show=`) {
		t.Errorf("denied class should NOT emit data-show: %s", s)
	}
	if !strings.Contains(s, "badge-restricted") {
		t.Errorf("denied class should emit restricted badge: %s", s)
	}
}

func TestKVShowBlockFailsClosedOnUnknownID(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: known
    kv: { bucket: a, key: b }
`)
	r := NewShortcodeRegistry()
	body := []byte(`{{kv-show id="unknown"}}body{{/kv-show}}`)
	out, holders, err := r.ExpandAll(body, fm, allOK(fm), nopRenderBody)
	if err != nil {
		t.Fatalf("ExpandAll: %v", err)
	}
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0 for unknown id", len(holders))
	}
	if !strings.Contains(string(out), "unknown block source") {
		t.Errorf("missing unknown-block comment: %s", out)
	}
}

func TestKVShowBlockMismatchedPairFailsClosed(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: a, key: b }
`)
	r := NewShortcodeRegistry()
	// Opener with no closer.
	body := []byte(`{{kv-show id="notes"}}no closer here`)
	out, holders, err := r.ExpandAll(body, fm, allOK(fm), nopRenderBody)
	if err != nil {
		t.Fatalf("ExpandAll: %v", err)
	}
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0 for mismatched pair", len(holders))
	}
	// Opener should survive as literal (no expansion) since it was
	// unmatched; inline pass then catches it as an unmatched block opener
	// and emits an unknown-block comment.
	if !strings.Contains(string(out), "unknown block source") {
		t.Errorf("unmatched opener should emit unknown-block comment: %s", out)
	}
}

func TestKVShowBlockInsideFencedCodePreservedLiterally(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: a, key: b }
`)
	r := NewShortcodeRegistry()
	body := []byte("```markdown\n{{kv-show id=\"notes\"}}body{{/kv-show}}\n```\n")
	out, holders, err := r.ExpandAll(body, fm, allOK(fm), nopRenderBody)
	if err != nil {
		t.Fatalf("ExpandAll: %v", err)
	}
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0: block inside fenced code must not expand", len(holders))
	}
	if !strings.Contains(string(out), `{{kv-show id="notes"}}`) {
		t.Errorf("block opener inside fenced code should survive literally: %s", out)
	}
}

func TestKVShowBlockInsideInlineCodePreservedLiterally(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: a, key: b }
`)
	r := NewShortcodeRegistry()
	body := []byte("Use `{{kv-show id=\"notes\"}}body{{/kv-show}}` in your page.")
	out, holders, err := r.ExpandAll(body, fm, allOK(fm), nopRenderBody)
	if err != nil {
		t.Fatalf("ExpandAll: %v", err)
	}
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0: block inside inline code must not expand", len(holders))
	}
	if !strings.Contains(string(out), `{{kv-show id="notes"}}`) {
		t.Errorf("block opener inside inline code should survive literally: %s", out)
	}
}

func TestNestedKVShowBlocksRejectedFailClosed(t *testing.T) {
	// Nested block openers: outer matches first closer; inner opener has
	// no remaining closer and is treated as literal text, which the
	// inline pass then catches and emits an unknown-block comment for.
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: a
    kv: { bucket: x, key: y }
  - id: b
    kv: { bucket: x, key: z }
`)
	r := NewShortcodeRegistry()
	// Two closers present; outer opener consumes the first.
	body := []byte(`{{kv-show id="a"}}outer {{kv-show id="b"}}inner{{/kv-show}}{{/kv-show}}`)
	out, holders, err := r.ExpandAll(body, fm, allOK(fm), nopRenderBody)
	if err != nil {
		t.Fatalf("ExpandAll: %v", err)
	}
	// Outer block matches a→first closer; inner opener falls inside outer
	// body range and is skipped. Second closer is unmatched. Result: one
	// placeholder for the outer block; inner opener+body rendered as text.
	final := string(Substitute(out, holders))
	if !strings.Contains(final, `data-show="$a"`) {
		t.Errorf("outer block should still produce data-show: %s", final)
	}
	// The inner opener inside the body should appear as literal markdown
	// text inside the outer span (not expanded), since the inner opener
	// was inside the outer body range when ExpandBlocks ran.
	if strings.Contains(final, `data-show="$b"`) {
		t.Errorf("nested inner block should NOT produce a data-show binding: %s", final)
	}
}

func TestKVShowBlockViaFullRenderer(t *testing.T) {
	// End-to-end: verify data-show survives goldmark + sanitizer via
	// the placeholder mechanism, and that author-supplied data-show
	// in the same page is stripped.
	r := NewRenderer()
	in := []byte(`---
schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
---

{{kv-show id="notes"}}This content is gated.{{/kv-show}}

Author attempt: <span data-show="$evil">not allowed</span>
`)
	out, err := r.Render(in, okClasses("notes"))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	s := string(out.HTML)
	if !strings.Contains(s, `data-show="$notes"`) {
		t.Errorf("shortcode data-show missing: %s", s)
	}
	if strings.Contains(s, `data-show="$evil"`) {
		t.Errorf("author data-show should be stripped: %s", s)
	}
}

func TestParseAttrsHandlesQuotedAndBare(t *testing.T) {
	got := parseAttrs(` id="hello world" key=plain other-thing="a"`)
	if got["id"] != "hello world" {
		t.Errorf("id = %q", got["id"])
	}
	if got["key"] != "plain" {
		t.Errorf("key = %q", got["key"])
	}
	if got["other-thing"] != "a" {
		t.Errorf("other-thing = %q", got["other-thing"])
	}
}
