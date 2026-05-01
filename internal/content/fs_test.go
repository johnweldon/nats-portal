package content

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestNewLayeredEmbedOnly(t *testing.T) {
	emb := fstest.MapFS{"hello.md": &fstest.MapFile{Data: []byte("# hi")}}
	l, err := NewLayered("", emb)
	if err != nil {
		t.Fatalf("NewLayered: %v", err)
	}
	if l.OverrideDir() != "" {
		t.Errorf("OverrideDir = %q, want \"\"", l.OverrideDir())
	}
	got, err := fs.ReadFile(l, "hello.md")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "# hi" {
		t.Errorf("content = %q, want %q", got, "# hi")
	}
}

func TestNewLayeredIgnoresMissingOverride(t *testing.T) {
	emb := fstest.MapFS{"hello.md": &fstest.MapFile{Data: []byte("e")}}
	l, err := NewLayered("/no/such/path/hopefully/12345", emb)
	if err != nil {
		t.Fatalf("NewLayered: %v", err)
	}
	if l.OverrideDir() != "" {
		t.Errorf("OverrideDir = %q, want \"\" (missing path silently ignored)", l.OverrideDir())
	}
}

func TestOverrideShadowsEmbed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.md"), []byte("override"), 0o600); err != nil {
		t.Fatal(err)
	}
	emb := fstest.MapFS{"hello.md": &fstest.MapFile{Data: []byte("embed")}}
	l, err := NewLayered(dir, emb)
	if err != nil {
		t.Fatalf("NewLayered: %v", err)
	}
	got, err := fs.ReadFile(l, "hello.md")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "override" {
		t.Errorf("content = %q, want %q (override should win)", got, "override")
	}
}

func TestEmbedFallback(t *testing.T) {
	dir := t.TempDir()
	emb := fstest.MapFS{"only-in-embed.md": &fstest.MapFile{Data: []byte("e")}}
	l, _ := NewLayered(dir, emb)
	got, err := fs.ReadFile(l, "only-in-embed.md")
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != "e" {
		t.Errorf("content = %q, want %q", got, "e")
	}
}

func TestReadDirMergesAndOverrideWins(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "a.md"), []byte("override-a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages", "shared.md"), []byte("override-shared"), 0o600); err != nil {
		t.Fatal(err)
	}
	emb := fstest.MapFS{
		"pages/b.md":      &fstest.MapFile{Data: []byte("embed-b")},
		"pages/shared.md": &fstest.MapFile{Data: []byte("embed-shared")},
	}
	l, _ := NewLayered(dir, emb)
	entries, err := l.ReadDir("pages")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	gotNames := make([]string, len(entries))
	for i, e := range entries {
		gotNames[i] = e.Name()
	}
	wantNames := []string{"a.md", "b.md", "shared.md"}
	if !equalStrings(gotNames, wantNames) {
		t.Fatalf("entries = %v, want %v", gotNames, wantNames)
	}
	// shared.md must read from override
	got, _ := fs.ReadFile(l, "pages/shared.md")
	if string(got) != "override-shared" {
		t.Errorf("shared.md = %q, want %q", got, "override-shared")
	}
}

func TestOpenInvalidPath(t *testing.T) {
	emb := fstest.MapFS{}
	l, _ := NewLayered("", emb)
	_, err := l.Open("../escape")
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want *fs.PathError", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
