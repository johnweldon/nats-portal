package cmd

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveContentDirExplicitFlagWins(t *testing.T) {
	// With a flag value, resolveContentDir returns it unchanged even
	// if the directory doesn't exist (the caller layer handles that).
	if got := resolveContentDir("/some/explicit/path"); got != "/some/explicit/path" {
		t.Errorf("got %q, want explicit flag value", got)
	}
}

func TestResolveContentDirFindsDefaultDir(t *testing.T) {
	cwd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	tmp := t.TempDir()
	if err := os.Mkdir(filepath.Join(tmp, "content"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	if got := resolveContentDir(""); got != "./content" {
		t.Errorf("got %q, want ./content", got)
	}
}

func TestResolveContentDirReturnsEmptyWhenNoDefault(t *testing.T) {
	cwd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	if err := os.Chdir(t.TempDir()); err != nil { // no ./content here
		t.Fatal(err)
	}
	if got := resolveContentDir(""); got != "" {
		t.Errorf("got %q, want empty (no ./content present)", got)
	}
}

func TestLoopbackListenerBindsLoopbackOnly(t *testing.T) {
	ln, err := loopbackListener(0)
	if err != nil {
		t.Fatalf("loopbackListener: %v", err)
	}
	defer ln.Close()
	addr := ln.Addr().String()
	if addr == "" {
		t.Fatal("empty Addr")
	}
	// 127.0.0.1:<port> shape
	if addr[:9] != "127.0.0.1" {
		t.Errorf("Addr = %q, want 127.0.0.1 prefix", addr)
	}
}

func TestConfigureLoggerSwitchesLevel(t *testing.T) {
	// Verify the default handler actually accepts the corresponding
	// level after each configureLogger call.
	configureLogger(false)
	if !slog.Default().Enabled(t.Context(), slog.LevelInfo) {
		t.Error("INFO not enabled after configureLogger(false)")
	}
	if slog.Default().Enabled(t.Context(), slog.LevelDebug) {
		t.Error("DEBUG should NOT be enabled at INFO level")
	}

	configureLogger(true)
	if !slog.Default().Enabled(t.Context(), slog.LevelDebug) {
		t.Error("DEBUG not enabled after configureLogger(true)")
	}
}
