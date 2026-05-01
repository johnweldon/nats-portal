package natsclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuthMode(t *testing.T) {
	cases := []struct {
		name string
		auth Auth
		want string
	}{
		{"creds-only", Auth{Creds: "/x.creds"}, "creds"},
		{"nkey-only", Auth{NKey: "/x.nk"}, "nkey"},
		{"userpass-only", Auth{User: "u", Password: "p"}, "userpass"},
		{"token-only", Auth{Token: "t"}, "token"},
		{"mtls-only", Auth{TLSCert: "/c", TLSKey: "/k"}, "mtls"},
		{"anonymous", Auth{URL: "nats://x"}, "anonymous"},
		// Priority order assertions: when multiple are set, the
		// stronger mode wins.
		{"creds-beats-nkey", Auth{Creds: "/c", NKey: "/n"}, "creds"},
		{"creds-beats-userpass", Auth{Creds: "/c", User: "u", Password: "p"}, "creds"},
		{"creds-beats-token", Auth{Creds: "/c", Token: "t"}, "creds"},
		{"nkey-beats-userpass", Auth{NKey: "/n", User: "u", Password: "p"}, "nkey"},
		{"nkey-beats-token", Auth{NKey: "/n", Token: "t"}, "nkey"},
		{"userpass-beats-token", Auth{User: "u", Password: "p", Token: "t"}, "userpass"},
		{"mtls-only-when-no-other", Auth{TLSCert: "/c", TLSKey: "/k", Token: "t"}, "token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.auth.Mode(); got != tc.want {
				t.Errorf("Mode = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestAuthOptionsConsistencyWithMode(t *testing.T) {
	// Options() switches on Mode(), so the auth-mode option is always
	// present in opts when Mode != anonymous. We verify by counting
	// opts: Name + (auth-option if not anonymous) + TLS extras.
	dir := t.TempDir()
	credsPath := filepath.Join(dir, "fake.creds")
	if err := os.WriteFile(credsPath, []byte("dummy"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		auth     Auth
		wantOpts int // expected len after Options(); Name is always 1
	}{
		{Auth{}, 1},                                        // anonymous: just Name
		{Auth{Creds: credsPath}, 2},                        // Name + creds
		{Auth{User: "u", Password: "p"}, 2},                // Name + userpass
		{Auth{Token: "t"}, 2},                              // Name + token
		{Auth{TLSCert: "/c", TLSKey: "/k"}, 2},             // Name + mTLS
		{Auth{Token: "t", TLSCert: "/c", TLSKey: "/k"}, 3}, // Name + token + mTLS
	}
	for _, tc := range cases {
		t.Run(tc.auth.Mode(), func(t *testing.T) {
			opts, err := tc.auth.Options("test")
			if err != nil {
				t.Fatalf("Options: %v", err)
			}
			if len(opts) != tc.wantOpts {
				t.Errorf("len(opts) = %d, want %d (Mode=%q)", len(opts), tc.wantOpts, tc.auth.Mode())
			}
		})
	}
}

func TestAuthMergeFlagsOverlays(t *testing.T) {
	base := Auth{URL: "ctx://", Token: "ctx-tok"}
	got := base.MergeFlags("flag://", "", "", "alice", "pass", "")
	if got.URL != "flag://" {
		t.Errorf("URL = %q, want flag override", got.URL)
	}
	if got.User != "alice" || got.Password != "pass" {
		t.Errorf("user/pass not merged: %+v", got)
	}
	if got.Token != "ctx-tok" {
		t.Errorf("Token cleared by empty flag (should preserve context value): %q", got.Token)
	}
}

func TestLoadContextRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	ctxDir := filepath.Join(dir, "nats", "context")
	if err := os.MkdirAll(ctxDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Real `nats context save` output uses `creds`. We also accept the
	// pre-0.0.30 `user_creds` field as a fallback (tested below).
	body := `{
  "url": "nats://prod:4222",
  "creds": "/etc/nats/me.creds",
  "user": "u",
  "password": "p",
  "token": "tk",
  "ca": "/etc/ssl/ca.pem",
  "cert": "/etc/ssl/c.pem",
  "key": "/etc/ssl/k.pem",
  "tls_first": true
}`
	if err := os.WriteFile(filepath.Join(ctxDir, "prod.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := LoadContext("prod")
	if err != nil {
		t.Fatalf("LoadContext: %v", err)
	}
	want := Auth{
		URL:      "nats://prod:4222",
		Creds:    "/etc/nats/me.creds",
		User:     "u",
		Password: "p",
		Token:    "tk",
		TLSCA:    "/etc/ssl/ca.pem",
		TLSCert:  "/etc/ssl/c.pem",
		TLSKey:   "/etc/ssl/k.pem",
		TLSFirst: true,
	}
	if a != want {
		t.Errorf("Auth = %+v\nwant %+v", a, want)
	}
}

func TestLoadContextLegacyUserCredsField(t *testing.T) {
	// Pre-0.0.30 nats CLI wrote `user_creds`. We still accept it.
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	ctxDir := filepath.Join(dir, "nats", "context")
	if err := os.MkdirAll(ctxDir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"url":"nats://x","user_creds":"/legacy.creds"}`
	if err := os.WriteFile(filepath.Join(ctxDir, "old.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := LoadContext("old")
	if err != nil {
		t.Fatalf("LoadContext: %v", err)
	}
	if a.Creds != "/legacy.creds" {
		t.Errorf("legacy user_creds field not picked up: %+v", a)
	}
}

func TestLoadContextNewCredsBeatsLegacy(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	ctxDir := filepath.Join(dir, "nats", "context")
	if err := os.MkdirAll(ctxDir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"url":"nats://x","creds":"/new.creds","user_creds":"/legacy.creds"}`
	if err := os.WriteFile(filepath.Join(ctxDir, "both.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := LoadContext("both")
	if err != nil {
		t.Fatalf("LoadContext: %v", err)
	}
	if a.Creds != "/new.creds" {
		t.Errorf("new field should win over legacy: got %q", a.Creds)
	}
}

func TestLoadContextIgnoresUnknownFields(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	ctxDir := filepath.Join(dir, "nats", "context")
	_ = os.MkdirAll(ctxDir, 0o700)
	body := `{"url":"x","brand_new_field":"surprise","another":42}`
	if err := os.WriteFile(filepath.Join(ctxDir, "x.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := LoadContext("x")
	if err != nil {
		t.Fatalf("unknown fields should be ignored, not error: %v", err)
	}
	if a.URL != "x" {
		t.Errorf("URL = %q", a.URL)
	}
}

func TestLoadContextMissingFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if _, err := LoadContext("nonexistent"); err == nil {
		t.Fatal("missing context should error")
	}
}

func TestLoadContextEmptyName(t *testing.T) {
	if _, err := LoadContext(""); err == nil {
		t.Fatal("empty name should error")
	}
}

func TestResolveAuthContextThenFlags(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("NATS_CONTEXT", "")
	t.Setenv("NATS_URL", "")
	ctxDir := filepath.Join(dir, "nats", "context")
	_ = os.MkdirAll(ctxDir, 0o700)
	body := `{"url":"nats://from-ctx:4222","user":"ctxuser","password":"ctxpass"}`
	_ = os.WriteFile(filepath.Join(ctxDir, "dev.json"), []byte(body), 0o600)

	a, err := ResolveAuth("dev", "", "", "", "", "", "")
	if err != nil {
		t.Fatalf("ResolveAuth: %v", err)
	}
	if a.URL != "nats://from-ctx:4222" || a.User != "ctxuser" {
		t.Errorf("context not loaded: %+v", a)
	}

	// flag override of URL only
	a, err = ResolveAuth("dev", "nats://override:4222", "", "", "", "", "")
	if err != nil {
		t.Fatalf("ResolveAuth: %v", err)
	}
	if a.URL != "nats://override:4222" {
		t.Errorf("flag override didn't take: %+v", a)
	}
	if a.User != "ctxuser" {
		t.Errorf("context user/pass should still be present: %+v", a)
	}
}

func TestResolveAuthFallbackEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("NATS_CONTEXT", "")
	t.Setenv("NATS_URL", "nats://from-env:4222")
	a, err := ResolveAuth("", "", "", "", "", "", "")
	if err != nil {
		t.Fatalf("ResolveAuth: %v", err)
	}
	if a.URL != "nats://from-env:4222" {
		t.Errorf("NATS_URL fallback failed: %+v", a)
	}
}

func TestResolveAuthOffline(t *testing.T) {
	t.Setenv("NATS_CONTEXT", "")
	t.Setenv("NATS_URL", "")
	a, err := ResolveAuth("", "", "", "", "", "", "")
	if err != nil {
		t.Fatalf("ResolveAuth: %v", err)
	}
	if a.Configured() {
		t.Errorf("expected offline, got %+v", a)
	}
}
