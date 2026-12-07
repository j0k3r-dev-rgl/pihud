package sources

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	_ "modernc.org/sqlite"
)

func TestRefreshUsesBoundLiveSessionAndMetrics(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("HERDR_SOCKET_PATH", "/tmp/herdr.sock")
	// Another pane's session must not replace the extension's explicit binding.
	bin := filepath.Join(root, "herdr")
	script := `#!/bin/sh
printf '%s\n' '{"result":{"pane":{"pane_id":"w1:p1","agent":"pi","agent_status":"idle","cwd":"/wrong","agent_session":{"value":"/wrong/session.jsonl"}}}}'
`
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))
	session := filepath.Join(root, "active.jsonl")
	appendLines(t, session, `{"type":"message","message":{"role":"assistant","model":"old-model","usage":{"input":100,"output":20,"totalTokens":120}}}`)
	path := livePath("w1:p1")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	writeLive := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeLive(`{"seq":1,"sessionPath":"` + session + `","cwd":"` + root + `","model":"selected","provider":"p","thinking":"high","context":42000,"limit":200000,"kind":"tool","label":"bash","detail":"go test","state":"working","input":244,"output":24,"cacheRead":17280,"cacheWrite":0,"cost":0.1,"tps":57.6,"tpsSource":"pi"}`)
	src := New()
	defer src.Close()
	st := src.Refresh("w1:p1", root)
	if st.SessionPath != session || st.Cwd != root || st.Session.Model != "selected" || st.Session.Thinking != "high" || st.Session.Context != 42000 || st.Session.Limit != 200000 || st.AgentStatus != "working" || st.Session.Input != 244 || st.Session.Output != 24 || st.Session.CacheRead != 17280 || st.Session.TPS != 57.6 || st.Session.Cost != 0.1 {
		t.Fatalf("live binding not applied: %+v", st)
	}
	next := filepath.Join(root, "new.jsonl")
	appendLines(t, next, `{"type":"model_change","modelId":"fresh"}`)
	writeLive(`{"seq":2,"sessionPath":"` + next + `","cwd":"` + root + `","state":"idle","context":0}`)
	st = src.Refresh("w1:p1", root)
	if st.SessionPath != next || st.Session.Input != 0 || st.Session.Context != 0 || st.Session.Model != "fresh" {
		t.Fatalf("session switch retained old metrics: %+v", st)
	}
	writeLive(`{"seq":3,"sessionPath":"` + session + `","cwd":"` + root + `","state":"idle","context":null,"contextKnown":false,"percent":null,"input":0,"output":0,"tpsSource":"pi","tps":null}`)
	st = src.Refresh("w1:p1", root)
	if !st.Session.ContextUnknown || st.Session.Context != 0 || st.Session.Input != 0 || st.Session.Output != 0 || st.Session.TPS != 0 {
		t.Fatalf("unknown context/zero metrics must not reuse JSONL values: %+v", st.Session)
	}
	writeLive(`{"seq":4,"sessionPath":"` + session + `","sessionId":"one","cwd":"` + root + `","panels":{"quota":{"lines":["private account"]},"mem":{"lines":["memory body"]},"todo":{"lines":[],"todo":{"title":"private-todo-title","steps":[{"text":"private-todo-step","status":"open"}]}}}}`)
	st = src.Refresh("w1:p1", root)
	if len(st.Panels.Quota.Lines) != 1 || st.Panels.Todo.Todo == nil || st.Panels.Todo.Todo.Title != "private-todo-title" {
		t.Fatalf("missing panels: %+v", st.Panels)
	}
	encoded, err := json.Marshal(st)
	if err != nil || strings.Contains(string(encoded), "private account") || strings.Contains(string(encoded), "memory body") || strings.Contains(string(encoded), "private-todo") {
		t.Fatal("human-only data leaked into --json")
	}
	writeLive(`{"seq":5,"sessionPath":"","sessionId":"two","cwd":"` + root + `","state":"idle"}`)
	st = src.Refresh("w1:p1", root)
	if st.SessionPath != "" || st.Session.Model != "" || len(st.Panels.Quota.Lines) != 0 || st.Panels.Todo.Todo != nil {
		t.Fatalf("ephemeral session reused herdr binding: %+v", st)
	}
}

