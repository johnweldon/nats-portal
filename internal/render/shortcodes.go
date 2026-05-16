package render

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"strings"

	"github.com/johnweldon/nats-portal/internal/natsclient"
)

// shortcodePattern matches `{{name attr="value" ...}}`. The name is
// kebab-case (lowercase letters and `-`); attributes are name=value pairs
// where value is either a double-quoted string or a bare token.
//
// We intentionally use a raw regex rather than a real parser. Shortcodes
// are constrained to a single line and a small attribute alphabet, and
// keeping the surface tiny makes the security review easier.
var shortcodePattern = regexp.MustCompile(
	`\{\{([a-z][a-z-]*)((?:\s+[a-z][a-z-]*=(?:"[^"]*"|[a-zA-Z0-9._-]+))*)\s*\}\}`,
)

// blockCloserPattern matches `{{/name}}`.
var blockCloserPattern = regexp.MustCompile(`\{\{/([a-z][a-z-]*)\}\}`)

var attrPattern = regexp.MustCompile(
	`([a-z][a-z-]*)=(?:"([^"]*)"|([a-zA-Z0-9._-]+))`,
)

// Classes maps a Source.ID to its current natsclient.Class. Empty / nil
// means "no probe was performed" (offline mode); shortcodes treat that
// the same as ClassTransient — they emit a status badge rather than a
// live binding the SSE layer will never populate.
type Classes map[string]natsclient.Class

// classFor returns the class for a source id, defaulting to Transient
// when no entry is present. (Offline / never-probed.)
func (c Classes) classFor(id string) natsclient.Class {
	if c == nil {
		return natsclient.ClassTransient
	}
	cls, ok := c[id]
	if !ok {
		return natsclient.ClassTransient
	}
	return cls
}

// ShortcodeHandler renders a single shortcode invocation as safe HTML.
// The handler MUST validate that args.id refers to a Source declared in
// the page's Frontmatter. The class argument lets the handler emit a
// status badge for non-`ok` sources rather than a binding the SSE layer
// will never populate.
type ShortcodeHandler func(args map[string]string, fm *Frontmatter, cls natsclient.Class) (string, error)

// BlockShortcodeHandler renders a block shortcode whose body has already
// been markdown-rendered and sanitized. renderedBody is safe HTML.
type BlockShortcodeHandler func(args map[string]string, fm *Frontmatter, cls natsclient.Class, renderedBody []byte) (string, error)

// ShortcodeRegistry maps shortcode name to handler.
type ShortcodeRegistry struct {
	handlers      map[string]ShortcodeHandler
	blockHandlers map[string]BlockShortcodeHandler
}

// NewShortcodeRegistry returns the registry with all known shortcodes:
// kv-text, os-link, req-form (inline); kv-show (block).
func NewShortcodeRegistry() *ShortcodeRegistry {
	r := &ShortcodeRegistry{
		handlers:      map[string]ShortcodeHandler{},
		blockHandlers: map[string]BlockShortcodeHandler{},
	}
	r.Register("kv-text", kvTextShortcode)
	r.Register("os-link", osLinkShortcode)
	r.Register("req-form", reqFormShortcode)
	r.RegisterBlock("kv-show", kvShowShortcode)
	return r
}

// Register adds or replaces an inline handler for a shortcode name.
func (r *ShortcodeRegistry) Register(name string, h ShortcodeHandler) {
	r.handlers[name] = h
}

// RegisterBlock adds or replaces a block handler for a shortcode name.
func (r *ShortcodeRegistry) RegisterBlock(name string, h BlockShortcodeHandler) {
	r.blockHandlers[name] = h
}

