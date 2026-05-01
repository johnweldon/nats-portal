package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/johnweldon/nats-portal/internal/natsclient"
)

func TestAuthModeName(t *testing.T) {
	tests := []struct {
		name string
		auth natsclient.Auth
		want string
	}{
		{"creds", natsclient.Auth{Creds: "/x.creds"}, "creds"},
		{"nkey", natsclient.Auth{NKey: "/x.nk"}, "nkey"},
		{"userpass", natsclient.Auth{User: "u", Password: "p"}, "userpass"},
		{"token", natsclient.Auth{Token: "t"}, "token"},
		{"mtls", natsclient.Auth{TLSCert: "/c.pem", TLSKey: "/k.pem"}, "mtls"},
		{"anonymous", natsclient.Auth{URL: "nats://x"}, "anonymous"},
		{"creds beats userpass", natsclient.Auth{Creds: "/x.creds", User: "u"}, "creds"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := authModeName(tt.auth); got != tt.want {
				t.Errorf("authModeName = %q, want %q", got, tt.want)
			}
		})
	}
}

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
	// Just exercise both branches; we can't easily assert the slog
	// level from here without poking at the default handler, so this
	// is mainly a "doesn't panic, sets default" smoke test.
	configureLogger(false)
	configureLogger(true)
}
