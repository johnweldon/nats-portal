package render

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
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

var attrPattern = regexp.MustCompile(
	`([a-z][a-z-]*)=(?:"([^"]*)"|([a-zA-Z0-9._-]+))`,
)

// ShortcodeHandler renders a single shortcode invocation as safe HTML.
// The handler MUST validate that args.id refers to a Source declared in
// the page's Frontmatter and MUST emit only renderer-controlled HTML
// (the bluemonday sanitizer will strip any data-* the handler emits via
// the body path, so handler output is reinjected after sanitization).
type ShortcodeHandler func(args map[string]string, fm *Frontmatter) (string, error)

// ShortcodeRegistry maps shortcode name to handler.
type ShortcodeRegistry struct {
	handlers map[string]ShortcodeHandler
}

// NewShortcodeRegistry returns the v1 registry: kv-text, kv-show,
// os-link, req-form.
func NewShortcodeRegistry() *ShortcodeRegistry {
	r := &ShortcodeRegistry{handlers: map[string]ShortcodeHandler{}}
	r.Register("kv-text", kvTextShortcode)
	r.Register("kv-show", kvShowShortcode)
	r.Register("os-link", osLinkShortcode)
	r.Register("req-form", reqFormShortcode)
	return r
}

// Register adds or replaces a handler for a shortcode name.
func (r *ShortcodeRegistry) Register(name string, h ShortcodeHandler) {
	r.handlers[name] = h
}

// Expand replaces every shortcode in body with a unique HTML comment
// placeholder, returns the modified body, and a placeholder->HTML map.
// The caller renders the body through markdown + sanitizer (which
// preserves comments), then substitutes placeholders back.
func (r *ShortcodeRegistry) Expand(body []byte, fm *Frontmatter) ([]byte, map[string]string, error) {
	salt, err := randomHex(8)
	if err != nil {
		return nil, nil, err
	}
	holders := map[string]string{}
	idx := 0
	out := shortcodePattern.ReplaceAllFunc(body, func(match []byte) []byte {
		sub := shortcodePattern.FindSubmatch(match)
		name := string(sub[1])
		args := parseAttrs(string(sub[2]))
		handler, ok := r.handlers[name]
		if !ok {
			// Unknown shortcode -> visible HTML comment, not silently
			// dropped. Lets authors see typos without breaking the page.
			return []byte(fmt.Sprintf("<!-- unknown shortcode: %s -->", html.EscapeString(name)))
		}
		htmlOut, err := handler(args, fm)
		if err != nil {
			return []byte(fmt.Sprintf("<!-- shortcode %s error: %s -->",
				html.EscapeString(name), html.EscapeString(err.Error())))
		}
		idx++
		key := fmt.Sprintf("sc-%s-%d", salt, idx)
		holders[key] = htmlOut
		return []byte(fmt.Sprintf("<!--%s-->", key))
	})
	return out, holders, nil
}

// Substitute replaces placeholder comments with their handler-rendered
// HTML. Called after the markdown body has been rendered and sanitized.
func Substitute(safe []byte, holders map[string]string) []byte {
	out := safe
	for key, html := range holders {
		needle := []byte("<!--" + key + "-->")
		out = replaceAll(out, needle, []byte(html))
	}
	return out
}

func replaceAll(src, old, new []byte) []byte {
	if len(old) == 0 {
		return src
	}
	var b strings.Builder
	for {
		i := indexOf(src, old)
		if i < 0 {
			b.Write(src)
			return []byte(b.String())
		}
		b.Write(src[:i])
		b.Write(new)
		src = src[i+len(old):]
	}
}

func indexOf(haystack, needle []byte) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := 0; j < len(needle); j++ {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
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

// requireID looks up the named source on the page; returns an error if the
// shortcode references an id not declared in frontmatter, or one declared
// with the wrong kind.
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

// signalRef builds the Datastar signal accessor for a kv source. The id is
// already validated against the frontmatter, but we HTML-escape defensively.
func signalRef(id, path string) string {
	if path == "" {
		return "$" + html.EscapeString(id)
	}
	return "$" + html.EscapeString(id) + "." + html.EscapeString(path)
}

// kvTextShortcode renders a span bound to a KV value via Datastar's
// data-text. Usage: {{kv-text id="notes" path="updated"}}
func kvTextShortcode(args map[string]string, fm *Frontmatter) (string, error) {
	if _, err := requireSource(args, fm, "kv"); err != nil {
		return "", err
	}
	return fmt.Sprintf(
		`<span data-text="%s"></span>`,
		signalRef(args["id"], args["path"]),
	), nil
}

// kvShowShortcode renders a span whose visibility is bound to truthiness
// of a KV signal. Usage: {{kv-show id="alert" path="active"}}content{{/kv-show}}
// v1 supports the simpler attribute-only form (no body): renders an empty
// span with data-show; authors add visible content via body markdown
// outside the shortcode. Block-form shortcodes are v2.
func kvShowShortcode(args map[string]string, fm *Frontmatter) (string, error) {
	if _, err := requireSource(args, fm, "kv"); err != nil {
		return "", err
	}
	return fmt.Sprintf(
		`<span data-show="%s"></span>`,
		signalRef(args["id"], args["path"]),
	), nil
}

// osLinkShortcode renders a download link for an OS object.
// Usage: {{os-link id="pdf" label="Download PDF"}}
func osLinkShortcode(args map[string]string, fm *Frontmatter) (string, error) {
	src, err := requireSource(args, fm, "os")
	if err != nil {
		return "", err
	}
	label := args["label"]
	if label == "" {
		label = src.OS.Object
	}
	// URL is resolved server-side via /_/dl?page=<...>&id=<...>; the page
	// path is supplied at request time from the page handler context.
	// Shortcode emits a placeholder href that the page handler rewrites
	// before final substitution; for v1 we emit the relative endpoint and
	// rely on the page handler to inject ?page=<...> via the SSE/download
	// link context. We use a data-os-id attribute the page handler reads.
	return fmt.Sprintf(
		`<a class="os-link" data-os-id="%s" href="/_/dl?id=%s">%s</a>`,
		html.EscapeString(args["id"]),
		html.EscapeString(args["id"]),
		html.EscapeString(label),
	), nil
}

// reqFormShortcode renders a tiny Datastar-bound form for invoking a
// request/reply subject. Usage: {{req-form id="search" fields="q" submit="Search"}}
func reqFormShortcode(args map[string]string, fm *Frontmatter) (string, error) {
	if _, err := requireSource(args, fm, "req"); err != nil {
		return "", err
	}
	fields := strings.Split(args["fields"], ",")
	submit := args["submit"]
	if submit == "" {
		submit = "Submit"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf(
		`<form class="req-form" data-on-submit="@post('/_/req?id=%s')">`,
		html.EscapeString(args["id"]),
	))
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		b.WriteString(fmt.Sprintf(
			`<label>%s <input name="%s" data-bind-%s></label>`,
			html.EscapeString(f), html.EscapeString(f), html.EscapeString(f),
		))
	}
	b.WriteString(fmt.Sprintf(`<button type="submit">%s</button></form>`, html.EscapeString(submit)))
	return b.String(), nil
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// boolAttr is a tiny helper for shortcodes that accept yes/no flags.
// Reserved for future use; centralizes parsing rules.
func boolAttr(args map[string]string, key string, def bool) bool {
	v, ok := args[key]
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

var _ = boolAttr // silence unused for now; will use in v2 shortcodes
