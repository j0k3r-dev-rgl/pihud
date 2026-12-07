package sources

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindPiInTabFallsBackToWorkspace(t *testing.T) {
	dir := t.TempDir()
	script := `#!/usr/bin/env bash
cat <<'JSON'
{"result":{"snapshot":{"agents":[
 {"pane_id":"w1:p9","workspace_id":"other","tab_id":"other:t1","agent":"pi","agent_session":{"value":"/x/other.jsonl"}},
 {"pane_id":"w1:p2","workspace_id":"w1","tab_id":"w1:t2","agent":"pi","agent_session":{"value":"/x/t2.jsonl"}},
 {"pane_id":"w1:p3","workspace_id":"w1","tab_id":"w1:t1","agent":"pi","agent_session":{"value":"/x/t1.jsonl"}}
]}}}
JSON
`
	bin := filepath.Join(dir, "herdr")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	p, ok := findPiInTab("w1", "w1:t1")
	if !ok || p.PaneID != "w1:p3" {
		t.Fatalf("tab match: %+v %v", p, ok)
	}
	p, ok = findPiInTab("w1", "missing")
	if !ok || p.PaneID != "w1:p2" {
		t.Fatalf("workspace fallback: %+v %v", p, ok)
	}
}
