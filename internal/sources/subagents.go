package sources

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

func DefaultHistoryPath() string {
	if p := os.Getenv("PI_SUBAGENTS_HISTORY_DB_PATH"); p != "" {
		return p
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "pi", "subagents", "subagents-history.sqlite")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "pi", "subagents", "subagents-history.sqlite")
}

func openHistory(path string) (*sql.DB, error) {
	if path == "" {
		path = DefaultHistoryPath()
	}
	if path == "" {
		return nil, fmt.Errorf("no subagent history path")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	dsn := (&url.URL{
		Scheme:   "file",
		Path:     path,
		RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(500)",
	}).String()
	return sql.Open("sqlite", dsn)
}

const taskQuery = `
SELECT id, COALESCE(display_name,''), COALESCE(agent,''), COALESCE(status,''),
       COALESCE(last_activity,''), COALESCE(output_preview,''), COALESCE(model,''),
       COALESCE(effort,''), COALESCE(usage_input,0), COALESCE(usage_output,0),
       COALESCE(usage_context_tokens,0), COALESCE(usage_cost,0),
       COALESCE(started_at,''), COALESCE(ended_at,''), COALESCE(task,'')
FROM subagent_tasks
WHERE cwd = ? %s
ORDER BY CASE status WHEN 'running' THEN 0 ELSE 1 END, created_at DESC`

func loadTasks(db *sql.DB, cwd string, limit int) ([]Task, Counts, error) {
	return loadScopedTasks(db, cwd, "", limit)
}

func loadScopedTasks(db *sql.DB, cwd, sessionID string, limit int) ([]Task, Counts, error) {
	var counts Counts
	filter := ""
	args := []any{cwd}
	if sessionID != "" {
		filter = " AND session_id = ?"
		args = append(args, sessionID)
	}
	rows, err := db.Query(`SELECT status, COUNT(*) FROM subagent_tasks WHERE cwd = ?`+filter+` GROUP BY status`, args...)
	if err != nil {
		return nil, counts, err
	}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			rows.Close()
			return nil, counts, err
		}
		switch status {
		case "running":
			counts.Running += n
		case "completed":
			counts.Completed += n
		case "failed":
			counts.Failed += n
		default:
			counts.Other += n
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, counts, err
	}
	rows.Close()

	query := fmt.Sprintf(taskQuery, filter)
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err = db.Query(query, args...)
	if err != nil {
		return nil, counts, err
	}
	defer rows.Close()

	tasks := make([]Task, 0)
	for rows.Next() {
		var t Task
		if err := rows.Scan(
			&t.ID, &t.Name, &t.Agent, &t.Status, &t.Activity, &t.Preview,
			&t.Model, &t.Effort, &t.Input, &t.Output, &t.Context, &t.Cost,
			&t.Started, &t.Ended, &t.Task,
		); err != nil {
			return nil, counts, err
		}
		t.Name = strings.TrimSpace(t.Name)
		t.Activity = strings.TrimSpace(t.Activity)
		t.Preview = strings.TrimSpace(t.Preview)
		t.Task = strings.TrimSpace(t.Task)
		tasks = append(tasks, t)
	}
	return tasks, counts, rows.Err()
}
