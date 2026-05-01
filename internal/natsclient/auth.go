package natsclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nats-io/nats.go"
)

// Auth captures every NATS authentication mode the binary supports.
// All fields are optional; the connect logic picks the strongest mode
// the caller supplied. Contexts populate this struct, then explicit
// flag values override individual entries.
type Auth struct {
	URL      string // nats://... (or comma-separated list)
	Creds    string // path to JWT .creds file (decentralized auth)
	NKey     string // path to nkey seed file (signed challenge auth)
	User     string // username (paired with Password)
	Password string
	Token    string // bearer token

	TLSCert  string // client cert PEM
	TLSKey   string // client key PEM
	TLSCA    string // CA bundle PEM
	TLSFirst bool   // perform TLS handshake before the NATS protocol exchange
}

// Configured reports whether at least a URL is present.
func (a Auth) Configured() bool { return a.URL != "" }

// Mode returns a one-word label for which credential path Options will
// pick. Selection order:
//
//  1. creds (.creds JWT bundle)
//  2. nkey (seed file)
//  3. userpass (user + password)
//  4. token (bearer)
//  5. mtls (when TLS cert/key set without any of the above)
//  6. anonymous
//
// Single source of truth: Options() switches on Mode() so the priority
// can be unit-tested by inspecting Mode() alone.
func (a Auth) Mode() string {
	switch {
	case a.Creds != "":
		return "creds"
	case a.NKey != "":
		return "nkey"
	case a.User != "":
		return "userpass"
	case a.Token != "":
		return "token"
	case a.TLSCert != "" || a.TLSKey != "":
		return "mtls"
	}
	return "anonymous"
}

// Options builds the nats.Option slice for this Auth. Returns an error
// if a referenced credential file cannot be read or parsed. TLS
// settings (including TLSFirst) layer on top of the auth mode.
func (a Auth) Options(name string) ([]nats.Option, error) {
	opts := []nats.Option{nats.Name(name)}
	switch a.Mode() {
	case "creds":
		opts = append(opts, nats.UserCredentials(a.Creds))
	case "nkey":
		opt, err := nats.NkeyOptionFromSeed(a.NKey)
		if err != nil {
			return nil, fmt.Errorf("nkey: %w", err)
		}
		opts = append(opts, opt)
	case "userpass":
		opts = append(opts, nats.UserInfo(a.User, a.Password))
	case "token":
		opts = append(opts, nats.Token(a.Token))
	}
	if a.TLSCert != "" || a.TLSKey != "" {
		opts = append(opts, nats.ClientCert(a.TLSCert, a.TLSKey))
	}
	if a.TLSCA != "" {
		opts = append(opts, nats.RootCAs(a.TLSCA))
	}
	if a.TLSFirst {
		opts = append(opts, nats.TLSHandshakeFirst())
	}
	return opts, nil
}

// LoadContext reads a NATS CLI context (JSON) by name from
//
//	$XDG_CONFIG_HOME/nats/context/<name>.json
//
// (defaulting to ~/.config/nats/context/<name>.json). The schema
// matches what `nats context save` writes; unknown fields are
// silently ignored so the loader can grow as the CLI grows.
func LoadContext(name string) (Auth, error) {
	if name == "" {
		return Auth{}, errors.New("nats: empty context name")
	}
	path, err := contextPath(name)
	if err != nil {
		return Auth{}, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Auth{}, fmt.Errorf("read context %q: %w", name, err)
	}
	// Field names match what `nats context save` writes today. The CLI
	// has used `creds` since at least v0.0.30; some older installs may
	// still emit `user_creds`, so we accept both.
	var raw struct {
		URL         string `json:"url"`
		Creds       string `json:"creds"`
		LegacyCreds string `json:"user_creds"` // pre-0.0.30 field
		NKey        string `json:"nkey"`
		User        string `json:"user"`
		Password    string `json:"password"`
		Token       string `json:"token"`
		CertFile    string `json:"cert"`
		KeyFile     string `json:"key"`
		CA          string `json:"ca"`
		TLSFirst    bool   `json:"tls_first"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Auth{}, fmt.Errorf("parse context %q: %w", name, err)
	}
	creds := raw.Creds
	if creds == "" {
		creds = raw.LegacyCreds
	}
	return Auth{
		URL:      raw.URL,
		Creds:    creds,
		NKey:     raw.NKey,
		User:     raw.User,
		Password: raw.Password,
		Token:    raw.Token,
		TLSCert:  raw.CertFile,
		TLSKey:   raw.KeyFile,
		TLSCA:    raw.CA,
		TLSFirst: raw.TLSFirst,
	}, nil
}

func contextPath(name string) (string, error) {
	cfg := os.Getenv("XDG_CONFIG_HOME")
	if cfg == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		cfg = filepath.Join(home, ".config")
	}
	return filepath.Join(cfg, "nats", "context", name+".json"), nil
}

// MergeFlags overlays explicit flag values onto an Auth (typically one
// just produced by LoadContext). Empty flags do not clear context-set
// fields, so callers can layer "context first, flags refine" cleanly.
func (a Auth) MergeFlags(url, creds, nkey, user, password, token string) Auth {
	if url != "" {
		a.URL = url
	}
	if creds != "" {
		a.Creds = creds
	}
	if nkey != "" {
		a.NKey = nkey
	}
	if user != "" {
		a.User = user
	}
	if password != "" {
		a.Password = password
	}
	if token != "" {
		a.Token = token
	}
	return a
}
