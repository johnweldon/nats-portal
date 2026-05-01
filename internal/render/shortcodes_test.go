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