// ExpandBlocks finds every block-form shortcode in body, renders its body
// markdown using renderBody, and replaces the entire block (opener through
// closer) with a placeholder comment. Returns the modified body and the
// placeholder->HTML map. classes can be nil. renderBody must be a function
// that converts markdown bytes to safe HTML (it is called once per block).
//
// Block syntax: {{name attr="val"}}...body...{{/name}}
//
// Blocks inside CommonMark code constructs are left as literals (same
// rule as inline shortcodes). Nested block shortcodes (a block opener
// inside another block's body) are rejected fail-closed: the outer body
// is captured up to the first closer, and any inner opener is treated as
// literal text inside the body markdown.
//
// Mismatched pairs (opener with no matching closer, or a closer with no
// opener) emit <!-- unknown block source: name --> and are audit-logged.
func (r *ShortcodeRegistry) ExpandBlocks(
	body []byte,
	fm *Frontmatter,
	classes Classes,
	salt string,
	idx *int,
	holders map[string]string,
	renderBody func([]byte) ([]byte, error),
) ([]byte, error) {
	skip := findCodeRegions(body)

	// Find all openers that have a registered block handler and are outside
	// code regions.
	// shortcodePattern doubles as the block opener pattern — same grammar,
	// distinction is made by the presence of a matching {{/name}} closer.
	openerMatches := shortcodePattern.FindAllSubmatchIndex(body, -1)
	closerMatches := blockCloserPattern.FindAllSubmatchIndex(body, -1)

	// Build a sorted list of closer positions keyed by name.
	type closerEntry struct {
		name       string
		start, end int
	}
	var closers []closerEntry
	for _, cm := range closerMatches {
		if inAnyRegion(cm[0], skip) {
			continue
		}
		closers = append(closers, closerEntry{
			name:  string(body[cm[2]:cm[3]]),
			start: cm[0],
			end:   cm[1],
		})
	}

	// Walk openers left-to-right. For each opener that has a block handler,
	// find its first matching closer (also outside a code region). Track
	// consumed byte ranges so overlapping/nested matches are rejected.
	type blockMatch struct {
		openerStart, openerEnd int
		bodyStart, bodyEnd     int
		closerStart, closerEnd int
		name                   string
		attrStr                string
	}
	var blocks []blockMatch
	consumed := map[int]bool{} // closer index -> used

	for _, om := range openerMatches {
		if inAnyRegion(om[0], skip) {
			continue
		}
		name := string(body[om[2]:om[3]])
		if _, ok := r.blockHandlers[name]; !ok {
			continue
		}
		// Skip openers that fall inside a previously matched block body.
		inside := false
		for _, b := range blocks {
			if om[0] >= b.bodyStart && om[0] < b.closerEnd {
				inside = true
				break
			}
		}
		if inside {
			continue
		}
		// Find the first unused closer with the matching name after this opener.
		found := false
		for ci, cl := range closers {
			if consumed[ci] {
				continue
			}
			if cl.name != name {
				continue
			}
			if cl.start <= om[1] {
				continue
			}
			blocks = append(blocks, blockMatch{
				openerStart: om[0],
				openerEnd:   om[1],
				bodyStart:   om[1],
				bodyEnd:     cl.start,
				closerStart: cl.start,
				closerEnd:   cl.end,
				name:        name,
				attrStr:     string(body[om[4]:om[5]]),
			})
			consumed[ci] = true
			found = true
			break
		}
		if !found {
			// Opener with no closer — fail closed.
			slog.Warn("block shortcode opener has no matching closer",
				"name", name)
		}
	}

	// Also emit comments for unmatched closers.
	for ci, cl := range closers {
		if !consumed[ci] {
			slog.Warn("block shortcode closer has no matching opener",
				"name", cl.name)
		}
	}

	if len(blocks) == 0 {
		return body, nil
	}

	// Replace blocks from right-to-left so byte offsets stay valid.
	out := make([]byte, len(body))
	copy(out, body)
	for i := len(blocks) - 1; i >= 0; i-- {
		bm := blocks[i]
		name := bm.name
		args := parseAttrs(bm.attrStr)
		rawBody := body[bm.bodyStart:bm.bodyEnd]

		handler := r.blockHandlers[name]
		cls := classes.classFor(args["id"])

		var placeholder string
		rendered, renderErr := renderBody(rawBody)
		if renderErr != nil {
			slog.Warn("block shortcode renderBody error",
				"name", name, "error", renderErr)
			placeholder = fmt.Sprintf("<!-- unknown block source: %s -->", html.EscapeString(name))
		} else {
			htmlOut, handlerErr := handler(args, fm, cls, rendered)
			if handlerErr != nil {
				slog.Warn("block shortcode handler error",
					"name", name, "error", handlerErr)
				placeholder = fmt.Sprintf("<!-- unknown block source: %s -->", html.EscapeString(name))
			} else {
				*idx++
				key := fmt.Sprintf("sc-%s-%d", salt, *idx)
				holders[key] = htmlOut
				placeholder = "<!--" + key + "-->"
			}
		}

		// Splice: out[0:bm.openerStart] + placeholder + out[bm.closerEnd:]
		var next []byte
		next = append(next, out[:bm.openerStart]...)
		next = append(next, []byte(placeholder)...)
		next = append(next, out[bm.closerEnd:]...)
		out = next
	}

	return out, nil
}

// ExpandAll runs block expansion then inline expansion in a single pass,
// sharing one salt and placeholder map. renderBody converts raw markdown
// bytes (the body of a block shortcode) to safe HTML. Returns the
// expanded body and the placeholder->HTML map for Substitute.
func (r *ShortcodeRegistry) ExpandAll(
	body []byte,
	fm *Frontmatter,
	classes Classes,
	renderBody func([]byte) ([]byte, error),
) ([]byte, map[string]string, error) {
	salt, err := randomHex(8)
	if err != nil {
		return nil, nil, err
	}
	holders := map[string]string{}
	idx := 0

	afterBlocks, err := r.ExpandBlocks(body, fm, classes, salt, &idx, holders, renderBody)
	if err != nil {
		return nil, nil, err
	}

	afterInline, err := r.expandInline(afterBlocks, fm, classes, salt, &idx, holders)
	if err != nil {
		return nil, nil, err
	}

	return afterInline, holders, nil
}

