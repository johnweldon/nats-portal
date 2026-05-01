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
		case _, ok := <-w.fsw.Events:
			if !ok {
				return
			}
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
