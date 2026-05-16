// Package mounts implements dynamic page mounts: URL prefixes that map
// to NATS KV buckets or Object Store buckets. The set of pages a user
// sees is naturally filtered by the user's NATS credentials -- the
// underlying List operations only return what the JWT/perms allow, so
// no separate "filter" layer is needed in the binary.
//
// v1 supports KV and OS mounts. Stream mounts are v2 per the plan.
package mounts

import (
	"errors"
	"fmt"
	"io/fs"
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
// of KV / OS must be non-nil.
type Mount struct {
	Prefix      string   `yaml:"prefix"`
	KV          *KVMount `yaml:"kv,omitempty"`
	OS          *OSMount `yaml:"os,omitempty"`
	PublishedBy string   `yaml:"publishedBy,omitempty"` // optional static attribution shown on index and KV pages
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

// LoadManifest reads ManifestFile from the layered FS, parses it, and
// validates. Returns nil with no error if the file is absent (the
// embedded site doesn't ship a manifest by default and that's fine --
// the binary just has no dynamic mounts).
func LoadManifest(fsys fs.FS) (*Manifest, error) {
	b, err := fs.ReadFile(fsys, ManifestFile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", ManifestFile, err)
	}
	return ParseManifest(b)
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
	if kinds != 1 {
		return errors.New("must declare exactly one of kv/os")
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
