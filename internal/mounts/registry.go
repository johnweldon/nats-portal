package mounts

import (
	"fmt"
	"sort"
	"strings"
)

// Registry holds the resolved set of dynamic mounts. Built once at
// startup from a Manifest; never mutated thereafter.
type Registry struct {
	entries []*Entry
}

// Entry is one resolved mount with its compiled PathMap.
type Entry struct {
	Mount   *Mount
	PathMap *PathMap
}

// MaxItems returns the effective enumeration cap for this entry.
func (e *Entry) MaxItems() int {
	switch {
	case e.Mount.KV != nil && e.Mount.KV.MaxItems > 0:
		return e.Mount.KV.MaxItems
	case e.Mount.OS != nil && e.Mount.OS.MaxItems > 0:
		return e.Mount.OS.MaxItems
	case e.Mount.Stream != nil && e.Mount.Stream.MaxItems > 0:
		return e.Mount.Stream.MaxItems
	}
	return defaultMaxItems
}

const defaultMaxItems = 1000

// IndexAt returns the URL where this mount's generated index page is
// served (defaults to the mount's prefix).
func (e *Entry) IndexAt() string {
	switch {
	case e.Mount.KV != nil && e.Mount.KV.IndexAt != "":
		return e.Mount.KV.IndexAt
	case e.Mount.OS != nil && e.Mount.OS.IndexAt != "":
		return e.Mount.OS.IndexAt
	case e.Mount.Stream != nil && e.Mount.Stream.IndexAt != "":
		return e.Mount.Stream.IndexAt
	}
	return e.Mount.Prefix
}

// IndexTitle returns the index page title (defaults to the bucket name).
func (e *Entry) IndexTitle() string {
	switch {
	case e.Mount.KV != nil:
		if e.Mount.KV.IndexTitle != "" {
			return e.Mount.KV.IndexTitle
		}
		return e.Mount.KV.Bucket
	case e.Mount.OS != nil:
		if e.Mount.OS.IndexTitle != "" {
			return e.Mount.OS.IndexTitle
		}
		return e.Mount.OS.Bucket
	case e.Mount.Stream != nil:
		if e.Mount.Stream.IndexTitle != "" {
			return e.Mount.Stream.IndexTitle
		}
		return e.Mount.Stream.Name
	}
	return ""
}

// NewRegistry builds a Registry from a parsed Manifest.
//
// Two startup-fatal checks beyond what manifest validation already does:
//
//   - Prefix overlap: any two prefixes where one is a prefix of the
//     other (including equal) is rejected. `/wiki/` and `/wiki/runbooks/`
//     would both match a request to `/wiki/runbooks/foo`; refusing to
//     start prevents nondeterministic dispatch.
//   - PathMap compilation: invalid keyAllow regex or unknown keyToPath
//     mode at this layer would already have failed manifest.validate(),
//     but if a user injects a custom regex via override, we re-check
//     here.
//
// A nil manifest is allowed and yields an empty registry.
func NewRegistry(m *Manifest) (*Registry, error) {
	r := &Registry{}
	if m == nil {
		return r, nil
	}
	for i := range m.Mounts {
		mt := &m.Mounts[i]
		entry := &Entry{Mount: mt}
		var err error
		switch {
		case mt.KV != nil:
			entry.PathMap, err = NewKVPathMap(mt.KV.KeyAllow, mt.KV.KeyToPath)
		case mt.OS != nil:
			entry.PathMap, err = NewOSPathMap(mt.OS.ObjectAllow)
		}
		if err != nil {
			return nil, fmt.Errorf("mount %q: %w", mt.Prefix, err)
		}
		r.entries = append(r.entries, entry)
	}
	if err := r.checkPrefixOverlaps(); err != nil {
		return nil, err
	}
	// Sort by prefix length descending so the longest prefix wins on
	// lookup. After overlap check this is purely ergonomic — no two
	// prefixes can share a suffix relationship — but keeping a stable
	// order makes the registry's behavior easy to reason about.
	sort.SliceStable(r.entries, func(i, j int) bool {
		return len(r.entries[i].Mount.Prefix) > len(r.entries[j].Mount.Prefix)
	})
	return r, nil
}

func (r *Registry) checkPrefixOverlaps() error {
	for i := range r.entries {
		for j := i + 1; j < len(r.entries); j++ {
			a := r.entries[i].Mount.Prefix
			b := r.entries[j].Mount.Prefix
			if a == b || strings.HasPrefix(a, b) || strings.HasPrefix(b, a) {
				return fmt.Errorf("mount prefix overlap: %q and %q "+
					"(one is a prefix of the other; refuse to start "+
					"to prevent nondeterministic dispatch)", a, b)
			}
		}
	}
	return nil
}

// Lookup returns the Entry whose Prefix matches a leading slice of the
// URL path, or nil if no mount matches.
func (r *Registry) Lookup(urlPath string) *Entry {
	for _, e := range r.entries {
		if strings.HasPrefix(urlPath, e.Mount.Prefix) {
			return e
		}
	}
	return nil
}

// LookupIndex returns the Entry whose IndexAt is exactly urlPath.
// Used by the page handler to render a generated index.
func (r *Registry) LookupIndex(urlPath string) *Entry {
	for _, e := range r.entries {
		if e.IndexAt() == urlPath || strings.TrimSuffix(e.IndexAt(), "/") == urlPath {
			return e
		}
	}
	return nil
}

// Entries returns a defensive copy of the registry's entries.
func (r *Registry) Entries() []*Entry {
	out := make([]*Entry, len(r.entries))
	copy(out, r.entries)
	return out
}
