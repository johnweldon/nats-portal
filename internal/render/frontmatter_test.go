package render

import (
	"strings"
	"testing"
)

func TestSplitFrontmatterPresent(t *testing.T) {
	in := []byte("---\ntitle: x\n---\n# body\n")
	fm, body, err := SplitFrontmatter(in)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if string(fm) != "title: x" {
		t.Errorf("fm = %q", fm)
	}
	if string(body) != "# body\n" {
		t.Errorf("body = %q", body)
	}
}

func TestSplitFrontmatterAbsent(t *testing.T) {
	in := []byte("# body only\n")
	fm, body, err := SplitFrontmatter(in)
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if len(fm) != 0 {
		t.Errorf("fm = %q, want empty", fm)
	}
	if string(body) != "# body only\n" {
		t.Errorf("body = %q", body)
	}
}

func TestSplitFrontmatterUnclosed(t *testing.T) {
	in := []byte("---\ntitle: x\nno close\n")
	_, _, err := SplitFrontmatter(in)
	if err == nil {
		t.Fatal("want error on unclosed frontmatter")
	}
}

func TestParseEmpty(t *testing.T) {
	fm, err := Parse(nil)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if fm == nil {
		t.Fatal("expected non-nil empty Frontmatter")
	}
}

func TestParseRequiresSchemaVersion(t *testing.T) {
	_, err := Parse([]byte("title: missing schema\n"))
	if err == nil || !strings.Contains(err.Error(), "schemaVersion") {
		t.Fatalf("want schemaVersion error, got %v", err)
	}
}

func TestParseRejectsUnknownTopLevel(t *testing.T) {
	yaml := "schemaVersion: 1\ntitle: t\nbogus: 1\n"
	_, err := Parse([]byte(yaml))
	if err == nil {
		t.Fatal("want error for unknown top-level field 'bogus'")
	}
}

func TestParseValidLiveKV(t *testing.T) {
	yaml := `schemaVersion: 1
title: Page
live:
  - id: notes
    kv: { bucket: docs, key: release-notes }
`
	fm, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	src := fm.FindSource("notes")
	if src == nil || src.KV == nil {
		t.Fatalf("FindSource notes = %+v", src)
	}
	if src.KV.Bucket != "docs" || src.KV.Key != "release-notes" {
		t.Errorf("kv = %+v", src.KV)
	}
	if !src.KV.IsWatch() {
		t.Error("Watch should default to true")
	}
}

func TestParseRejectsDuplicateID(t *testing.T) {
	yaml := `schemaVersion: 1
title: Page
live:
  - id: same
    kv: { bucket: a, key: b }
  - id: same
    kv: { bucket: c, key: d }
`
	_, err := Parse([]byte(yaml))
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("want duplicate id error, got %v", err)
	}
}

func TestParseRejectsMultipleKindsOnOneSource(t *testing.T) {
	yaml := `schemaVersion: 1
title: Page
live:
  - id: x
    kv: { bucket: a, key: b }
    os: { bucket: c, object: d }
`
	_, err := Parse([]byte(yaml))
	if err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("want one-of error, got %v", err)
	}
}

func TestParseRejectsZeroKinds(t *testing.T) {
	yaml := `schemaVersion: 1
title: Page
live:
  - id: x
`
	_, err := Parse([]byte(yaml))
	if err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("want one-of error, got %v", err)
	}
}

func TestParseValidLiveStream(t *testing.T) {
	yaml := `schemaVersion: 1
title: Page
live:
  - id: feed
    stream: { name: FEED, filter: 'a.>' }
`
	fm, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if fm.Live[0].Stream == nil || fm.Live[0].Stream.Name != "FEED" {
		t.Fatalf("Stream not parsed: %+v", fm.Live[0])
	}
}

func TestParseStreamRequiresName(t *testing.T) {
	yaml := `schemaVersion: 1
title: Page
live:
  - id: feed
    stream: {}
`
	if _, err := Parse([]byte(yaml)); err == nil ||
		!strings.Contains(err.Error(), "name") {
		t.Fatalf("want name error, got %v", err)
	}
}

func TestParseRejectsStreamPlusKV(t *testing.T) {
	yaml := `schemaVersion: 1
title: Page
live:
  - id: x
    kv: { bucket: a, key: b }
    stream: { name: F }
`
	if _, err := Parse([]byte(yaml)); err == nil ||
		!strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("want one-of error, got %v", err)
	}
}

func TestParseOSOnChangeValidation(t *testing.T) {
	good := `schemaVersion: 1
title: Page
live:
  - id: x
    os: { bucket: a, object: b, onChange: notify }
`
	if _, err := Parse([]byte(good)); err != nil {
		t.Fatalf("Parse good: %v", err)
	}
	bad := `schemaVersion: 1
title: Page
live:
  - id: x
    os: { bucket: a, object: b, onChange: reload }
`
	if _, err := Parse([]byte(bad)); err == nil {
		t.Fatal("want onChange=reload to be rejected in v1")
	}
}

func TestOSEffectiveOnChangeDefaults(t *testing.T) {
	s := &OSSource{}
	if got := s.EffectiveOnChange(); got != "notify" {
		t.Errorf("default = %q, want notify", got)
	}
	s.OnChange = "ignore"
	if got := s.EffectiveOnChange(); got != "ignore" {
		t.Errorf("set = %q, want ignore", got)
	}
}
