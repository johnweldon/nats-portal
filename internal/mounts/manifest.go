// Package mounts implements dynamic page mounts: URL prefixes that map
// to NATS KV buckets or Object Store buckets. The set of pages a user
// sees is naturally filtered by the user's NATS credentials -- the
// underlying List operations only return what the JWT/perms allow, so
// no separate "filter" layer is needed in the binary.
//
// v1 supports KV and OS mounts. Stream mounts are v2 per the plan.
package mounts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const supportedManifestVersion = 1

// ManifestFile is the canonical file name read from the layered FS to
// declare dynamic mounts.
const ManifestFile = "sources.yaml"

// Manifest is the parsed sources.yaml. Strict-decode: unknown fields
// at any level produce an error rather than being silently ignored.
type Manifest struct {
	Version int     `yaml:"version"`
	Mounts  []Mount `yaml:"mounts"`
}

// Mount is one declared URL-prefix-to-NATS-source binding. Exactly one
// of KV / OS / Stream must be non-nil.
type Mount struct {
	Prefix      string       `yaml:"prefix"`
	KV          *KVMount     `yaml:"kv,omitempty"`
	OS          *OSMount     `yaml:"os,omitempty"`
	Stream      *StreamMount `yaml:"stream,omitempty"`
	PublishedBy string       `yaml:"publishedBy,omitempty"` // optional static attribution shown on index and stream pages
}

// KVMount declares a KV bucket as a tree of pages.
type KVMount struct {
	Bucket     string `yaml:"bucket"`
	KeyAllow   string `yaml:"keyAllow,omitempty"`   // default: ^[a-z0-9._/-]+$
	KeyToPath  string `yaml:"keyToPath,omitempty"`  // identity (default) | dot-to-slash
	IndexAt    string `yaml:"indexAt,omitempty"`    // default: same as Prefix
	IndexTitle string `yaml:"indexTitle,omitempty"` // default: bucket name
	OnChange   string `yaml:"onChange,omitempty"`   // ignore | notify (default)
	MaxItems   int    `yaml:"maxItems,omitempty"`   // default 1000
}

// OSMount declares an Object Store bucket as a list of downloads.
type OSMount struct {
	Bucket      string `yaml:"bucket"`
	ObjectAllow string `yaml:"objectAllow,omitempty"` // default: ^[a-zA-Z0-9._/-]+$
	IndexAt     string `yaml:"indexAt,omitempty"`     // default: same as Prefix
	IndexTitle  string `yaml:"indexTitle,omitempty"`  // default: bucket name
	OnChange    string `yaml:"onChange,omitempty"`    // ignore | notify (default)
	MaxItems    int    `yaml:"maxItems,omitempty"`    // default 1000
}

// StreamMount declares a JetStream stream as a list of pages, one per
// message. Exactly one of KV / OS / Stream must be non-nil on a Mount.
//
// Example sources.yaml entry:
//
//   - prefix: /feed/
//     stream:
//     name: FEED
//     filter: feed.>
//     orderBy: time-desc
//     limit: 50
//     itemUrl: "seq-{{.Sequence}}"
//     maxItems: 1000
//     pageSize: 50
//     indexAt: /feed/
//     indexTitle: Feed
type StreamMount struct {
	Name       string `yaml:"name"`                 // JetStream stream name (required)
	Filter     string `yaml:"filter,omitempty"`     // subject filter (default: all subjects)
	OrderBy    string `yaml:"orderBy,omitempty"`    // time-desc (default) | time-asc | seq-desc | seq-asc
	Limit      int    `yaml:"limit,omitempty"`      // items shown on index (default 50)
	ItemUrl    string `yaml:"itemUrl,omitempty"`    // Go template for per-message URL segment (default "seq-{{.Sequence}}")
	IndexAt    string `yaml:"indexAt,omitempty"`    // default: same as Prefix
	IndexTitle string `yaml:"indexTitle,omitempty"` // default: stream name
	MaxItems   int    `yaml:"maxItems,omitempty"`   // hard ceiling (default 1000)
	PageSize   int    `yaml:"pageSize,omitempty"`   // reserved for future pagination (default 50)
}

// LoadManifest reads ManifestFile from fsys, parses it, and validates.
// Returns nil with no error if the file is absent.
//
// For callers that need bundle-layer trust enforcement, use
// LoadManifestWithBundle instead.
func LoadManifest(fsys fs.FS) (*Manifest, error) {
	return LoadManifestWithBundle(fsys, "", false)
}

// BundleLayerer is satisfied by *content.Layered; used to detect whether
// the manifest file was served from the bundle layer vs the override or embed.
type BundleLayerer interface {
	BundleDir() string
	Open(string) (fs.File, error)
}

