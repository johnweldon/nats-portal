package content

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---- validateTarEntry: the v2 tarball-safety contract ----

func TestValidateTarEntry_RejectsAbsolutePath(t *testing.T) {
	root := t.TempDir()
	err := validateTarEntry(&tar.Header{Name: "/etc/passwd", Typeflag: tar.TypeReg}, root)
	if err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Errorf("err = %v, want absolute-path rejection", err)
	}
}

func TestValidateTarEntry_RejectsDotDotInCleanedPath(t *testing.T) {
	root := t.TempDir()
	err := validateTarEntry(&tar.Header{Name: "foo/../../etc/passwd", Typeflag: tar.TypeReg}, root)
	if err == nil || !strings.Contains(err.Error(), "traversal") {
		t.Errorf("err = %v, want traversal rejection", err)
	}
}

func TestValidateTarEntry_RejectsRawDotDot(t *testing.T) {
	root := t.TempDir()
	// `a/../b` cleans to `b` (no `..`), so the raw-segments check is what
	// catches this. Pins both defenses.
	err := validateTarEntry(&tar.Header{Name: "a/../b", Typeflag: tar.TypeReg}, root)
	if err == nil || !strings.Contains(err.Error(), "traversal") {
		t.Errorf("err = %v, want traversal rejection on raw segments", err)
	}
}

func TestValidateTarEntry_RejectsSymlinkEvenInsideRoot(t *testing.T) {
	root := t.TempDir()
	err := validateTarEntry(&tar.Header{
		Name:     "link",
		Linkname: "target", // would resolve inside root, but still rejected
		Typeflag: tar.TypeSymlink,
	}, root)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want symlink rejection", err)
	}
}

func TestValidateTarEntry_RejectsSymlinkPointingOutsideRoot(t *testing.T) {
	root := t.TempDir()
	err := validateTarEntry(&tar.Header{
		Name:     "evil",
		Linkname: "../../etc/passwd",
		Typeflag: tar.TypeSymlink,
	}, root)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want symlink rejection", err)
	}
}

func TestValidateTarEntry_RejectsUnknownTypeFlag(t *testing.T) {
	root := t.TempDir()
	for _, flag := range []byte{tar.TypeChar, tar.TypeBlock, tar.TypeFifo, tar.TypeLink} {
		err := validateTarEntry(&tar.Header{Name: "x", Typeflag: flag}, root)
		if err == nil || !strings.Contains(err.Error(), "type-flag") {
			t.Errorf("flag %d: err = %v, want type-flag rejection", flag, err)
		}
	}
}

func TestValidateTarEntry_AcceptsRegAndDir(t *testing.T) {
	root := t.TempDir()
	for _, flag := range []byte{tar.TypeReg, tar.TypeDir} {
		err := validateTarEntry(&tar.Header{Name: "ok/path", Typeflag: flag}, root)
		if err != nil {
			t.Errorf("flag %d: err = %v, want nil", flag, err)
		}
	}
}

// ---- extractTarGz: oversized payload rejection ----

func TestExtractTarGz_RejectsOversizedSingleFile(t *testing.T) {
	root := t.TempDir()
	// Build a tarball whose header declares Size > maxFileBytes. We
	// allocate maxFileBytes+1 bytes of zeros because tar.Writer enforces
	// header.Size == actual bytes written; the alloc is ~50 MB once per
	// test run, acceptable for a security-critical check.
	big := bytes.Repeat([]byte{0}, maxFileBytes+1)
	tgz := buildTarGz(t, []tarFile{{name: "big.bin", data: big}})
	err := extractTarGz(bytes.NewReader(tgz), root)
	if err == nil || !strings.Contains(err.Error(), "size cap") {
		t.Errorf("err = %v, want per-file size-cap rejection", err)
	}
}

