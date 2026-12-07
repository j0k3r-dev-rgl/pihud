package sources

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestLoadTasksOrdersRunningFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.sqlite")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`
CREATE TABLE subagent_tasks (
  id TEXT, display_name TEXT, cwd TEXT, agent TEXT, status TEXT,
  last_activity TEXT, output_preview TEXT, model TEXT, effort TEXT,
  usage_input INTEGER, usage_output INTEGER, usage_context_tokens INTEGER,
  usage_cost REAL, started_at TEXT, ended_at TEXT, task TEXT, created_at TEXT
)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO subagent_tasks VALUES
 ('t1','', '/repo','worker','completed','done','ok','m1','low',10,2,12,0.1,'a','b','task one','2026-01-01'),
 ('t2','', '/repo','worker','running','tool completed: bash','working','m2','high',20,4,24,0.2,'a','','task two','2026-01-02'),
 ('t3','', '/repo','worker','failed','error','boom','m1','low',30,6,36,0.3,'a','b','task three','2026-01-03'),
 ('t4','', '/other','worker','running','x','y','m1','low',1,1,1,0,'a','','other','2026-01-04')`)
	if err != nil {
		t.Fatal(err)
	}

	ro, err := openHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()

	tasks, counts, err := loadTasks(ro, "/repo", 10)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Running != 1 || counts.Completed != 1 || counts.Failed != 1 || counts.Other != 0 {
		t.Fatalf("counts: %+v", counts)
	}
	if len(tasks) != 3 {
		t.Fatalf("tasks: %d", len(tasks))
	}
	if tasks[0].ID != "t2" || tasks[0].Status != "running" {
		t.Fatalf("running first: %+v", tasks[0])
	}
	if tasks[0].Input != 20 || tasks[0].Output != 4 || tasks[0].Context != 24 {
		t.Fatalf("usage: %+v", tasks[0])
	}
	if _, err := db.Exec(`ALTER TABLE subagent_tasks ADD COLUMN session_id TEXT; UPDATE subagent_tasks SET session_id = 'one' WHERE id = 't1'; UPDATE subagent_tasks SET session_id = 'two' WHERE id != 't1'`); err != nil {
		t.Fatal(err)
	}
	current, currentCounts, err := loadScopedTasks(ro, "/repo", "one", 0)
	if err != nil || len(current) != 1 || current[0].ID != "t1" || currentCounts.Completed != 1 || currentCounts.Running != 0 {
		t.Fatalf("session leak: %+v %+v %v", current, currentCounts, err)
	}
	all, _, err := loadTasks(ro, "/repo", 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("unlimited project history: %d %v", len(all), err)
	}
}
