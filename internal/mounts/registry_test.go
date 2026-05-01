package mounts

import (
	"strings"
	"testing"
)

func mfst(prefixes ...string) *Manifest {
	m := &Manifest{Version: 1}
	for _, p := range prefixes {
		m.Mounts = append(m.Mounts, Mount{
			Prefix: p,
			KV:     &KVMount{Bucket: "b"},
		})
	}
	return m
}

func TestNewRegistryEmpty(t *testing.T) {
	r, err := NewRegistry(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Entries()) != 0 {
		t.Errorf("nil manifest should yield empty registry, got %d entries", len(r.Entries()))
	}
}

func TestNewRegistryOverlapEqual(t *testing.T) {
	_, err := NewRegistry(mfst("/wiki/", "/wiki/"))
	if err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("want overlap error, got %v", err)
	}
}

func TestNewRegistryOverlapPrefixOf(t *testing.T) {
	_, err := NewRegistry(mfst("/wiki/", "/wiki/runbooks/"))
	if err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("want overlap error, got %v", err)
	}
}

func TestNewRegistryDisjointOK(t *testing.T) {
	r, err := NewRegistry(mfst("/wiki/", "/docs/", "/articles/"))
	if err != nil {
		t.Fatalf("disjoint mounts should be ok: %v", err)
	}
	if len(r.Entries()) != 3 {
		t.Errorf("entries = %d, want 3", len(r.Entries()))
	}
}

func TestRegistryLookupMatchesPrefix(t *testing.T) {
	r, _ := NewRegistry(mfst("/wiki/", "/docs/"))
	if e := r.Lookup("/wiki/foo"); e == nil || e.Mount.Prefix != "/wiki/" {
		t.Errorf("Lookup(/wiki/foo) = %+v", e)
	}
	if e := r.Lookup("/docs/x.pdf"); e == nil || e.Mount.Prefix != "/docs/" {
		t.Errorf("Lookup(/docs/x.pdf) = %+v", e)
	}
	if e := r.Lookup("/none/here"); e != nil {
		t.Errorf("Lookup(/none/here) = %+v, want nil", e)
	}
}

func TestRegistryLookupIndex(t *testing.T) {
	r, _ := NewRegistry(mfst("/wiki/"))
	// IndexAt defaults to Prefix
	if e := r.LookupIndex("/wiki/"); e == nil {
		t.Error("LookupIndex(/wiki/) returned nil")
	}
	// also accept the no-trailing-slash form (the page handler
	// canonicalizes that way)
	if e := r.LookupIndex("/wiki"); e == nil {
		t.Error("LookupIndex(/wiki) returned nil")
	}
}

func TestRegistryEntriesIsDefensiveCopy(t *testing.T) {
	r, _ := NewRegistry(mfst("/wiki/"))
	es := r.Entries()
	es[0] = nil // mutate caller's view
	if r.Entries()[0] == nil {
		t.Error("internal entries leaked through Entries()")
	}
}

func TestEntryDefaults(t *testing.T) {
	r, _ := NewRegistry(&Manifest{Version: 1, Mounts: []Mount{{
		Prefix: "/wiki/",
		KV:     &KVMount{Bucket: "wiki"},
	}}})
	e := r.Entries()[0]
	if got := e.MaxItems(); got != defaultMaxItems {
		t.Errorf("MaxItems = %d, want %d", got, defaultMaxItems)
	}
	if got := e.IndexAt(); got != "/wiki/" {
		t.Errorf("IndexAt = %q, want /wiki/", got)
	}
	if got := e.IndexTitle(); got != "wiki" {
		t.Errorf("IndexTitle = %q, want wiki", got)
	}
}

func TestEntryExplicitOverrides(t *testing.T) {
	r, _ := NewRegistry(&Manifest{Version: 1, Mounts: []Mount{{
		Prefix: "/wiki/",
		KV: &KVMount{
			Bucket:     "wiki",
			IndexAt:    "/wiki/index",
			IndexTitle: "Wiki Home",
			MaxItems:   42,
		},
	}}})
	e := r.Entries()[0]
	if got := e.MaxItems(); got != 42 {
		t.Errorf("MaxItems = %d, want 42", got)
	}
	if got := e.IndexAt(); got != "/wiki/index" {
		t.Errorf("IndexAt = %q", got)
	}
	if got := e.IndexTitle(); got != "Wiki Home" {
		t.Errorf("IndexTitle = %q", got)
	}
}
