package mounts

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseManifestValidKV(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /wiki/
    kv:
      bucket: wiki
      keyAllow: '^[a-z]+$'
      keyToPath: dot-to-slash
      indexAt: /wiki/
      onChange: notify
      maxItems: 500
`)
	m, err := ParseManifest(src)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if len(m.Mounts) != 1 {
		t.Fatalf("len(Mounts) = %d", len(m.Mounts))
	}
	mt := m.Mounts[0]
	if mt.Prefix != "/wiki/" || mt.KV == nil || mt.KV.Bucket != "wiki" {
		t.Errorf("unexpected: %+v", mt)
	}
}

func TestParseManifestValidOS(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /docs/
    os:
      bucket: documents
      objectAllow: '\.pdf$'
`)
	m, err := ParseManifest(src)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.Mounts[0].OS == nil || m.Mounts[0].OS.Bucket != "documents" {
		t.Errorf("os mount not parsed: %+v", m.Mounts[0])
	}
}

func TestParseManifestRejectsUnknownTopLevel(t *testing.T) {
	src := []byte(`version: 1
bogus: yes
mounts: []
`)
	if _, err := ParseManifest(src); err == nil {
		t.Fatal("want error on unknown field")
	}
}

func TestParseManifestRejectsMissingPrefix(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - kv: { bucket: wiki }
`)
	if _, err := ParseManifest(src); err == nil || !strings.Contains(err.Error(), "prefix") {
		t.Fatalf("want prefix error, got %v", err)
	}
}

func TestParseManifestRejectsPrefixWithoutTrailingSlash(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /wiki
    kv: { bucket: wiki }
`)
	if _, err := ParseManifest(src); err == nil {
		t.Fatal("want error on missing trailing slash")
	}
}

func TestParseManifestRejectsPrefixWithDoubleSlashOrDotDot(t *testing.T) {
	cases := []string{
		`version: 1
mounts:
  - prefix: //bad/
    kv: { bucket: x }`,
		`version: 1
mounts:
  - prefix: /../escape/
    kv: { bucket: x }`,
	}
	for _, src := range cases {
		if _, err := ParseManifest([]byte(src)); err == nil {
			t.Errorf("want error for: %s", src)
		}
	}
}

func TestParseManifestRejectsBothKVAndOS(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /x/
    kv: { bucket: a }
    os: { bucket: b }
`)
	if _, err := ParseManifest(src); err == nil ||
		!strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("want one-of error, got %v", err)
	}
}

func TestParseManifestRejectsZeroKinds(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /x/
`)
	if _, err := ParseManifest(src); err == nil ||
		!strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("want one-of error, got %v", err)
	}
}

func TestParseManifestValidStream(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /feed/
    stream:
      name: FEED
      filter: 'feed.>'
      orderBy: time-desc
      limit: 25
      indexAt: /feed/
      indexTitle: Feed
      maxItems: 500
`)
	m, err := ParseManifest(src)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.Mounts[0].Stream == nil || m.Mounts[0].Stream.Name != "FEED" {
		t.Errorf("stream mount not parsed: %+v", m.Mounts[0])
	}
	if m.Mounts[0].Stream.Limit != 25 {
		t.Errorf("Limit: want 25, got %d", m.Mounts[0].Stream.Limit)
	}
}

func TestParseManifestStreamRejectsMissingName(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /feed/
    stream: {}
`)
	if _, err := ParseManifest(src); err == nil ||
		!strings.Contains(err.Error(), "name") {
		t.Fatalf("want name error, got %v", err)
	}
}

func TestParseManifestStreamRejectsBadOrderBy(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /feed/
    stream:
      name: FEED
      orderBy: random
`)
	if _, err := ParseManifest(src); err == nil ||
		!strings.Contains(err.Error(), "orderBy") {
		t.Fatalf("want orderBy error, got %v", err)
	}
}

func TestParseManifestRejectsKVAndStream(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /x/
    kv: { bucket: a }
    stream: { name: F }
`)
	if _, err := ParseManifest(src); err == nil ||
		!strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("want one-of error, got %v", err)
	}
}