func TestExtractTarGz_AcceptsWellFormedSmallBundle(t *testing.T) {
	root := t.TempDir()
	tgz := buildTarGz(t, []tarFile{
		{name: "pages/hello.md", data: []byte("# Hello\n")},
		{name: "static/x.css", data: []byte("/* css */")},
	})
	if err := extractTarGz(bytes.NewReader(tgz), root); err != nil {
		t.Fatalf("extractTarGz: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "pages/hello.md"))
	if err != nil {
		t.Fatalf("read extracted: %v", err)
	}
	if string(got) != "# Hello\n" {
		t.Errorf("content = %q", got)
	}
}

func TestExtractTarGz_RejectsNonGzipStream(t *testing.T) {
	root := t.TempDir()
	err := extractTarGz(strings.NewReader("not a gzip stream"), root)
	if err == nil || !strings.Contains(err.Error(), "gzip") {
		t.Errorf("err = %v, want gzip rejection", err)
	}
}

// ---- AccountHash + BundleDir: cache-path identity scoping ----

func TestAccountHash_DistinctIdentitiesProduceDistinctHashes(t *testing.T) {
	a := AccountHash("creds", "/home/alice/me.creds")
	b := AccountHash("creds", "/home/bob/me.creds")
	c := AccountHash("nkey", "/home/alice/me.creds")
	if a == b || a == c || b == c {
		t.Errorf("collisions: a=%s b=%s c=%s", a, b, c)
	}
	if len(a) != 16 {
		t.Errorf("hash len = %d, want 16", len(a))
	}
}

func TestAccountHash_StableForSameInputs(t *testing.T) {
	a := AccountHash("token", "abc123")
	b := AccountHash("token", "abc123")
	if a != b {
		t.Errorf("not deterministic: %s vs %s", a, b)
	}
}

func TestBundleDir_LayoutScopedByAccountHash(t *testing.T) {
	d1, err := BundleDir("hash-alice", "site", "deadbeef")
	if err != nil {
		t.Fatal(err)
	}
	d2, err := BundleDir("hash-bob", "site", "deadbeef")
	if err != nil {
		t.Fatal(err)
	}
	if d1 == d2 {
		t.Errorf("same dir for different account hashes: %s == %s", d1, d2)
	}
	if !strings.Contains(d1, "hash-alice") || !strings.Contains(d1, "site") || !strings.Contains(d1, "deadbeef") {
		t.Errorf("layout missing expected segments: %s", d1)
	}
}

// ---- PullBundle: atomic write semantics ----

func TestPullBundle_AtomicWriteOnExtractError(t *testing.T) {
	// HOME override so the cache lives under t.TempDir().
	t.Setenv("HOME", t.TempDir())

	// Build a tarball whose first entry will be rejected by validateTarEntry,
	// causing extractTarGz to fail. The cache dir must NOT exist after.
	tgz := buildTarGz(t, []tarFile{{name: "../escape", data: []byte("evil")}})
	getter := &fakeOSGetter{payload: tgz}

	cfg := BundleConfig{
		Bucket:      "test-bundle",
		AuthHash:    "acct-test",
		PollTimeout: 0, // not used; PullBundle is one-shot here
	}
	_, err := PullBundle(context.Background(), getter, cfg)
	if err == nil || !strings.Contains(err.Error(), "extract") {
		t.Fatalf("err = %v, want extract failure", err)
	}

	// Locate the would-be cache dir and assert it does NOT exist.
	parent := filepath.Join(os.Getenv("HOME"), ".cache", "nats-portal", cfg.AuthHash, cfg.Bucket)
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		// No promoted cache dir should be present (only possibly the .tmp
		// is acceptable to leave behind on failure if it wasn't fully
		// cleaned -- assert there's no non-.tmp dir).
		if !strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("found promoted cache dir after extract error: %s", e.Name())
		}
	}
}

