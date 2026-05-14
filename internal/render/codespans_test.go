package render

import (
	"reflect"
	"strings"
	"testing"
)

func TestFindCodeRegions(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []codeRegion
	}{
		{
			name: "no code",
			src:  "plain text\nanother line\n",
			want: nil,
		},
		{
			name: "single inline span",
			src:  "before `code` after",
			want: []codeRegion{{7, 13}},
		},
		{
			name: "double-backtick inline span",
			src:  "before ``c`d`` after",
			want: []codeRegion{{7, 14}},
		},
		{
			name: "fenced backtick block",
			src:  "para\n```\nx\ny\n```\ntail",
			want: []codeRegion{{5, 17}},
		},
		{
			name: "fenced tilde block",
			src:  "para\n~~~\nx\n~~~\ntail",
			want: []codeRegion{{5, 15}},
		},
		{
			name: "fenced with info string",
			src:  "para\n```sh\necho hi\n```\ntail",
			want: []codeRegion{{5, 23}},
		},
		{
			name: "indented fence (3 spaces ok)",
			src:  "   ```\nx\n   ```\n",
			want: []codeRegion{{0, 16}},
		},
		{
			name: "4-space indented prose without backticks not detected (limitation)",
			src:  "    indented code line\n",
			want: nil,
		},
		{
			name: "unclosed fence runs to EOF",
			src:  "```\nfoo\nbar\n",
			want: []codeRegion{{0, 12}},
		},
		{
			name: "inline run length must match",
			src:  "``not closed`",
			want: nil,
		},
		{
			name: "two paired inline spans",
			src:  "`a` and `b`",
			want: []codeRegion{{0, 3}, {8, 11}},
		},
		{
			name: "backticks inside fenced are not separate spans",
			src:  "```\n`x`\n```\n",
			want: []codeRegion{{0, 12}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := findCodeRegions([]byte(tc.src))
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("findCodeRegions(%q)\n  got:  %v\n  want: %v", tc.src, got, tc.want)
			}
		})
	}
}

func TestExpandSkipsShortcodesInInlineCodeSpans(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
`)
	r := NewShortcodeRegistry()
	body := []byte("Use `{{kv-text id=\"notes\"}}` in markdown.")
	out, holders, err := r.Expand(body, fm, allOK(fm))
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0 (literal inside inline code)", len(holders))
	}
	if !strings.Contains(string(out), `{{kv-text id="notes"}}`) {
		t.Errorf("literal not preserved: %s", out)
	}
}

func TestExpandSkipsShortcodesInFencedCodeBlocks(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
`)
	r := NewShortcodeRegistry()
	body := []byte("Example:\n\n```markdown\n{{kv-text id=\"notes\" path=\"version\"}}\n```\n")
	out, holders, err := r.Expand(body, fm, allOK(fm))
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(holders) != 0 {
		t.Errorf("holders = %d, want 0 (literal inside fenced block)", len(holders))
	}
	if !strings.Contains(string(out), `{{kv-text id="notes" path="version"}}`) {
		t.Errorf("literal not preserved in fenced block: %s", out)
	}
}

func TestExpandMixedInsideAndOutsideCodeRegions(t *testing.T) {
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
`)
	r := NewShortcodeRegistry()
	body := []byte(`Live: {{kv-text id="notes"}}; literal: ` + "`{{kv-text id=\"notes\"}}`" + `; live again: {{kv-text id="notes"}}`)
	out, holders, err := r.Expand(body, fm, allOK(fm))
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(holders) != 2 {
		t.Errorf("holders = %d, want 2 (first and last expand, middle preserved)", len(holders))
	}
	final := string(Substitute(out, holders))
	if !strings.Contains(final, "`"+`{{kv-text id="notes"}}`+"`") {
		t.Errorf("middle literal not preserved: %s", final)
	}
	// First and last should be expanded into bindings (not literals).
	if c := strings.Count(final, `data-text=`); c != 2 {
		t.Errorf("expanded bindings = %d, want 2: %s", c, final)
	}
}

func TestExpandIndentedCodeBlockStillExpands(t *testing.T) {
	// Indented code blocks (4-space) are intentionally NOT detected as
	// code regions. Documenting the limitation as a behavior test so
	// it's a deliberate choice, not a bug to chase.
	fm := mustParse(t, `schemaVersion: 1
title: t
live:
  - id: notes
    kv: { bucket: docs, key: rn }
`)
	r := NewShortcodeRegistry()
	body := []byte("Indented:\n\n    {{kv-text id=\"notes\"}}\n")
	_, holders, _ := r.Expand(body, fm, allOK(fm))
	if len(holders) != 1 {
		t.Errorf("holders = %d, want 1 (indented code blocks are NOT detected; use fenced instead)", len(holders))
	}
}
