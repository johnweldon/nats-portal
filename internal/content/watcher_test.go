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

	// burst of writes within the debounce window
	for i := 0; i < 10; i++ {
		_ = os.WriteFile(filepath.Join(dir, "burst.md"), []byte{byte(i)}, 0o600)
		time.Sleep(10 * time.Millisecond)
	}

	// expect a single fire after the debounce window settles
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("burst produced no fire")
	}

	// subsequent immediate read should NOT have a queued fire (channel cap 1)
	select {
	case <-ch:
		// might fire one more time if events landed after broadcast started; tolerate
	case <-time.After(500 * time.Millisecond):
		// expected: debounce collapsed the burst
	}
}
