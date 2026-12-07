package sources

import (
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultTaskLimit bounds the number of subagent rows fetched per scope during
// HUD refreshes while preserving exact aggregate Counts.
const DefaultTaskLimit = 200

type fileFingerprint struct {
	exists  bool
	size    int64
	modTime time.Time
}

type dbFingerprint struct {
	db  fileFingerprint
	wal fileFingerprint
}

func statFile(path string) fileFingerprint {
	if path == "" {
		return fileFingerprint{}
	}
	info, err := os.Stat(path)
	if err != nil {
		return fileFingerprint{}
	}
	return fileFingerprint{
		exists:  true,
		size:    info.Size(),
		modTime: info.ModTime(),
	}
}

func statHistoryDB(dbPath string) dbFingerprint {
	return dbFingerprint{
		db:  statFile(dbPath),
		wal: statFile(dbPath + "-wal"),
	}
}

// Sources keeps the incremental readers alive between refreshes.
type Sources struct {
	mu            sync.Mutex
	tail          Tail
	db            *sql.DB
	dbPath        string
	dbTried       time.Time
	dbCached      bool
	dbFP          dbFingerprint
	dbCwd         string
	dbSessionID   string
	tasks         []Task
	counts        Counts
	sessionTasks  []Task
	sessionCounts Counts
	taskLimit     int
	queryLoader   func(db *sql.DB, cwd, sessionID string, limit int) ([]Task, Counts, error)
	snapshotTried time.Time
	agent         string
	git           Git
	gitAt         time.Time
}

func New() *Sources {
	return &Sources{dbPath: DefaultHistoryPath()}
}

func (s *Sources) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		_ = s.db.Close()
		s.db = nil
	}
	s.dbCached = false
}

// RefreshSubagents checks whether the subagent history DB/WAL or (cwd, sessionID)
// scope has changed and refreshes st.Tasks, st.Counts, st.SessionTasks, and
// st.SessionCounts. When unchanged, it executes zero SQLite queries, zero herdr
// calls, and zero JSONL reads, returning false.
func (s *Sources) RefreshSubagents(st *State) bool {
	if st == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncSubagentsLocked(st)
}

func (s *Sources) syncSubagentsLocked(st *State) bool {
	fp := statHistoryDB(s.dbPath)
	if !fp.db.exists {
		if s.db != nil {
			_ = s.db.Close()
			s.db = nil
		}
		changed := s.dbCached || len(st.Tasks) > 0 || len(st.SessionTasks) > 0 || st.Counts != (Counts{}) || st.SessionCounts != (Counts{})
		s.dbCached = false
		s.dbFP = dbFingerprint{}
		s.tasks = nil
		s.counts = Counts{}
		s.sessionTasks = nil
		s.sessionCounts = Counts{}
		st.Tasks = nil
		st.Counts = Counts{}
		st.SessionTasks = nil
		st.SessionCounts = Counts{}
		return changed
	}

	if s.db == nil {
		if time.Since(s.dbTried) > time.Minute {
			s.dbTried = time.Now()
			if db, err := openHistory(s.dbPath); err == nil {
				s.db = db
			}
		}
		if s.db == nil {
			return false
		}
	}

	if s.dbCached && s.dbFP == fp && s.dbCwd == st.Cwd && s.dbSessionID == st.SessionID {
		changed := len(st.Tasks) != len(s.tasks) ||
			st.Counts != s.counts ||
			len(st.SessionTasks) != len(s.sessionTasks) ||
			st.SessionCounts != s.sessionCounts
		st.Tasks, st.Counts = s.tasks, s.counts
		st.SessionTasks, st.SessionCounts = s.sessionTasks, s.sessionCounts
		return changed
	}

	limit := s.taskLimit
	if limit <= 0 {
		limit = DefaultTaskLimit
	}
	loader := s.queryLoader
	if loader == nil {
		loader = loadScopedTasks
	}

	tasks, counts, err := loader(s.db, st.Cwd, "", limit)
	if err != nil {
		if st.Error == "" {
			st.Error = err.Error()
		}
		return false
	}
	var sessionTasks []Task
	var sessionCounts Counts
	if st.SessionID != "" {
		sessionTasks, sessionCounts, err = loader(s.db, st.Cwd, st.SessionID, limit)
		if err != nil {
			if st.Error == "" {
				st.Error = err.Error()
			}
			return false
		}
	}

	s.dbCached = true
	s.dbFP = fp
	s.dbCwd = st.Cwd
	s.dbSessionID = st.SessionID
	s.tasks, s.counts = tasks, counts
	s.sessionTasks, s.sessionCounts = sessionTasks, sessionCounts

	st.Tasks, st.Counts = tasks, counts
	st.SessionTasks, st.SessionCounts = sessionTasks, sessionCounts
	return true
}

func (s *Sources) Refresh(paneID, cwd string) State {
	s.mu.Lock()
	defer s.mu.Unlock()

	st := State{PaneID: paneID, Cwd: cwd, Updated: time.Now()}
	live := ReadLive(paneID)
	st.Live = live
	if live.SessionPath != nil {
		// The extension knows the exact bound session, including /new and /resume.
		// Do not replace it with another Pi pane found in the same tab/workspace.
		st.SessionPath = *live.SessionPath
		st.Agent = "pi"
		st.AgentStatus = live.State
		if live.Cwd != "" {
			st.Cwd = live.Cwd
		}
	} else if p, err := loadPane(paneID); err != nil {
		st.Error = err.Error()
		st.SessionPath = s.tail.path
		st.Agent = s.agent
	} else {
		if p.AgentSession.Value == "" && time.Since(s.snapshotTried) > 5*time.Second {
			s.snapshotTried = time.Now()
			if a, ok := findPiInTab(p.WorkspaceID, p.TabID); ok {
				p.AgentSession.Value = a.AgentSession.Value
				p.Agent = a.Agent
				p.AgentStatus = a.AgentStatus
				if a.Cwd != "" {
					p.Cwd = a.Cwd
				}
			}
		}
		s.agent = p.Agent
		st.Agent = p.Agent
		st.AgentStatus = p.AgentStatus
		switch {
		case p.AgentSession.Value != "":
			st.SessionPath = p.AgentSession.Value
		case s.tail.path != "":
			st.SessionPath = s.tail.path
			st.Error = "sin sesión activa de Pi"
		}
		if p.Cwd != "" {
			st.Cwd = p.Cwd
		}
	}
	st.Repo = filepath.Base(st.Cwd)

	st.Session = s.tail.Read(st.SessionPath)
	st.Session.TPSSource = "response"
	ApplyLive(&st, live)
	s.syncSubagentsLocked(&st)
	return st
}
