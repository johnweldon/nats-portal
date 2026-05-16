// Package render turns markdown source plus declared NATS sources into
// safe HTML. Frontmatter declares the set of sources a page may reference;
// shortcodes resolve `id` references against that set; the markdown body
// is sanitized so authored HTML cannot emit Datastar bindings.
package render

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"gopkg.in/yaml.v3"
)

const supportedSchemaVersion = 1

var (
	frontmatterDelim = []byte("---\n")
	allowedOnChange  = map[string]bool{"ignore": true, "notify": true}
)

// Frontmatter is the parsed `---`-delimited YAML header on a page or KV
// value. Validation is strict: unknown top-level fields and unknown source
// fields are errors.
type Frontmatter struct {
	SchemaVersion int      `yaml:"schemaVersion"`
	Title         string   `yaml:"title"`
	Live          []Source `yaml:"live"`
}

// Source is one declared NATS source with a stable id used by shortcodes.
// Exactly one of KV / OS / Req / Stream must be non-nil.
type Source struct {
	ID     string        `yaml:"id"`
	KV     *KVSource     `yaml:"kv,omitempty"`
	OS     *OSSource     `yaml:"os,omitempty"`
	Req    *ReqSource    `yaml:"req,omitempty"`
	Stream *StreamSource `yaml:"stream,omitempty"`
}

// KVSource references a JetStream KV bucket and key. Watch defaults true.
type KVSource struct {
	Bucket string `yaml:"bucket"`
	Key    string `yaml:"key"`
	Watch  *bool  `yaml:"watch,omitempty"` // pointer so we can detect "unset" -> default true
}

// IsWatch returns the effective watch setting (default true).
func (s *KVSource) IsWatch() bool {
	if s == nil || s.Watch == nil {
		return true
	}
	return *s.Watch
}

// OSSource references a JetStream Object Store bucket and object. OnChange
// defaults to "notify". v1 supports {ignore, notify}; reload is v2.
type OSSource struct {
	Bucket   string `yaml:"bucket"`
	Object   string `yaml:"object"`
	OnChange string `yaml:"onChange,omitempty"`
}

// EffectiveOnChange returns the configured onChange or the default.
func (s *OSSource) EffectiveOnChange() string {
	if s == nil || s.OnChange == "" {
		return "notify"
	}
	return s.OnChange
}

// ReqSource references a request/reply subject and a per-call timeout.
type ReqSource struct {
	Subject string        `yaml:"subject"`
	Timeout time.Duration `yaml:"timeout,omitempty"`
}

// StreamSource references a JetStream stream and an optional subject filter.
// Used for in-page shortcodes that surface stream content; not for the
// dynamic-mount stream kind (that's `mounts.StreamMount`).
type StreamSource struct {
	Name   string `yaml:"name"`
	Filter string `yaml:"filter,omitempty"`
}

// SplitFrontmatter splits raw bytes into (frontmatter, body). Both may be
// nil/empty. A page without frontmatter is permitted; the renderer will
// still produce HTML, just with no `live:` sources declared.
func SplitFrontmatter(src []byte) (fm []byte, body []byte, err error) {
	if !bytes.HasPrefix(src, frontmatterDelim) {
		return nil, src, nil
	}
	rest := src[len(frontmatterDelim):]
	end := bytes.Index(rest, []byte("\n---\n"))
	if end < 0 {
		// also accept trailing --- without newline at EOF
		if bytes.HasSuffix(rest, []byte("\n---")) {
			return rest[:len(rest)-len("\n---")], nil, nil
		}
		return nil, nil, errors.New("frontmatter: opening --- has no closing ---")
	}
	return rest[:end], rest[end+len("\n---\n"):], nil
}

// Parse validates and returns a Frontmatter from the YAML bytes. An empty
// input returns an empty (zero) Frontmatter -- legal for pages that have
// no NATS sources.
func Parse(yamlBytes []byte) (*Frontmatter, error) {
	fm := &Frontmatter{}
	if len(bytes.TrimSpace(yamlBytes)) == 0 {
		return fm, nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(yamlBytes))
	dec.KnownFields(true) // reject unknown top-level fields
	if err := dec.Decode(fm); err != nil {
		return nil, fmt.Errorf("frontmatter: %w", err)
	}
	if err := fm.validate(); err != nil {
		return nil, err
	}
	return fm, nil
}

func (f *Frontmatter) validate() error {
	if f.SchemaVersion != supportedSchemaVersion {
		return fmt.Errorf("frontmatter: schemaVersion %d unsupported (want %d)",
			f.SchemaVersion, supportedSchemaVersion)
	}
	seen := map[string]bool{}
	for i, s := range f.Live {
		if s.ID == "" {
			return fmt.Errorf("frontmatter: live[%d] missing id", i)
		}
		if seen[s.ID] {
			return fmt.Errorf("frontmatter: duplicate source id %q", s.ID)
		}
		seen[s.ID] = true
		kinds := 0
		if s.KV != nil {
			kinds++
		}
		if s.OS != nil {
			kinds++
		}
		if s.Req != nil {
			kinds++
		}
		if s.Stream != nil {
			kinds++
		}
		if kinds != 1 {
			return fmt.Errorf("frontmatter: live[%d] (id=%q) must declare exactly one of kv/os/req/stream (got %d)",
				i, s.ID, kinds)
		}
		if err := s.validate(); err != nil {
			return fmt.Errorf("frontmatter: live[%d] (id=%q): %w", i, s.ID, err)
		}
	}
	return nil
}

func (s Source) validate() error {
	switch {
	case s.KV != nil:
		if s.KV.Bucket == "" || s.KV.Key == "" {
			return errors.New("kv requires bucket and key")
		}
	case s.OS != nil:
		if s.OS.Bucket == "" || s.OS.Object == "" {
			return errors.New("os requires bucket and object")
		}
		if s.OS.OnChange != "" && !allowedOnChange[s.OS.OnChange] {
			return fmt.Errorf("os.onChange %q invalid (allowed: ignore, notify)", s.OS.OnChange)
		}
	case s.Req != nil:
		if s.Req.Subject == "" {
			return errors.New("req requires subject")
		}
	case s.Stream != nil:
		if s.Stream.Name == "" {
			return errors.New("stream requires name")
		}
	}
	return nil
}

// FindSource returns the Source with the given id, or nil.
func (f *Frontmatter) FindSource(id string) *Source {
	if f == nil {
		return nil
	}
	for i := range f.Live {
		if f.Live[i].ID == id {
			return &f.Live[i]
		}
	}
	return nil
}