// Expand replaces every inline shortcode in body with a unique HTML comment
// placeholder, returns the modified body, and a placeholder->HTML map.
// classes can be nil (offline / no probe).
//
// Shortcode literals inside CommonMark code constructs (fenced blocks
// and inline backtick spans) are left untouched, so authors can write
// `{{kv-text id="x"}}` in documentation prose without it being expanded.
//
// Callers that also need block shortcodes should use ExpandAll instead.
func (r *ShortcodeRegistry) Expand(body []byte, fm *Frontmatter, classes Classes) ([]byte, map[string]string, error) {
	salt, err := randomHex(8)
	if err != nil {
		return nil, nil, err
	}
	holders := map[string]string{}
	idx := 0
	out, err := r.expandInline(body, fm, classes, salt, &idx, holders)
	if err != nil {
		return nil, nil, err
	}
	return out, holders, nil
}

// expandInline is the shared inline-shortcode expansion kernel. It writes
// into the caller-supplied holders map and advances *idx.
func (r *ShortcodeRegistry) expandInline(
	body []byte,
	fm *Frontmatter,
	classes Classes,
	salt string,
	idx *int,
	holders map[string]string,
) ([]byte, error) {
	skip := findCodeRegions(body)
	matches := shortcodePattern.FindAllSubmatchIndex(body, -1)
	var out bytes.Buffer
	out.Grow(len(body))
	pos := 0
	for _, m := range matches {
		start, end := m[0], m[1]
		if inAnyRegion(start, skip) {
			continue
		}
		out.Write(body[pos:start])
		pos = end
		name := string(body[m[2]:m[3]])
		// Skip names that are registered as block shortcodes — they were
		// already consumed by ExpandBlocks. Any remaining opener token for
		// a block name means it had no matching closer and was left in the
		// body literally; emit an unknown-block comment so the author sees
		// it rather than a silent drop.
		if _, isBlock := r.blockHandlers[name]; isBlock {
			fmt.Fprintf(&out, "<!-- unknown block source: %s -->", html.EscapeString(name))
			continue
		}
		args := parseAttrs(string(body[m[4]:m[5]]))
		handler, ok := r.handlers[name]
		if !ok {
			// Unknown shortcode -> visible HTML comment, not silently
			// dropped. Lets authors see typos without breaking the page.
			fmt.Fprintf(&out, "<!-- unknown shortcode: %s -->", html.EscapeString(name))
			continue
		}
		cls := classes.classFor(args["id"])
		htmlOut, err := handler(args, fm, cls)
		if err != nil {
			fmt.Fprintf(&out, "<!-- shortcode %s error: %s -->",
				html.EscapeString(name), html.EscapeString(err.Error()))
			continue
		}
		*idx++
		key := fmt.Sprintf("sc-%s-%d", salt, *idx)
		holders[key] = htmlOut
		fmt.Fprintf(&out, "<!--%s-->", key)
	}
	out.Write(body[pos:])
	return out.Bytes(), nil
}

// Substitute replaces placeholder comments with their handler-rendered
// HTML. Called after the markdown body has been rendered and sanitized.
func Substitute(safe []byte, holders map[string]string) []byte {
	out := safe
	for key, htmlOut := range holders {
		needle := []byte("<!--" + key + "-->")
		out = bytes.ReplaceAll(out, needle, []byte(htmlOut))
	}
	return out
}

func parseAttrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range attrPattern.FindAllStringSubmatch(s, -1) {
		key := m[1]
		val := m[2]
		if val == "" {
			val = m[3]
		}
		out[key] = val
	}
	return out
}

// requireSource looks up the named source on the page; returns an error if
// the shortcode references an id not declared in frontmatter, or one
// declared with the wrong kind.
func requireSource(args map[string]string, fm *Frontmatter, kind string) (*Source, error) {
	id, ok := args["id"]
	if !ok || id == "" {
		return nil, errors.New(`missing required attr "id"`)
	}
	src := fm.FindSource(id)
	if src == nil {
		return nil, fmt.Errorf("source id %q not declared in frontmatter live:", id)
	}
	switch kind {
	case "kv":
		if src.KV == nil {
			return nil, fmt.Errorf("source id %q is not a kv source", id)
		}
	case "os":
		if src.OS == nil {
			return nil, fmt.Errorf("source id %q is not an os source", id)
		}
	case "req":
		if src.Req == nil {
			return nil, fmt.Errorf("source id %q is not a req source", id)
		}
	}
	return src, nil
}