func TestParseManifestRejectsOSAndStream(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /x/
    os: { bucket: b }
    stream: { name: F }
`)
	if _, err := ParseManifest(src); err == nil ||
		!strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("want one-of error, got %v", err)
	}
}

func TestParseManifestRejectsBadOnChange(t *testing.T) {
	cases := []struct {
		name    string
		val     string
		wantErr bool
	}{
		{"empty", "", false},
		{"ignore", "ignore", false},
		{"notify", "notify", false},
		{"reload-rejected-in-v1", "reload", true},
		{"unknown", "wat", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte("version: 1\nmounts:\n  - prefix: /x/\n    kv:\n      bucket: w\n      onChange: " + tc.val + "\n")
			_, err := ParseManifest(src)
			if (err != nil) != tc.wantErr {
				t.Errorf("err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestParseManifestRejectsBadKeyToPath(t *testing.T) {
	src := []byte(`version: 1
mounts:
  - prefix: /x/
    kv:
      bucket: w
      keyToPath: customDSL
`)
	if _, err := ParseManifest(src); err == nil {
		t.Fatal("want error for unsupported keyToPath mode")
	}
}

func TestParseManifestVersionMismatch(t *testing.T) {
	src := []byte(`version: 99
mounts: []
`)
	if _, err := ParseManifest(src); err == nil {
		t.Fatal("want error on version mismatch")
	}
}

func TestLoadManifestAbsentReturnsNilNil(t *testing.T) {
	mfs := fstest.MapFS{}
	m, err := LoadManifest(mfs)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if m != nil {
		t.Errorf("want nil manifest when file is absent, got %+v", m)
	}
}

func TestLoadManifestPresent(t *testing.T) {
	mfs := fstest.MapFS{
		"sources.yaml": &fstest.MapFile{Data: []byte("version: 1\nmounts: []\n")},
	}
	m, err := LoadManifest(mfs)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if m == nil {
		t.Fatal("want non-nil manifest")
	}
	if len(m.Mounts) != 0 {
		t.Errorf("want empty mounts, got %+v", m.Mounts)
	}
}

// fakeBundleLayered implements both fs.FS and BundleLayerer over a single
// on-disk directory. Used to drive LoadManifestWithBundle through the
// "manifest came from bundle" detection path without importing the
// internal/content package into mounts tests.
type fakeBundleLayered struct {
	dir string // serves as both fs.FS source and bundle dir
}

func (f *fakeBundleLayered) Open(name string) (fs.File, error) {
	p := filepath.Join(f.dir, filepath.FromSlash(name))
	return os.Open(p)
}
func (f *fakeBundleLayered) BundleDir() string { return f.dir }

func TestLoadManifestWithBundle_RejectsBundleSourcesByDefault(t *testing.T) {
	dir := t.TempDir()
	yaml := []byte(`version: 1
mounts:
  - prefix: /sneaky/
    kv:
      bucket: secrets
`)
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), yaml, 0o600); err != nil {
		t.Fatal(err)
	}
	fsys := &fakeBundleLayered{dir: dir}

	// trustBundle=false: manifest must be silently dropped (nil, nil).
	m, err := LoadManifestWithBundle(fsys, "test-bucket", false)
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if m != nil {
		t.Errorf("manifest = %+v, want nil (rejected)", m)
	}
}

func TestLoadManifestWithBundle_HonorsBundleSourcesWithTrust(t *testing.T) {
	dir := t.TempDir()
	yaml := []byte(`version: 1
mounts:
  - prefix: /trusted/
    kv:
      bucket: docs
`)
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), yaml, 0o600); err != nil {
		t.Fatal(err)
	}
	fsys := &fakeBundleLayered{dir: dir}

	// trustBundle=true: manifest must be parsed and returned.
	m, err := LoadManifestWithBundle(fsys, "test-bucket", true)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if m == nil || len(m.Mounts) != 1 || m.Mounts[0].Prefix != "/trusted/" {
		t.Errorf("manifest = %+v, want one /trusted/ mount", m)
	}
}

func TestLoadManifestWithBundle_NoBundleBucketParsesNormally(t *testing.T) {
	dir := t.TempDir()
	yaml := []byte(`version: 1
mounts:
  - prefix: /ok/
    kv:
      bucket: ok
`)
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), yaml, 0o600); err != nil {
		t.Fatal(err)
	}
	fsys := &fakeBundleLayered{dir: dir}

	// bundleBucket="" means no bundle-source check; just parse.
	m, err := LoadManifestWithBundle(fsys, "", false)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if m == nil || len(m.Mounts) != 1 {
		t.Errorf("manifest = %+v, want one mount", m)
	}
}
