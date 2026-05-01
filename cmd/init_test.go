package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInitWritesEmbeddedSiteToFreshDir(t *testing.T) {
	target := filepath.Join(t.TempDir(), "out")
	code := runInit([]string{target})
	if code != exitOK {
		t.Fatalf("runInit exit = %d, want 0", code)
	}
	for _, want := range []string{
		"pages/index.md",
		"pages/about.md",
		"pages/release-notes.md",
		"sources.yaml",
		"static/css/site.css",
		"static/js/site.js",
		"static/js/login.js",
	} {
		if _, err := os.Stat(filepath.Join(target, want)); err != nil {
			t.Errorf("missing extracted file %s: %v", want, err)
		}
	}
}

func TestInitDoesNotWriteEmbedGoSource(t *testing.T) {
	target := filepath.Join(t.TempDir(), "out")
	if code := runInit([]string{target}); code != exitOK {
		t.Fatalf("runInit exit = %d", code)
	}
	if _, err := os.Stat(filepath.Join(target, "embed.go")); !os.IsNotExist(err) {
		t.Errorf("embed.go should not be extracted; stat err = %v", err)
	}
}

func TestInitRefusesNonEmptyDirWithoutForce(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "existing.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	code := runInit([]string{target})
	if code != exitConfig {
		t.Fatalf("runInit exit = %d, want %d (config error)", code, exitConfig)
	}
	// User's file untouched.
	if _, err := os.Stat(filepath.Join(target, "existing.txt")); err != nil {
		t.Errorf("existing file got removed: %v", err)
	}
}

func TestInitForceOverwritesNonEmpty(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "existing.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	code := runInit([]string{"-force", target})
	if code != exitOK {
		t.Fatalf("runInit -force exit = %d, want 0", code)
	}
	// Embedded site contents should now be present alongside existing.
	if _, err := os.Stat(filepath.Join(target, "pages", "index.md")); err != nil {
		t.Errorf("force did not extract: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "existing.txt")); err != nil {
		t.Errorf("force should not delete pre-existing files: %v", err)
	}
}

func TestInitDefaultsToContentDir(t *testing.T) {
	cwd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if code := runInit(nil); code != exitOK {
		t.Fatalf("runInit nil-args exit = %d", code)
	}
	if _, err := os.Stat("./content/pages/index.md"); err != nil {
		t.Errorf("default ./content target not used: %v", err)
	}
}

func TestInitFileAtTargetPath(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "blocker")
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	code := runInit([]string{target})
	if code != exitConfig {
		t.Fatalf("runInit exit = %d, want %d (target is a file)", code, exitConfig)
	}
}
