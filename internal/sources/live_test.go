package sources

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadLiveWithoutFile(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if got := ReadLive("w1:p1"); got.Seq != 0 {
		t.Fatalf("expected empty event, got %+v", got)
	}
	if got := ReadLive(""); got.Seq != 0 {
		t.Fatalf("expected empty event for empty pane, got %+v", got)
	}
}

func TestReadLiveMatchesExtensionKey(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("HERDR_SOCKET_PATH", "/tmp/herdr.sock")
	path := livePath("w1:p1")
	if filepath.Dir(path) != filepath.Join(root, "j0k3r-pihud") {
		t.Fatalf("unexpected dir: %s", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"seq":7,"kind":"tool","label":"bash","detail":"go test","state":"working"}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	event := ReadLive("w1:p1")
	if event.Seq != 7 || event.Label != "bash" || event.State != "working" {
		t.Fatalf("unexpected event: %+v", event)
	}
	if other := ReadLive("w1:p2"); other.Seq != 0 {
		t.Fatalf("events must be keyed by pane, got %+v", other)
	}
}
