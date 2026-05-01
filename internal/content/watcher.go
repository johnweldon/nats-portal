package content

import (
	"io/fs"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// debounceWindow collapses bursty editor save events (atomic-rename, .swp,
// fsync) into a single broadcast.
const debounceWindow = 200 * time.Millisecond

// interestingExt is the extension allow-list for content changes that
// should trigger a browser reload. Editor temp files (.swp, ~), OS
// metadata (.DS_Store), and unrelated tooling artifacts are filtered
// out so spurious events don't reload the user's open tab mid-click.
var interestingExt = map[string]bool{
	".md":   true,
	".html": true,
	".tmpl": true,
	".yaml": true,
	".yml":  true,
	".css":  true,
	".js":   true,
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".svg":  true,
}

func isInteresting(path string) bool {
	base := filepath.Base(path)
	if base == "" || base[0] == '.' {
		return false // hidden / .DS_Store / .swp / .git/...
	}
	if base[len(base)-1] == '~' {
		return false // emacs / vim backup files
	}
	return interestingExt[filepath.Ext(base)]
}

// Watcher fans fsnotify events out to N subscribers as a single
// "something changed" signal. Subscribers receive on a buffered channel;
// a slow subscriber drops the signal rather than blocking the broadcast.
type Watcher struct {
	mu   sync.Mutex
	subs []chan struct{}
	done chan struct{}
	fsw  *fsnotify.Watcher
}

// NewWatcher creates a Watcher rooted at dir. If dir is empty, returns a
// no-op Watcher whose Subscribe channels never fire — used when there is
// no override directory to watch.
func NewWatcher(dir string) (*Watcher, error) {
	w := &Watcher{done: make(chan struct{})}
	if dir == "" {
		return w, nil
	}
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if err := addRecursive(fsw, dir); err != nil {
		_ = fsw.Close()
		return nil, err
	}
	w.fsw = fsw
	go w.run()
	return w, nil
}

// Active reports whether the watcher is actually watching a directory.
// A no-op Watcher (built with NewWatcher("")) returns false; its
// Subscribe channel never fires. Callers can use this to skip opening
// long-lived SSE streams that would never produce events.
func (w *Watcher) Active() bool { return w.fsw != nil }

// Subscribe returns a channel that fires (with capacity 1) whenever the
// watched directory changes. The channel is never closed; callers should
// stop reading when their context cancels.
func (w *Watcher) Subscribe() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	ch := make(chan struct{}, 1)
	w.subs = append(w.subs, ch)
	return ch
}

// Close stops the watcher loop and releases the fsnotify handle.
func (w *Watcher) Close() error {
	select {
	case <-w.done:
		// already closed
	default:
		close(w.done)
	}
	if w.fsw != nil {
		return w.fsw.Close()
	}
	return nil
}

func (w *Watcher) run() {
	var timer *time.Timer
	for {
		select {
		case <-w.done:
			if timer != nil {
				timer.Stop()
			}
			return
		case ev, ok := <-w.fsw.Events:
			if !ok {
				return
			}
			if !isInteresting(ev.Name) {
				slog.Debug("watcher: ignored event", "path", ev.Name, "op", ev.Op.String())
				continue
			}
			slog.Debug("watcher: event", "path", ev.Name, "op", ev.Op.String())
			if timer == nil {
				timer = time.AfterFunc(debounceWindow, w.broadcast)
			} else {
				timer.Reset(debounceWindow)
			}
		case err, ok := <-w.fsw.Errors:
			if !ok {
				return
			}
			slog.Warn("content watcher error", "err", err)
		}
	}
}

func (w *Watcher) broadcast() {
	w.mu.Lock()
	subs := append([]chan struct{}(nil), w.subs...)
	w.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
			// subscriber not ready; drop -- next change will signal again
		}
	}
}

func addRecursive(fsw *fsnotify.Watcher, root string) error {
	return filepath.Walk(root, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return fsw.Add(path)
		}
		return nil
	})
}