func TestPullBundle_CacheReuseOnSecondPull(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	tgz := buildTarGz(t, []tarFile{
		{name: "pages/h.md", data: []byte("# h")},
	})
	getter := &fakeOSGetter{payload: tgz}
	cfg := BundleConfig{Bucket: "reuse-bundle", AuthHash: "acct-reuse"}

	dir1, err := PullBundle(context.Background(), getter, cfg)
	if err != nil {
		t.Fatalf("first pull: %v", err)
	}
	dir2, err := PullBundle(context.Background(), getter, cfg)
	if err != nil {
		t.Fatalf("second pull: %v", err)
	}
	if dir1 != dir2 {
		t.Errorf("dir1 = %s, dir2 = %s; want same (cache reuse on digest match)", dir1, dir2)
	}
}

// ---- BundleLayerer integration with *Layered ----

func TestLayered_BundleLayerPrecedence(t *testing.T) {
	bundleDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(bundleDir, "x.md"), []byte("from-bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	embedded := fakeFS{"x.md": []byte("from-embed")}
	l, _ := NewLayered("", embedded)
	l.SetBundleDir(bundleDir)
	got, err := fs.ReadFile(l, "x.md")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "from-bundle" {
		t.Errorf("content = %q, want from-bundle (bundle > embed)", got)
	}
}

func TestLayered_OverrideBeatsBundle(t *testing.T) {
	overrideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(overrideDir, "x.md"), []byte("from-override"), 0o600); err != nil {
		t.Fatal(err)
	}
	bundleDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(bundleDir, "x.md"), []byte("from-bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	embedded := fakeFS{"x.md": []byte("from-embed")}
	l, _ := NewLayered(overrideDir, embedded)
	l.SetBundleDir(bundleDir)
	got, err := fs.ReadFile(l, "x.md")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "from-override" {
		t.Errorf("content = %q, want from-override (override > bundle)", got)
	}
}

// ---- test helpers ----

type tarFile struct {
	name string
	data []byte
}

func buildTarGz(t *testing.T, files []tarFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name:     f.name,
			Mode:     0o600,
			Size:     int64(len(f.data)),
			Typeflag: tar.TypeReg,
		}); err != nil {
			t.Fatalf("WriteHeader: %v", err)
		}
		if _, err := tw.Write(f.data); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tw.Close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gz.Close: %v", err)
	}
	return buf.Bytes()
}

type fakeOSGetter struct {
	payload []byte
	err     error
}

func (f *fakeOSGetter) OSGet(_ context.Context, _, _ string, w io.Writer) error {
	if f.err != nil {
		return f.err
	}
	_, err := w.Write(f.payload)
	return err
}

// fakeFS is a minimal fs.FS over an in-memory map[string][]byte.
// Used where fstest.MapFS overhead isn't needed.
type fakeFS map[string][]byte

func (f fakeFS) Open(name string) (fs.File, error) {
	data, ok := f[name]
	if !ok {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return &fakeFile{name: name, data: data}, nil
}

type fakeFile struct {
	name string
	data []byte
	read int
}

func (f *fakeFile) Stat() (fs.FileInfo, error) {
	return &fakeStat{name: f.name, size: int64(len(f.data))}, nil
}

func (f *fakeFile) Read(p []byte) (int, error) {
	if f.read >= len(f.data) {
		return 0, io.EOF
	}
	n := copy(p, f.data[f.read:])
	f.read += n
	return n, nil
}
func (f *fakeFile) Close() error { return nil }

type fakeStat struct {
	name string
	size int64
}

func (s *fakeStat) Name() string       { return s.name }
func (s *fakeStat) Size() int64        { return s.size }
func (s *fakeStat) Mode() os.FileMode  { return 0o400 }
func (s *fakeStat) ModTime() time.Time { return time.Time{} }
func (s *fakeStat) IsDir() bool        { return false }
func (s *fakeStat) Sys() any           { return nil }

// ensure errors import is used (sentinel below is only referenced in
// one test path that may compile out under coverage trimming).
var _ = errors.New
