package mounts

import (
	"testing"
)

func TestKVPathMapDefaultAllow(t *testing.T) {
	pm, err := NewKVPathMap("", "")
	if err != nil {
		t.Fatal(err)
	}
	good := []string{"home", "wiki/runbook", "deploy.guide", "a-b_c/d.e"}
	for _, k := range good {
		if !pm.AllowKey(k) {
			t.Errorf("default allow rejected good key %q", k)
		}
	}
}

func TestKVPathMapRejectsTraversalAndReserved(t *testing.T) {
	pm, _ := NewKVPathMap("", "")
	bad := []string{
		"..",
		"../etc/passwd",
		"a/../b",
		"has space",
		"has?query",
		"has#frag",
		"Capital",  // default is lowercase only
		"",         // empty
		"\xff\x00", // binary garbage
	}
	for _, k := range bad {
		if pm.AllowKey(k) {
			t.Errorf("default allow accepted bad key %q", k)
		}
	}
}

func TestKVPathMapDotToSlashRoundTrip(t *testing.T) {
	pm, err := NewKVPathMap("", "dot-to-slash")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		key, path string
	}{
		{"home", "home"},
		{"wiki.runbook.deploy", "wiki/runbook/deploy"},
		{"a.b.c", "a/b/c"},
	}
	for _, tc := range cases {
		got, ok := pm.KeyToPath(tc.key)
		if !ok || got != tc.path {
			t.Errorf("KeyToPath(%q) = %q,%v want %q,true", tc.key, got, ok, tc.path)
		}
		back, ok := pm.PathToKey(tc.path)
		if !ok || back != tc.key {
			t.Errorf("PathToKey(%q) = %q,%v want %q,true", tc.path, back, ok, tc.key)
		}
	}
}

func TestKVPathMapIdentityRoundTrip(t *testing.T) {
	pm, _ := NewKVPathMap("", "identity")
	for _, k := range []string{"foo", "wiki/runbooks", "a-b/c.d"} {
		got, ok := pm.KeyToPath(k)
		if !ok || got != k {
			t.Errorf("identity KeyToPath(%q) = %q,%v", k, got, ok)
		}
		back, ok := pm.PathToKey(k)
		if !ok || back != k {
			t.Errorf("identity PathToKey(%q) = %q,%v", k, back, ok)
		}
	}
}

func TestPathToKeyRejectsTraversalAfterTransform(t *testing.T) {
	pm, _ := NewKVPathMap("", "identity")
	if _, ok := pm.PathToKey("../escape"); ok {
		t.Error("PathToKey accepted ../escape")
	}
	if _, ok := pm.PathToKey("a/../b"); ok {
		t.Error("PathToKey accepted a/../b")
	}
}

func TestKeyToPathRefusesBadKey(t *testing.T) {
	pm, _ := NewKVPathMap("", "identity")
	if _, ok := pm.KeyToPath("../escape"); ok {
		t.Error("KeyToPath accepted ../escape")
	}
}

func TestOSPathMapPermitsMixedCase(t *testing.T) {
	pm, err := NewOSPathMap("")
	if err != nil {
		t.Fatal(err)
	}
	if !pm.AllowKey("README.PDF") {
		t.Error("OS default should permit mixed-case object names")
	}
}

func TestNewKVPathMapInvalidRegex(t *testing.T) {
	if _, err := NewKVPathMap("(unclosed", ""); err == nil {
		t.Error("want error for invalid regex")
	}
}

func TestNewKVPathMapInvalidMode(t *testing.T) {
	if _, err := NewKVPathMap("", "weird-mode"); err == nil {
		t.Error("want error for invalid keyToPath mode")
	}
}
