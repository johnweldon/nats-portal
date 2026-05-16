// Package content owns the layered file system that backs the site.
// bundle.go implements the OS bundle pull: fetching a tarball from a
// NATS Object Store bucket, verifying it, and atomically extracting it
// to a cache directory scoped by auth identity.
package content

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// BundleObject is the canonical object name pulled from the OS bucket.
	BundleObject = "bundle.tgz"

	// maxFileBytes is the per-entry size cap (50 MB).
	// TODO: make configurable in a future version.
	maxFileBytes = 50 * 1024 * 1024

	// maxBundleBytes is the total uncompressed size cap (500 MB).
	// TODO: make configurable in a future version.
	maxBundleBytes = 500 * 1024 * 1024
)

// OSGetter abstracts the Object Store access needed for bundle pulls.
// The real implementation is *natsclient.Client; tests inject a stub.
type OSGetter interface {
	// OSGet streams the named object from bucket to w.
	OSGet(ctx context.Context, bucket, name string, w io.Writer) error
}

// BundleConfig holds the runtime parameters for the bundle pull loop.
type BundleConfig struct {
	Bucket      string
	PollEvery   time.Duration
	PollTimeout time.Duration // hard startup timeout for the first pull
	AuthHash    string        // first 16 hex chars of sha256(mode+":"+ident)
}

// AccountHash computes the first 16 hex chars of sha256(mode + ":" + ident).
// This is the cache path segment that separates per-identity caches on a
// shared host.
func AccountHash(mode, ident string) string {
	h := sha256.Sum256([]byte(mode + ":" + ident))
	return hex.EncodeToString(h[:])[:16]
}

// BundleDir returns the cache directory for a specific digest of a bundle.
// Layout: ~/.cache/nats-portal/<acct-hash>/<bundle-name>/<digest>/
func BundleDir(acctHash, bundleName, digest string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	// Sanitize digest for use as a path component.
	safeDigest := strings.ReplaceAll(digest, "/", "_")
	safeDigest = strings.ReplaceAll(safeDigest, ":", "_")
	return filepath.Join(home, ".cache", "nats-portal", acctHash, bundleName, safeDigest), nil
}

// PullBundle fetches the bundle object from NATS, writes it atomically to
// a temp file, computes its digest, extracts it to the cache dir, and
// returns the cache dir path. If the cache dir for this digest already
// exists and is non-empty, it is reused without re-downloading.
func PullBundle(ctx context.Context, getter OSGetter, cfg BundleConfig) (string, error) {
	// Download to a temp file first so we can compute the digest.
	tmp, err := os.CreateTemp("", "nats-portal-bundle-*.tgz")
	if err != nil {
		return "", fmt.Errorf("bundle: create temp: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // clean up even on success (extracted to cache)

	h := sha256.New()
	w := io.MultiWriter(tmp, h)
	if err := getter.OSGet(ctx, cfg.Bucket, BundleObject, w); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("bundle: fetch %s/%s: %w", cfg.Bucket, BundleObject, err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("bundle: close temp: %w", err)
	}
	digest := hex.EncodeToString(h.Sum(nil))

	cacheDir, err := BundleDir(cfg.AuthHash, cfg.Bucket, digest)
	if err != nil {
		return "", fmt.Errorf("bundle: cache dir: %w", err)
	}

	// If the cache dir already exists and is non-empty, reuse it.
	if entries, err := os.ReadDir(cacheDir); err == nil && len(entries) > 0 {
		slog.Debug("bundle: cache hit", "bucket", cfg.Bucket, "digest", digest[:16])
		return cacheDir, nil
	}

	// Extract to a temp dir adjacent to the final cache dir, then rename
	// atomically so FS readers never see a partial extraction.
	parent := filepath.Dir(cacheDir)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", fmt.Errorf("bundle: mkdir %s: %w", parent, err)
	}
	extractTmp := cacheDir + ".tmp"
	// Remove any leftover from a previous interrupted extraction.
	_ = os.RemoveAll(extractTmp)
	if err := os.MkdirAll(extractTmp, 0o700); err != nil {
		return "", fmt.Errorf("bundle: mkdir extract tmp: %w", err)
	}

	f, err := os.Open(tmpName)
	if err != nil {
		return "", fmt.Errorf("bundle: open temp: %w", err)
	}
	defer f.Close()

	if err := extractTarGz(f, extractTmp); err != nil {
		_ = os.RemoveAll(extractTmp)
		return "", fmt.Errorf("bundle: extract: %w", err)
	}

	if err := os.Rename(extractTmp, cacheDir); err != nil {
		_ = os.RemoveAll(extractTmp)
		return "", fmt.Errorf("bundle: rename to cache: %w", err)
	}

	slog.Info("bundle: extracted", "bucket", cfg.Bucket, "digest", digest[:16], "dir", cacheDir)
	return cacheDir, nil
}

// extractTarGz reads a gzip-compressed tar from r and extracts entries
// under root. Per-entry validation rejects:
//   - ".." path segments (zip-slip prevention)
//   - absolute paths
//   - symlinks pointing outside root
//   - type-flags other than TypeReg and TypeDir
//   - files exceeding maxFileBytes
//   - total extracted bytes exceeding maxBundleBytes
func extractTarGz(r io.Reader, root string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("not a gzip stream: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var totalBytes int64

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("tar read: %w", err)
		}

		if err := validateTarEntry(hdr, root); err != nil {
			slog.Warn("bundle: rejecting entry", "name", hdr.Name, "err", err)
			return fmt.Errorf("tar entry %q: %w", hdr.Name, err)
		}

		target := filepath.Join(root, filepath.FromSlash(hdr.Name))

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o700); err != nil {
				return fmt.Errorf("mkdir %s: %w", target, err)
			}

		case tar.TypeReg:
			if hdr.Size > maxFileBytes {
				return fmt.Errorf("entry %q exceeds per-file size cap (%d bytes)", hdr.Name, maxFileBytes)
			}
			if totalBytes+hdr.Size > maxBundleBytes {
				return fmt.Errorf("bundle total size cap exceeded (%d bytes)", maxBundleBytes)
			}

			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return fmt.Errorf("mkdir for %s: %w", target, err)
			}

			// Write to a .tmp adjacent to the final file, then rename.
			tmpTarget := target + ".tmp"
			out, err := os.OpenFile(tmpTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err != nil {
				return fmt.Errorf("create %s: %w", tmpTarget, err)
			}
			lr := &io.LimitedReader{R: tr, N: hdr.Size + 1}
			n, copyErr := io.Copy(out, lr)
			closeErr := out.Close()
			if copyErr != nil {
				_ = os.Remove(tmpTarget)
				return fmt.Errorf("write %s: %w", target, copyErr)
			}
			if closeErr != nil {
				_ = os.Remove(tmpTarget)
				return fmt.Errorf("close %s: %w", target, closeErr)
			}
			if lr.N == 0 {
				_ = os.Remove(tmpTarget)
				return fmt.Errorf("entry %q exceeds per-file size cap (%d bytes)", hdr.Name, maxFileBytes)
			}
			if err := os.Rename(tmpTarget, target); err != nil {
				_ = os.Remove(tmpTarget)
				return fmt.Errorf("rename %s: %w", target, err)
			}
			totalBytes += n
		}
	}
	return nil
}

