// Package content owns the layered file system that backs the site:
// an optional override directory next to the binary, falling back to
// the compiled-in embed.FS. The override always wins.
package content

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// Layered is an fs.FS over [override-dir, embed.FS]. If override is the
// zero value, only the embed.FS layer is consulted.
type Layered struct {
	override string // absolute path; "" if no override layer
	embedded fs.FS
}

// NewLayered builds a Layered. If overrideDir is non-empty and exists as
// a directory, it is recorded as the priority layer. A non-existent or
// non-directory overrideDir is silently ignored — local-first means the
// embed-only mode is the default friendly path.
func NewLayered(overrideDir string, embedded fs.FS) (*Layered, error) {
	if embedded == nil {
		return nil, errors.New("content: embedded fs.FS required")
	}
	var abs string
	if overrideDir != "" {
		a, err := filepath.Abs(overrideDir)
		if err != nil {
			return nil, err
		}
		if info, err := os.Stat(a); err == nil && info.IsDir() {
			abs = a
		}
	}
	return &Layered{override: abs, embedded: embedded}, nil
}

// OverrideDir returns the absolute path of the override layer, or "" if none.
func (l *Layered) OverrideDir() string { return l.override }

// Open implements fs.FS. Override is consulted first; embed is the fallback.
func (l *Layered) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if l.override != "" {
		f, err := os.Open(filepath.Join(l.override, filepath.FromSlash(name)))
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return l.embedded.Open(name)
}

// ReadDir merges directory entries from both layers. Override entries
// shadow embed entries with the same name. Result is sorted.
func (l *Layered) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	seen := map[string]fs.DirEntry{}
	if l.override != "" {
		if entries, err := os.ReadDir(filepath.Join(l.override, filepath.FromSlash(name))); err == nil {
			for _, e := range entries {
				seen[e.Name()] = e
			}
		}
	}
	if entries, err := fs.ReadDir(l.embedded, name); err == nil {
		for _, e := range entries {
			if _, exists := seen[e.Name()]; !exists {
				seen[e.Name()] = e
			}
		}
	} else if l.override == "" {
		return nil, err
	}
	out := make([]fs.DirEntry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}
