// Package store persists tasks, sessions and settings in SQLite (pure Go driver).
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

type Task struct {
	ID        int64
	Name      string
	WorkSecs  int
	ShortSecs int
	LongSecs  int
	Intervals int
	Status    string
	Phase     string // work | short | long
	WorkDone  int
	Remaining int   // seconds left in current phase
	SessionID int64 // open session for the current phase (0 = not started)
	CreatedAt time.Time
}

type TaskStat struct {
	ID        int64
	Name      string
	Status    string
	CreatedAt time.Time
	FocusSecs int
	BreakSecs int
	Pomodoros int
	FocusExt  int
	BreakExt  int
	Pauses    int
}

type Session struct {
	ID      int64
	Type    string
	Planned int
	Actual  int
	Ext     int
	Pauses  int
	Outcome string
	Started time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS tasks (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  work_secs INTEGER NOT NULL, short_secs INTEGER NOT NULL, long_secs INTEGER NOT NULL,
  intervals INTEGER NOT NULL,
  status TEXT NOT NULL DEFAULT 'active',
  phase TEXT NOT NULL DEFAULT 'work',
  work_done INTEGER NOT NULL DEFAULT 0,
  remaining_secs INTEGER NOT NULL DEFAULT 0,
  session_id INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, finished_at INTEGER
);
CREATE TABLE IF NOT EXISTS sessions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  type TEXT NOT NULL,
  planned_secs INTEGER NOT NULL,
  actual_secs INTEGER NOT NULL DEFAULT 0,
  extensions INTEGER NOT NULL DEFAULT 0,
  pauses INTEGER NOT NULL DEFAULT 0,
  outcome TEXT NOT NULL DEFAULT 'interrupted',
  started_at INTEGER NOT NULL, ended_at INTEGER
);
CREATE INDEX IF NOT EXISTS idx_sessions_task ON sessions(task_id);
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---- settings ----

func (s *Store) GetSetting(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (s *Store) SetSetting(key, value string) error {
	if value == "" {
		_, err := s.db.Exec(`DELETE FROM settings WHERE key=?`, key)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// ---- tasks ----

func (s *Store) exists(name string) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE name=?`, name).Scan(&n)
	return n > 0
}

// UniqueName returns a free name. With isDefault, "Task" becomes "Task 1", "Task 2", ...
// Otherwise a clashing name gets " 2", " 3", ... appended.
func (s *Store) UniqueName(name string, isDefault bool) (string, error) {
	if !isDefault && !s.exists(name) {
		return name, nil
	}
	start := 2
	if isDefault {
		start = 1
	}
	for i := start; i < 100000; i++ {
		c := fmt.Sprintf("%s %d", name, i)
		if !s.exists(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("no free name for %q", name)
}

func (s *Store) CreateTask(t Task) (int64, error) {
	now := time.Now().Unix()
	r, err := s.db.Exec(`INSERT INTO tasks
		(name,work_secs,short_secs,long_secs,intervals,phase,remaining_secs,created_at,updated_at)
		VALUES(?,?,?,?,?, 'work', ?, ?, ?)`,
		t.Name, t.WorkSecs, t.ShortSecs, t.LongSecs, t.Intervals, t.WorkSecs, now, now)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

const taskCols = `id,name,work_secs,short_secs,long_secs,intervals,status,phase,work_done,remaining_secs,session_id,created_at`

type scanner interface{ Scan(...any) error }

func scanTask(r scanner) (Task, error) {
	var t Task
	var created int64
	err := r.Scan(&t.ID, &t.Name, &t.WorkSecs, &t.ShortSecs, &t.LongSecs, &t.Intervals,
		&t.Status, &t.Phase, &t.WorkDone, &t.Remaining, &t.SessionID, &created)
	t.CreatedAt = time.Unix(created, 0)
	return t, err
}

func (s *Store) GetTask(id int64) (Task, error) {
	return scanTask(s.db.QueryRow(`SELECT `+taskCols+` FROM tasks WHERE id=?`, id))
}

func (s *Store) ActiveTasks() ([]Task, error) {
	rows, err := s.db.Query(`SELECT ` + taskCols + ` FROM tasks WHERE status='active' ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) SaveTaskState(t Task) error {
	_, err := s.db.Exec(`UPDATE tasks SET phase=?, work_done=?, remaining_secs=?, session_id=?, updated_at=? WHERE id=?`,
		t.Phase, t.WorkDone, t.Remaining, t.SessionID, time.Now().Unix(), t.ID)
	return err
}

func (s *Store) FinishTask(id int64) error {
	now := time.Now().Unix()
	_, err := s.db.Exec(`UPDATE tasks SET status='done', session_id=0, finished_at=?, updated_at=? WHERE id=?`, now, now, id)
	return err
}

// ---- sessions ----

func (s *Store) StartSession(taskID int64, typ string, planned int) (int64, error) {
	r, err := s.db.Exec(`INSERT INTO sessions(task_id,type,planned_secs,started_at) VALUES(?,?,?,?)`,
		taskID, typ, planned, time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (s *Store) UpdateSession(id int64, planned, actual, ext, pauses int, outcome string) error {
	_, err := s.db.Exec(`UPDATE sessions SET planned_secs=?, actual_secs=?, extensions=?, pauses=?, outcome=?, ended_at=? WHERE id=?`,
		planned, actual, ext, pauses, outcome, time.Now().Unix(), id)
	return err
}

func (s *Store) GetSession(id int64) (Session, error) {
	var x Session
	var started int64
	err := s.db.QueryRow(`SELECT id,type,planned_secs,actual_secs,extensions,pauses,outcome,started_at FROM sessions WHERE id=?`, id).
		Scan(&x.ID, &x.Type, &x.Planned, &x.Actual, &x.Ext, &x.Pauses, &x.Outcome, &started)
	x.Started = time.Unix(started, 0)
	return x, err
}

func (s *Store) SessionsFor(taskID int64) ([]Session, error) {
	rows, err := s.db.Query(`SELECT id,type,planned_secs,actual_secs,extensions,pauses,outcome,started_at
		FROM sessions WHERE task_id=? ORDER BY id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var x Session
		var started int64
		if err := rows.Scan(&x.ID, &x.Type, &x.Planned, &x.Actual, &x.Ext, &x.Pauses, &x.Outcome, &started); err != nil {
			return nil, err
		}
		x.Started = time.Unix(started, 0)
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) History() ([]TaskStat, error) {
	rows, err := s.db.Query(`
SELECT t.id, t.name, t.status, t.created_at,
  COALESCE(SUM(CASE WHEN s.type='work'  THEN s.actual_secs END),0),
  COALESCE(SUM(CASE WHEN s.type!='work' THEN s.actual_secs END),0),
  COUNT(CASE WHEN s.type='work' AND s.outcome='completed' THEN 1 END),
  COALESCE(SUM(CASE WHEN s.type='work'  THEN s.extensions END),0),
  COALESCE(SUM(CASE WHEN s.type!='work' THEN s.extensions END),0),
  COALESCE(SUM(s.pauses),0)
FROM tasks t LEFT JOIN sessions s ON s.task_id=t.id
GROUP BY t.id ORDER BY t.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskStat
	for rows.Next() {
		var x TaskStat
		var created int64
		if err := rows.Scan(&x.ID, &x.Name, &x.Status, &created, &x.FocusSecs, &x.BreakSecs,
			&x.Pomodoros, &x.FocusExt, &x.BreakExt, &x.Pauses); err != nil {
			return nil, err
		}
		x.CreatedAt = time.Unix(created, 0)
		out = append(out, x)
	}
	return out, rows.Err()
}
