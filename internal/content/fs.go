// Package content owns the layered file system that backs the site:
// an optional override directory next to the binary, an optional bundle
// layer pulled from a NATS Object Store bucket, and the compiled-in
// embed.FS. The layered priority is: override > bundle > embed.
package content

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// Layered is an fs.FS over [override-dir, bundle-dir, embed.FS]. If a
// layer path is the zero value, that layer is skipped.
type Layered struct {
	override string // absolute path; "" if no override layer
	bundle   string // absolute path to extracted bundle cache dir; "" if none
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

// SetBundleDir records the extracted bundle cache directory. Callers
// invoke this after a successful PullBundle. Pass "" to clear the layer.
func (l *Layered) SetBundleDir(dir string) { l.bundle = dir }

// BundleDir returns the current bundle layer directory, or "" if none.
func (l *Layered) BundleDir() string { return l.bundle }

// osDirFS is a thin fs.FS wrapper around an OS directory.
type osDirFS string

func (d osDirFS) Open(name string) (fs.File, error) {
	return os.Open(filepath.Join(string(d), filepath.FromSlash(name)))
}

// Open implements fs.FS. Layers are consulted in priority order:
// override > bundle > embed.
func (l *Layered) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	// Override layer.
	if l.override != "" {
		f, err := os.Open(filepath.Join(l.override, filepath.FromSlash(name)))
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	// Bundle layer.
	if l.bundle != "" {
		f, err := os.Open(filepath.Join(l.bundle, filepath.FromSlash(name)))
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return l.embedded.Open(name)
}

// ReadDir merges directory entries from all active layers. Higher-priority
// layers shadow lower-priority layers for entries with the same name.
// Result is sorted.
func (l *Layered) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	seen := map[string]fs.DirEntry{}

	readOSDir := func(dir string) {
		if entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(name))); err == nil {
			for _, e := range entries {
				if _, exists := seen[e.Name()]; !exists {
					seen[e.Name()] = e
				}
			}
		}
	}

	if l.override != "" {
		readOSDir(l.override)
	}
	if l.bundle != "" {
		readOSDir(l.bundle)
	}
	if entries, err := fs.ReadDir(l.embedded, name); err == nil {
		for _, e := range entries {
			if _, exists := seen[e.Name()]; !exists {
				seen[e.Name()] = e
			}
		}
	} else if l.override == "" && l.bundle == "" {
		return nil, err
	}

	out := make([]fs.DirEntry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}