func createTestHistoryDB(t *testing.T, dir string) (string, *sql.DB) {
	t.Helper()
	dbPath := filepath.Join(dir, "subagents-history.sqlite")
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
CREATE TABLE subagent_tasks (
  id TEXT, display_name TEXT, cwd TEXT, session_id TEXT, agent TEXT, status TEXT,
  last_activity TEXT, output_preview TEXT, model TEXT, effort TEXT,
  usage_input INTEGER, usage_output INTEGER, usage_context_tokens INTEGER,
  usage_cost REAL, started_at TEXT, ended_at TEXT, task TEXT, created_at TEXT
)`)
	if err != nil {
		t.Fatal(err)
	}
	return dbPath, db
}

func TestSourcesSkipsSQLiteQueriesWhenUnchangedAndRefreshesOnChange(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("HERDR_SOCKET_PATH", "/tmp/herdr.sock")

	dbPath, db := createTestHistoryDB(t, root)
	t.Setenv("PI_SUBAGENTS_HISTORY_DB_PATH", dbPath)

	_, err := db.Exec(`INSERT INTO subagent_tasks VALUES
 ('t1','first', ?, 's1', 'worker','running','working','p','m1','high',10,2,12,0.1,'a','','task 1','2026-01-01')`, root)
	if err != nil {
		t.Fatal(err)
	}

	session := filepath.Join(root, "s.jsonl")
	appendLines(t, session, `{"type":"model_change","modelId":"m1"}`)
	liveFile := livePath("w1:p1")
	if err := os.MkdirAll(filepath.Dir(liveFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(liveFile, []byte(`{"seq":1,"sessionPath":"`+session+`","sessionId":"s1","cwd":"`+root+`","state":"idle"}`), 0600); err != nil {
		t.Fatal(err)
	}

	var queries atomic.Int32
	src := New()
	defer src.Close()
	src.queryLoader = func(db *sql.DB, cwd, sessionID string, limit int) ([]Task, Counts, error) {
		queries.Add(1)
		return loadScopedTasks(db, cwd, sessionID, limit)
	}

	// First Refresh queries both project and session scopes (2 calls).
	st := src.Refresh("w1:p1", root)
	if len(st.Tasks) != 1 || st.Counts.Running != 1 || len(st.SessionTasks) != 1 || st.SessionCounts.Running != 1 {
		t.Fatalf("initial subagents missing: %+v", st)
	}
	if got := queries.Load(); got != 2 {
		t.Fatalf("expected 2 initial queryLoader calls, got %d", got)
	}

	// Repeated Refresh with unchanged DB/WAL and scope must execute 0 SQLite queries.
	for i := 0; i < 4; i++ {
		st2 := src.Refresh("w1:p1", root)
		if len(st2.Tasks) != 1 || len(st2.SessionTasks) != 1 || st2.Counts.Running != 1 {
			t.Fatalf("cached subagents lost on repeat %d: %+v", i, st2)
		}
	}
	if got := queries.Load(); got != 2 {
		t.Fatalf("expected 0 additional SQLite queries on unchanged Refresh, got total %d", got)
	}

	// Lightweight RefreshSubagents also executes 0 SQLite queries and returns false when unchanged.
	// Install a trap herdr binary to prove RefreshSubagents never spawns herdr.
	trapBin := filepath.Join(root, "herdr")
	if err := os.WriteFile(trapBin, []byte("#!/bin/sh\nexit 99\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+":"+os.Getenv("PATH"))

	if src.RefreshSubagents(&st) {
		t.Fatal("RefreshSubagents must return false when DB/WAL and scope are unchanged")
	}
	if got := queries.Load(); got != 2 {
		t.Fatalf("RefreshSubagents executed SQLite queries while unchanged: total %d", got)
	}

	// Writing a new row changes the WAL file; RefreshSubagents must detect it and reload.
	_, err = db.Exec(`INSERT INTO subagent_tasks VALUES
 ('t2','second', ?, 's1', 'worker','completed','done','p','m1','low',10,2,12,0.1,'a','b','task 2','2026-01-02')`, root)
	if err != nil {
		t.Fatal(err)
	}
	if !src.RefreshSubagents(&st) {
		t.Fatal("RefreshSubagents must return true after DB/WAL change")
	}
	if len(st.Tasks) != 2 || st.Counts.Completed != 1 || len(st.SessionTasks) != 2 {
		t.Fatalf("updated subagents not loaded: tasks=%d counts=%+v", len(st.Tasks), st.Counts)
	}
	if got := queries.Load(); got != 4 {
		t.Fatalf("expected 4 total queryLoader calls after DB write, got %d", got)
	}

	// Changing sessionID must invalidate cache and reload promptly.
	st.SessionID = "s2"
	if !src.RefreshSubagents(&st) {
		t.Fatal("RefreshSubagents must return true after sessionID change")
	}
	if len(st.SessionTasks) != 0 || st.SessionCounts.Running != 0 {
		t.Fatalf("session switch retained stale session tasks: %+v", st.SessionTasks)
	}
	if got := queries.Load(); got <= 4 {
		t.Fatalf("expected reload on sessionID change, got %d", got)
	}
}

func TestSourcesBoundsTaskRowsWhilePreservingExactCounts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("HERDR_SOCKET_PATH", "/tmp/herdr.sock")

	dbPath, db := createTestHistoryDB(t, root)
	t.Setenv("PI_SUBAGENTS_HISTORY_DB_PATH", dbPath)

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO subagent_tasks VALUES (?, '', ?, 's1', 'worker', ?, 'act', 'prev', 'm1', 'low', 1, 1, 2, 0.01, 'a', 'b', 'task', ?)`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 235; i++ {
		status := "completed"
		if i < 5 {
			status = "running"
		} else if i < 15 {
			status = "failed"
		} else if i < 20 {
			status = "cancelled"
		}
		if _, err := stmt.Exec(fmt.Sprintf("t%03d", i), root, status, fmt.Sprintf("2026-01-01T00:%02d:%02d", i/60, i%60)); err != nil {
			t.Fatal(err)
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	session := filepath.Join(root, "s.jsonl")
	appendLines(t, session, `{"type":"model_change","modelId":"m1"}`)
	liveFile := livePath("w1:p1")
	if err := os.MkdirAll(filepath.Dir(liveFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(liveFile, []byte(`{"seq":1,"sessionPath":"`+session+`","sessionId":"s1","cwd":"`+root+`","state":"idle"}`), 0600); err != nil {
		t.Fatal(err)
	}

	src := New()
	defer src.Close()
	st := src.Refresh("w1:p1", root)
	if len(st.Tasks) != DefaultTaskLimit || len(st.SessionTasks) != DefaultTaskLimit {
		t.Fatalf("expected bounded task count %d, got tasks=%d sessionTasks=%d", DefaultTaskLimit, len(st.Tasks), len(st.SessionTasks))
	}
	if st.Counts.Running != 5 || st.Counts.Failed != 10 || st.Counts.Other != 5 || st.Counts.Completed != 215 {
		t.Fatalf("aggregate counts must remain exact under row bound: %+v", st.Counts)
	}
	if st.SessionCounts != st.Counts {
		t.Fatalf("session counts must remain exact under row bound: %+v", st.SessionCounts)
	}
}
