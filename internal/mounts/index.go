package mounts

import (
	"fmt"
	"html"
	"strings"
)

// IndexItem is one row on a generated mount index page.
type IndexItem struct {
	URL        string // absolute path including the mount prefix
	Label      string // display text (HTML-escaped at render time)
	Note       string // optional secondary text (size, date, content-type, etc.)
	Provenance string // optional source attribution line (HTML-escaped at render time)
}

// IndexPage carries the data passed to the index template.
type IndexPage struct {
	Title     string
	Items     []IndexItem
	Total     int  // total enumerated before truncation
	Truncated bool // true if we hit the per-mount cap
}

// RenderIndexHTML returns a small self-contained HTML fragment for the
// mount index. It HTML-escapes every user-controlled string. Returned
// bytes are intended to be wrapped in the site's page chrome by the
// server.
//
// We emit a hand-rolled fragment rather than using html/template so the
// mounts package doesn't drag in a template dependency just for this
// one view. The set of fields is small and stable.
func RenderIndexHTML(p IndexPage) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, `<h1>%s</h1>`, html.EscapeString(p.Title))
	if p.Truncated {
		fmt.Fprintf(&b, `<p><em>Showing first %d of %d items.</em></p>`,
			len(p.Items), p.Total)
	}
	if len(p.Items) == 0 {
		b.WriteString(`<p><em>(no items)</em></p>`)
		return []byte(b.String())
	}
	b.WriteString(`<ul class="mount-index">`)
	for _, it := range p.Items {
		fmt.Fprintf(
			&b,
			`<li><a href="%s">%s</a>`,
			html.EscapeString(it.URL),
			html.EscapeString(it.Label),
		)
		if it.Note != "" {
			fmt.Fprintf(&b, ` <small>%s</small>`, html.EscapeString(it.Note))
		}
		if it.Provenance != "" {
			fmt.Fprintf(&b, `<br><small class="provenance">%s</small>`, html.EscapeString(it.Provenance))
		}
		b.WriteString(`</li>`)
	}
	b.WriteString(`</ul>`)
	return []byte(b.String())
}
