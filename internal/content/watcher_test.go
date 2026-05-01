package content

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcherEmptyDirNoOp(t *testing.T) {
	w, err := NewWatcher("")
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	defer w.Close()
	ch := w.Subscribe()
	select {
	case <-ch:
		t.Fatal("no-op watcher unexpectedly fired")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWatcherFiresOnFileChange(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWatcher(dir)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	defer w.Close()
	ch := w.Subscribe()

	if err := os.WriteFile(filepath.Join(dir, "hello.md"), []byte("hi"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	select {
	case <-ch:
		// success
	case <-time.After(2 * time.Second):
		t.Fatal("watcher did not fire within 2s of file change")
	}
}

func TestWatcherDebounceCollapsesBurst(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWatcher(dir)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	defer w.Close()
	ch := w.Subscribe()

	// 20 writes packed into well under the debounce window. fsnotify
	// may emit one or more events per write, so we use a tight cadence
	// and a count assertion: regardless of how many raw events arrive,
	// the debounce must collapse the burst into a small number of
	// broadcasts (much less than the write count).
	const writes = 20
	for i := range writes {
		_ = os.WriteFile(filepath.Join(dir, "burst.md"), []byte{byte(i)}, 0o600)
		time.Sleep(2 * time.Millisecond)
	}

	// Drain everything that arrives within a generous budget. The
	// invariant under test: debounce drastically reduces fire count
	// below the write count.
	deadline := time.After(2 * time.Second)
	idle := time.NewTimer(800 * time.Millisecond)
	defer idle.Stop()
	fires := 0
	for {
		select {
		case <-ch:
			fires++
			// reset the idle timer; if more fires keep arriving, the
			// debounce isn't collapsing as expected
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(800 * time.Millisecond)
		case <-idle.C:
			if fires == 0 {
				t.Fatal("burst produced no fire")
			}
			// debounce should keep fires well below the write count
			if fires >= writes/2 {
				t.Errorf("debounce did not collapse burst: %d fires for %d writes", fires, writes)
			}
			return
		case <-deadline:
			t.Fatalf("test exceeded wall-clock budget; fires=%d", fires)
			return
		}
	}
}
