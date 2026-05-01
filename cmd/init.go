package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	contentembed "github.com/johnweldon/nats-portal/content"
)

// runInit walks the embedded content FS and writes every file to a
// directory on disk. The result is a self-contained working copy of the
// default site that the user can edit; running the binary from that
// directory's parent (or with -content-dir pointing at it) picks up
// the override files via the layered FS.
//
// Refuses to write into a non-empty directory unless -force is set, so
// nobody accidentally splatters embed contents on top of their own work.
func runInit(args []string) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	force := fs.Bool("force", false, "overwrite an existing non-empty target directory")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	target := "./content"
	if fs.NArg() > 0 {
		target = fs.Arg(0)
	}

	if err := ensureExtractTarget(target, *force); err != nil {
		fmt.Fprintf(os.Stderr, "init: %v\n", err)
		return exitConfig
	}

	written, err := extractEmbedTo(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintf(os.Stderr, "init: wrote %d files to %s\n", written, target)
	return exitOK
}

// ensureExtractTarget creates target if it doesn't exist; if it does
// exist and is non-empty, refuses unless force=true.
func ensureExtractTarget(target string, force bool) error {
	info, err := os.Stat(target)
	if errors.Is(err, os.ErrNotExist) {
		return os.MkdirAll(target, 0o755)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a directory", target)
	}
	if force {
		return nil
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("%s is not empty (pass -force to overwrite)", target)
	}
	return nil
}

// extractEmbedTo walks contentembed.FS and mirrors the tree under
// target. Returns the number of files written.
func extractEmbedTo(target string) (int, error) {
	count := 0
	err := fs.WalkDir(contentembed.FS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Embed.go itself is a Go source file at the package root --
		// skip it. The fs.WalkDir root "." also yields the root
		// directory entry; mkdir for that is a no-op since target
		// already exists.
		if path == "." {
			return nil
		}
		if path == "embed.go" {
			return nil
		}
		dest := filepath.Join(target, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		data, err := fs.ReadFile(contentembed.FS, path)
		if err != nil {
			return fmt.Errorf("read embed %s: %w", path, err)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", dest, err)
		}
		count++
		return nil
	})
	return count, err
}