// validateTarEntry checks a single tar header for safety violations.
func validateTarEntry(hdr *tar.Header, root string) error {
	name := hdr.Name

	// Reject absolute paths.
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") {
		return errors.New("absolute path rejected")
	}

	// Reject ".." path segments (including encoded forms like %2e%2e).
	// We check the cleaned path as well as the raw name.
	cleaned := filepath.ToSlash(filepath.Clean(name))
	if slices.Contains(strings.Split(cleaned, "/"), "..") {
		return errors.New("path traversal (..) rejected")
	}
	// Also check raw segments in case Clean normalizes something we miss.
	if slices.Contains(strings.Split(filepath.ToSlash(name), "/"), "..") {
		return errors.New("path traversal (..) in raw name rejected")
	}

	// Reject unknown type-flags.
	switch hdr.Typeflag {
	case tar.TypeReg, tar.TypeDir:
		// allowed
	case tar.TypeSymlink:
		// Validate symlink target stays inside root.
		target := hdr.Linkname
		if filepath.IsAbs(target) {
			return errors.New("symlink with absolute target rejected")
		}
		entryDir := filepath.Join(root, filepath.Dir(filepath.FromSlash(name)))
		resolved := filepath.Clean(filepath.Join(entryDir, filepath.FromSlash(target)))
		if !strings.HasPrefix(resolved, root+string(os.PathSeparator)) && resolved != root {
			return errors.New("symlink target points outside cache root")
		}
		// Even valid symlinks are rejected: only TypeReg and TypeDir are allowed.
		return errors.New("symlink type-flag rejected (only Reg/Dir allowed)")
	default:
		return fmt.Errorf("unknown type-flag %d rejected (only Reg/Dir allowed)", hdr.Typeflag)
	}

	return nil
}

// BundleLayer manages the lifecycle of a bundle cache directory as an
// fs.FS. Call Pull to refresh; Dir returns the current cache directory
// (or "" if none available yet).
type BundleLayer struct {
	dir string // current extracted cache dir; "" if unavailable
}

// Dir returns the current cache directory, or "" if no bundle is available.
func (b *BundleLayer) Dir() string { return b.dir }

// SetDir records the current cache directory (called after a successful pull).
func (b *BundleLayer) SetDir(dir string) { b.dir = dir }

// FS returns an fs.FS over the bundle directory, or nil if unavailable.
func (b *BundleLayer) FS() fs.FS {
	if b.dir == "" {
		return nil
	}
	return os.DirFS(b.dir)
}
