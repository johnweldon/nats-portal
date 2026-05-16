package render

import (
	"bytes"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

// Renderer turns markdown bytes into safe HTML.
//
// Pipeline:
//
//  1. Split frontmatter; parse + validate.
//  2. Expand shortcodes -> HTML-comment placeholders. Each shortcode's
//     intended HTML output (which DOES contain `data-*` bindings) is
//     stashed in a per-render holders map, keyed by an unguessable
//     random salt.
//  3. Convert markdown body via goldmark with WithUnsafe(): raw HTML
//     (including comment placeholders) passes through.
//  4. Sanitize via bluemonday UGCPolicy. UGCPolicy strips data-* and
//     on* event handlers from any HTML the AUTHOR included inline,
//     so author-supplied raw HTML cannot bind reactivity. We enable
//     AllowComments so the placeholder comments survive.
//  5. Substitute placeholders with the trusted shortcode-emitted HTML
//     from step 2. This re-introduces data-* attributes -- but ONLY
//     for shortcode output, never for author markdown. Author content
//     cannot forge a placeholder because the salt is per-render
//     random.
type Renderer struct {
	md   goldmark.Markdown
	pol  *bluemonday.Policy
	regs *ShortcodeRegistry
}

// NewRenderer constructs a Renderer with the v1 shortcode registry.
func NewRenderer() *Renderer {
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			highlighting.NewHighlighting(
				highlighting.WithFormatOptions(
					chromahtml.WithClasses(true), // class-based, no inline style
				),
			),
		),
		goldmark.WithRendererOptions(gmhtml.WithUnsafe()),
	)
	return &Renderer{
		md:   md,
		pol:  newSanitizer(),
		regs: NewShortcodeRegistry(),
	}
}

// Output is the result of rendering one page.
type Output struct {
	Frontmatter *Frontmatter
	HTML        []byte
}

// Render parses, expands, converts, sanitizes, and re-injects shortcodes.
// classes can be nil — in which case all sources are treated as transient
// and shortcodes emit status badges. Pass an empty map for offline mode
// or per-source classifications produced by a probe pass.
func (r *Renderer) Render(source []byte, classes Classes) (*Output, error) {
	fmBytes, body, err := SplitFrontmatter(source)
	if err != nil {
		return nil, err
	}
	fm, err := Parse(fmBytes)
	if err != nil {
		return nil, err
	}

	// renderBody converts raw markdown to safe HTML for use by block
	// shortcode handlers (e.g. kv-show). It uses the same goldmark
	// instance and sanitizer as the outer render so code highlighting
	// and the sanitizer invariant both hold for block bodies.
	renderBody := func(md []byte) ([]byte, error) {
		var buf bytes.Buffer
		if err := r.md.Convert(md, &buf); err != nil {
			return nil, err
		}
		return r.pol.SanitizeBytes(buf.Bytes()), nil
	}

	expanded, holders, err := r.regs.ExpandAll(body, fm, classes, renderBody)
	if err != nil {
		return nil, err
	}

	var converted bytes.Buffer
	if err := r.md.Convert(expanded, &converted); err != nil {
		return nil, err
	}

	safe := r.pol.SanitizeBytes(converted.Bytes())
	final := Substitute(safe, holders)

	return &Output{Frontmatter: fm, HTML: final}, nil
}

// newSanitizer returns the bluemonday policy used for author-supplied
// markdown. Built on UGCPolicy (which already excludes data-* and on*
// event handlers) plus an explicit allowance for chroma's `class`
// attributes on code spans.
func newSanitizer() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	// Chroma emits <span class="..."> for token coloring inside <pre><code>.
	// UGCPolicy already permits class on most elements, but we make the
	// intent explicit so a future UGCPolicy change doesn't silently break
	// syntax highlighting.
	p.AllowAttrs("class").OnElements("span", "pre", "code", "div")
	// why: shortcode placeholders are HTML comments (`<!--sc-<salt>-N-->`)
	// emitted by the renderer before goldmark conversion. The salt is
	// per-render random, so author content cannot forge a valid placeholder.
	p.AllowComments()
	return p
}
