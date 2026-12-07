package sources

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchLiveAtomicReplacementCoalescesAndStops(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	path := livePath("w1:p1")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	updates, err := WatchLive(ctx, "w1:p1")
	if err != nil {
		t.Fatal(err)
	}
	write := func(path string, seq int) {
		t.Helper()
		temp := path + ".tmp"
		if err := os.WriteFile(temp, []byte(fmt.Sprintf(`{"seq":%d,"label":"update"}`, seq)), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(temp, path); err != nil {
			t.Fatal(err)
		}
	}
	write(livePath("other"), 99)
	select {
	case <-updates:
		t.Fatal("unrelated pane woke watcher")
	case <-time.After(130 * time.Millisecond):
	}
	started := time.Now()
	for i := 1; i <= 20; i++ {
		write(path, i)
	}
	select {
	case event := <-updates:
		if elapsed := time.Since(started); elapsed < 90*time.Millisecond {
			t.Fatalf("burst was not grouped: %s", elapsed)
		}
		if event.Seq != 20 {
			t.Fatalf("wanted latest event, got %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("atomic replacement did not wake watcher")
	}
	select {
	case <-updates:
		t.Fatal("burst must be coalesced")
	case <-time.After(130 * time.Millisecond):
	}
	write(path, 21)
	select {
	case event := <-updates:
		if event.Seq != 21 {
			t.Fatalf("watch lost after rename: %+v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("watcher did not survive repeated rename")
	}
	cancel()
	select {
	case _, ok := <-updates:
		if ok {
			t.Fatal("updates after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("watcher leaked after cancellation")
	}
}

func TestWatchLiveMissingDirectoryReturnsError(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	_, err := WatchLive(context.Background(), "w1:p1")
	if err == nil {
		t.Fatal("missing watch target must report failure for periodic fallback")
	}
}
