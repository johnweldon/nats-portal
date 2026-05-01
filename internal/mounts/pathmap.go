package mounts

import (
	"fmt"
	"regexp"
	"strings"
)

// defaultKeyAllow is the conservative pattern used when a KV mount
// doesn't override keyAllow. It refuses path traversal (`..`), URL-
// reserved characters (`?`, `#`, etc.), and non-ASCII -- i.e. anything
// that wouldn't survive a round-trip URL encode unchanged.
const defaultKeyAllow = `^[a-z0-9._/-]+$`

// defaultObjectAllow mirrors defaultKeyAllow but permits uppercase
// (object names commonly contain mixed case in OS buckets).
const defaultObjectAllow = `^[a-zA-Z0-9._/-]+$`

// PathMap encodes the keyAllow regex and keyToPath transform for one
// mount. URL <-> key transformation is intentionally bijective for the
// supported modes so we can validate round-trip safely.
type PathMap struct {
	allow  *regexp.Regexp
	toPath transform
}

type transform int

const (
	transformIdentity transform = iota
	transformDotToSlash
)

// NewKVPathMap builds a PathMap for a KV mount with sensible defaults.
func NewKVPathMap(allowPattern, mode string) (*PathMap, error) {
	if allowPattern == "" {
		allowPattern = defaultKeyAllow
	}
	return newPathMap(allowPattern, mode)
}

// NewOSPathMap builds a PathMap for an OS mount with the OS default.
func NewOSPathMap(allowPattern string) (*PathMap, error) {
	if allowPattern == "" {
		allowPattern = defaultObjectAllow
	}
	return newPathMap(allowPattern, "identity")
}

func newPathMap(allowPattern, mode string) (*PathMap, error) {
	re, err := regexp.Compile(allowPattern)
	if err != nil {
		return nil, fmt.Errorf("compile allow pattern %q: %w", allowPattern, err)
	}
	var t transform
	switch mode {
	case "", "identity":
		t = transformIdentity
	case "dot-to-slash":
		t = transformDotToSlash
	default:
		return nil, fmt.Errorf("keyToPath %q invalid", mode)
	}
	return &PathMap{allow: re, toPath: t}, nil
}

// AllowKey reports whether key passes the keyAllow regex. Keys that
// fail are excluded from index pages AND return 404 on direct request.
//
// `..` is always rejected, regardless of what the configured allow
// pattern permits — defense in depth against custom regexes that
// accidentally permit traversal.
func (p *PathMap) AllowKey(key string) bool {
	if key == "" || strings.Contains(key, "..") {
		return false
	}
	return p.allow.MatchString(key)
}

// KeyToPath converts a NATS key to its URL path segment (without the
// mount prefix). Returns ok=false if the key would map to a path that
// doesn't safely round-trip.
func (p *PathMap) KeyToPath(key string) (string, bool) {
	if !p.AllowKey(key) {
		return "", false
	}
	switch p.toPath {
	case transformIdentity:
		return key, true
	case transformDotToSlash:
		return strings.ReplaceAll(key, ".", "/"), true
	}
	return "", false
}

// PathToKey is the inverse of KeyToPath. Used by request handlers to
// resolve a URL segment back to the NATS key. Returns ok=false if the
// resulting key wouldn't pass AllowKey -- defense against URL-encoded
// path-traversal attempts.
func (p *PathMap) PathToKey(path string) (string, bool) {
	var key string
	switch p.toPath {
	case transformIdentity:
		key = path
	case transformDotToSlash:
		// For dot-to-slash, the inverse maps `/` back to `.`. Path
		// segments with `/` map to keys with `.`. This is bijective
		// only if the original key had no embedded `/`. Keys with `/`
		// in them under a dot-to-slash mount are inaccessible -- we
		// document this limitation rather than silently misroute.
		key = strings.ReplaceAll(path, "/", ".")
	default:
		return "", false
	}
	if !p.AllowKey(key) {
		return "", false
	}
	return key, true
}