// signalRef builds the Datastar signal accessor for a source. The id is
// already validated against the frontmatter, but we HTML-escape
// defensively in case a future shortcode passes raw user input.
func signalRef(id, path string) string {
	if path == "" {
		return "$" + html.EscapeString(id)
	}
	return "$" + html.EscapeString(id) + "." + html.EscapeString(path)
}

// statusBadge renders a small inline span describing why a non-ok source
// is not being bound. The class names match the per-state CSS in
// content/static/css/site.css.
func statusBadge(id string, cls natsclient.Class) string {
	var label string
	switch cls {
	case natsclient.ClassDenied:
		label = "restricted"
	case natsclient.ClassMissing:
		label = "unavailable"
	case natsclient.ClassTransient:
		label = "reconnecting"
	default:
		label = string(cls)
	}
	return fmt.Sprintf(
		`<span class="badge badge-%s" data-source-id="%s">[%s]</span>`,
		html.EscapeString(label),
		html.EscapeString(id),
		html.EscapeString(label),
	)
}

// kvTextShortcode renders a span bound to a KV value via Datastar's
// data-text. Usage: {{kv-text id="notes" path="updated"}}
func kvTextShortcode(args map[string]string, fm *Frontmatter, cls natsclient.Class) (string, error) {
	if _, err := requireSource(args, fm, "kv"); err != nil {
		return "", err
	}
	if cls != natsclient.ClassOK {
		return statusBadge(args["id"], cls), nil
	}
	return fmt.Sprintf(
		`<span data-text="%s"></span>`,
		signalRef(args["id"], args["path"]),
	), nil
}

// osLinkShortcode renders a download link for an OS object, or a status
// badge if the object isn't reachable. Usage: {{os-link id="pdf" label="Download"}}
func osLinkShortcode(args map[string]string, fm *Frontmatter, cls natsclient.Class) (string, error) {
	src, err := requireSource(args, fm, "os")
	if err != nil {
		return "", err
	}
	if cls != natsclient.ClassOK {
		return statusBadge(args["id"], cls), nil
	}
	label := args["label"]
	if label == "" {
		label = src.OS.Object
	}
	// The download handler resolves (page, id) at request time against the
	// page's frontmatter; the handler also injects the page= query param
	// when serving the page HTML. We emit only the id-keyed endpoint.
	return fmt.Sprintf(
		`<a class="os-link" data-os-id="%s" href="/_/dl?id=%s">%s</a>`,
		html.EscapeString(args["id"]),
		html.EscapeString(args["id"]),
		html.EscapeString(label),
	), nil
}

// reqFormShortcode renders a real HTML form whose submit is intercepted
// by site.js: the JS POSTs as multipart/form-data to the action URL,
// then renders the responder's reply into a sibling <pre>. The page
// handler injects `page=<urlpath>&` into the action URL at render time
// (see internal/server/pages.go injectPageParam).
//
// Usage: {{req-form id="search" fields="q" submit="Search"}}
func reqFormShortcode(args map[string]string, fm *Frontmatter, cls natsclient.Class) (string, error) {
	if _, err := requireSource(args, fm, "req"); err != nil {
		return "", err
	}
	if cls != natsclient.ClassOK {
		return statusBadge(args["id"], cls), nil
	}
	fields := strings.Split(args["fields"], ",")
	submit := args["submit"]
	if submit == "" {
		submit = "Submit"
	}
	var b strings.Builder
	fmt.Fprintf(
		&b,
		`<form class="req-form" method="post" action="/_/req?id=%s">`,
		html.EscapeString(args["id"]),
	)
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		fmt.Fprintf(
			&b,
			`<label>%s <input name="%s"></label>`,
			html.EscapeString(f), html.EscapeString(f),
		)
	}
	fmt.Fprintf(&b, `<button type="submit">%s</button></form>`, html.EscapeString(submit))
	return b.String(), nil
}

// kvShowShortcode wraps a markdown-rendered body in a span whose
// data-show attribute references a KV signal. The Datastar signal layer
// toggles the span's visibility based on whether the KV value is truthy.
//
// Usage: {{kv-show id="notes"}}body content{{/kv-show}}
//
// renderedBody is already safe HTML (markdown-rendered and sanitized by
// the caller's renderBody function). The data-show attribute is emitted
// only through this placeholder path, never from author markdown, so the
// sanitizer invariant holds.
func kvShowShortcode(args map[string]string, fm *Frontmatter, cls natsclient.Class, renderedBody []byte) (string, error) {
	if _, err := requireSource(args, fm, "kv"); err != nil {
		return "", err
	}
	if cls != natsclient.ClassOK {
		return statusBadge(args["id"], cls), nil
	}
	return fmt.Sprintf(
		`<span data-show="%s">%s</span>`,
		signalRef(args["id"], ""),
		renderedBody,
	), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