// LoadManifestWithBundle reads ManifestFile from fsys. When bundleBucket is
// non-empty, it checks whether the manifest originates from the bundle layer
// (by probing bundleLayerer.BundleDir()). If it does and trustBundle is
// false, the bundle manifest is rejected with a logged INFO line (audit=true).
// If trustBundle is true, a prominent INFO line is logged naming the source.
//
// Returns nil with no error if the file is absent.
func LoadManifestWithBundle(fsys fs.FS, bundleBucket string, trustBundle bool) (*Manifest, error) {
	b, err := fs.ReadFile(fsys, ManifestFile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", ManifestFile, err)
	}

	// Detect whether the manifest came from the bundle layer.
	if bundleBucket != "" {
		fromBundle := manifestFromBundle(fsys, b)
		if fromBundle {
			if !trustBundle {
				slog.Info(
					"bundle: ignoring sources.yaml from bundle (use -trust-bundle-config to enable)",
					"audit", true,
					"bucket", bundleBucket,
				)
				return nil, nil
			}
			// Compute a short digest of the manifest content for the audit log.
			import_sha256 := sha256Content(b)
			slog.Info(
				"bundle: honoring sources.yaml from bundle",
				"audit", true,
				"bucket", bundleBucket,
				"digest_prefix", import_sha256,
			)
		}
	}

	return ParseManifest(b)
}

// manifestFromBundle reports whether the manifest in fsys originates from
// the bundle layer. It does so by checking if fsys implements BundleLayerer
// and, if so, whether the file is readable directly from the bundle dir.
func manifestFromBundle(fsys fs.FS, content []byte) bool {
	bl, ok := fsys.(BundleLayerer)
	if !ok {
		return false
	}
	dir := bl.BundleDir()
	if dir == "" {
		return false
	}
	// Read from the bundle dir directly to compare.
	bundleFS := &bundleDirFS{dir: dir}
	bc, err := fs.ReadFile(bundleFS, ManifestFile)
	if err != nil {
		return false
	}
	return string(bc) == string(content)
}

// bundleDirFS is a minimal fs.FS over an OS directory, used only inside
// manifestFromBundle to avoid importing the content package (cycle).
type bundleDirFS struct{ dir string }

func (d *bundleDirFS) Open(name string) (fs.File, error) {
	return os.Open(filepath.Join(d.dir, filepath.FromSlash(name)))
}

// sha256Content returns the first 8 hex chars of sha256(b).
func sha256Content(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])[:8]
}

// ParseManifest validates and returns a Manifest from raw YAML bytes.
func ParseManifest(b []byte) (*Manifest, error) {
	m := &Manifest{}
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true) // reject unknown top-level fields
	if err := dec.Decode(m); err != nil {
		return nil, fmt.Errorf("parse %s: %w", ManifestFile, err)
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Manifest) validate() error {
	if m.Version != supportedManifestVersion {
		return fmt.Errorf("%s: version %d unsupported (want %d)",
			ManifestFile, m.Version, supportedManifestVersion)
	}
	for i := range m.Mounts {
		if err := (&m.Mounts[i]).validate(); err != nil {
			return fmt.Errorf("%s: mounts[%d]: %w", ManifestFile, i, err)
		}
	}
	return nil
}

func (m *Mount) validate() error {
	if m.Prefix == "" {
		return errors.New("missing prefix")
	}
	if !strings.HasPrefix(m.Prefix, "/") {
		return fmt.Errorf("prefix %q must start with /", m.Prefix)
	}
	if !strings.HasSuffix(m.Prefix, "/") {
		return fmt.Errorf("prefix %q must end with /", m.Prefix)
	}
	if strings.Contains(m.Prefix, "//") || strings.Contains(m.Prefix, "..") {
		return fmt.Errorf("prefix %q contains // or ..", m.Prefix)
	}
	kinds := 0
	if m.KV != nil {
		kinds++
		if err := m.KV.validate(); err != nil {
			return fmt.Errorf("kv: %w", err)
		}
	}
	if m.OS != nil {
		kinds++
		if err := m.OS.validate(); err != nil {
			return fmt.Errorf("os: %w", err)
		}
	}
	if m.Stream != nil {
		kinds++
		if err := m.Stream.validate(); err != nil {
			return fmt.Errorf("stream: %w", err)
		}
	}
	if kinds != 1 {
		return errors.New("must declare exactly one of kv/os/stream")
	}
	return nil
}

func (k *KVMount) validate() error {
	if k.Bucket == "" {
		return errors.New("missing bucket")
	}
	if err := validateKeyToPath(k.KeyToPath); err != nil {
		return err
	}
	if err := validateOnChange(k.OnChange); err != nil {
		return err
	}
	return nil
}

func (o *OSMount) validate() error {
	if o.Bucket == "" {
		return errors.New("missing bucket")
	}
	if err := validateOnChange(o.OnChange); err != nil {
		return err
	}
	return nil
}

func (s *StreamMount) validate() error {
	if s.Name == "" {
		return errors.New("missing name")
	}
	if err := validateStreamOrderBy(s.OrderBy); err != nil {
		return err
	}
	return nil
}

func validateStreamOrderBy(mode string) error {
	switch mode {
	case "", "time-desc", "time-asc", "seq-desc", "seq-asc":
		return nil
	}
	return fmt.Errorf("orderBy %q invalid (allowed: time-desc, time-asc, seq-desc, seq-asc)", mode)
}

func validateKeyToPath(mode string) error {
	switch mode {
	case "", "identity", "dot-to-slash":
		return nil
	}
	return fmt.Errorf("keyToPath %q invalid (allowed: identity, dot-to-slash)", mode)
}

func validateOnChange(mode string) error {
	switch mode {
	case "", "ignore", "notify":
		return nil
	case "reload":
		return errors.New("onChange=reload is v2; use ignore or notify in v1")
	}
	return fmt.Errorf("onChange %q invalid (allowed: ignore, notify)", mode)
}
