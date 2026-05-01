package mounts

import (
	"strings"
	"testing"
)

func TestRenderIndexHTMLEscapesAndStructure(t *testing.T) {
	p := IndexPage{
		Title: "Wiki <script>",
		Items: []IndexItem{
			{URL: "/wiki/<x>", Label: "<dangerous>", Note: "1 KB"},
			{URL: "/wiki/safe", Label: "safe page"},
		},
		Total: 2,
	}
	out := string(RenderIndexHTML(p))
	if !strings.Contains(out, `&lt;script&gt;`) {
		t.Errorf("title not escaped: %s", out)
	}
	if !strings.Contains(out, `&lt;dangerous&gt;`) {
		t.Errorf("label not escaped: %s", out)
	}
	if strings.Contains(out, "<script>") {
		t.Errorf("raw script tag in output: %s", out)
	}
	if !strings.Contains(out, `href="/wiki/&lt;x&gt;"`) {
		t.Errorf("URL not escaped: %s", out)
	}
	if !strings.Contains(out, "1 KB") {
		t.Errorf("note missing: %s", out)
	}
}

func TestRenderIndexHTMLEmptyItems(t *testing.T) {
	out := string(RenderIndexHTML(IndexPage{Title: "Empty"}))
	if !strings.Contains(out, "(no items)") {
		t.Errorf("missing empty state: %s", out)
	}
}

func TestRenderIndexHTMLTruncatedNotice(t *testing.T) {
	p := IndexPage{
		Title:     "T",
		Items:     []IndexItem{{URL: "/x", Label: "x"}},
		Total:     1000,
		Truncated: true,
	}
	out := string(RenderIndexHTML(p))
	if !strings.Contains(out, "Showing first 1 of 1000") {
		t.Errorf("missing truncation notice: %s", out)
	}
}
