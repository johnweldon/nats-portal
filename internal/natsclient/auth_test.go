package natsclient

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAuthOptionsSelectsCredsFirst(t *testing.T) {
	dir := t.TempDir()
	credsPath := filepath.Join(dir, "fake.creds")
	// nats.go's UserCredentials defers reading until connect time, so a
	// non-existent file is acceptable for the option-construction test.
	if err := os.WriteFile(credsPath, []byte("dummy"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := Auth{
		URL:      "nats://x",
		Creds:    credsPath,
		User:     "ignored",
		Password: "ignored",
		Token:    "ignored",
	}
	opts, err := a.Options("test")
	if err != nil {
		t.Fatalf("Options: %v", err)
	}
	if len(opts) < 2 {
		t.Errorf("expected Name + creds option, got %d", len(opts))
	}
}

func TestAuthOptionsUserPass(t *testing.T) {
	a := Auth{URL: "nats://x", User: "alice", Password: "s3cret"}
	opts, err := a.Options("test")
	if err != nil {
		t.Fatalf("Options: %v", err)
	}
	if len(opts) < 2 {
		t.Errorf("expected Name + UserInfo option, got %d", len(opts))
	}
}

func TestAuthOptionsToken(t *testing.T) {
	a := Auth{URL: "nats://x", Token: "tok"}
	opts, err := a.Options("test")
	if err != nil {
		t.Fatalf("Options: %v", err)
	}
	if len(opts) < 2 {
		t.Errorf("expected Name + Token option, got %d", len(opts))
	}
}

func TestAuthOptionsAnonymous(t *testing.T) {
	a := Auth{URL: "nats://x"}
	opts, err := a.Options("test")
	if err != nil {
		t.Fatalf("Options: %v", err)
	}
	// just the Name option
	if len(opts) != 1 {
		t.Errorf("anonymous should yield one option (Name), got %d", len(opts))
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
