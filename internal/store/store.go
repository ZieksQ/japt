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
	ID             int64
	Name           string
	Status         string
	CreatedAt      time.Time
	FocusSecs      int
	BreakSecs      int
	Pomodoros      int
	FocusExt       int
	BreakExt       int
	Pauses         int
	TodosTotal     int
	TodosUnchecked int
}

type Todo struct {
	ID        int64
	TaskID    int64
	Title     string
	Done      bool
	Position  int
	CreatedAt time.Time
	UpdatedAt time.Time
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
CREATE TABLE IF NOT EXISTS focus_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  session_id INTEGER NOT NULL DEFAULT 0,
  app TEXT NOT NULL,
  started_at INTEGER NOT NULL, ended_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_focus_task ON focus_log(task_id);
CREATE INDEX IF NOT EXISTS idx_focus_time ON focus_log(started_at, ended_at);
CREATE TABLE IF NOT EXISTS task_links (
  task_id INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
  path TEXT NOT NULL, line INTEGER NOT NULL, raw TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS todos (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  title TEXT NOT NULL,
  done INTEGER NOT NULL DEFAULT 0,
  position INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_todos_task ON todos(task_id, position, id);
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

// UpdateTask changes a task's name and times. A phase that hasn't started yet
// (no open session) gets the new length right away; a running one keeps its
// remaining time and the new lengths apply from the next phase.
func (s *Store) UpdateTask(id int64, name string, work, short, long, intervals int) error {
	_, err := s.db.Exec(`UPDATE tasks SET name=?, work_secs=?, short_secs=?, long_secs=?, intervals=?,
		remaining_secs = CASE WHEN session_id=0
			THEN (CASE phase WHEN 'work' THEN ? WHEN 'short' THEN ? ELSE ? END)
			ELSE remaining_secs END,
		updated_at=? WHERE id=?`,
		name, work, short, long, intervals, work, short, long, time.Now().Unix(), id)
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

const historyQuery = `
SELECT t.id, t.name, t.status, t.created_at,
  COALESCE(SUM(CASE WHEN s.type='work'  THEN s.actual_secs END),0),
  COALESCE(SUM(CASE WHEN s.type!='work' THEN s.actual_secs END),0),
  COUNT(CASE WHEN s.type='work' AND s.outcome='completed' THEN 1 END),
  COALESCE(SUM(CASE WHEN s.type='work'  THEN s.extensions END),0),
  COALESCE(SUM(CASE WHEN s.type!='work' THEN s.extensions END),0),
  COALESCE(SUM(s.pauses),0),
  (SELECT COUNT(*) FROM todos td WHERE td.task_id=t.id),
  (SELECT COUNT(*) FROM todos td WHERE td.task_id=t.id AND td.done=0)
FROM tasks t LEFT JOIN sessions s ON s.task_id=t.id`

func scanTaskStat(r scanner) (TaskStat, error) {
	var x TaskStat
	var created int64
	if err := r.Scan(&x.ID, &x.Name, &x.Status, &created, &x.FocusSecs, &x.BreakSecs,
		&x.Pomodoros, &x.FocusExt, &x.BreakExt, &x.Pauses, &x.TodosTotal, &x.TodosUnchecked); err != nil {
		return TaskStat{}, err
	}
	x.CreatedAt = time.Unix(created, 0)
	return x, nil
}

func (s *Store) GetTaskStat(id int64) (TaskStat, error) {
	return scanTaskStat(s.db.QueryRow(historyQuery+` WHERE t.id=? GROUP BY t.id`, id))
}

func (s *Store) History() ([]TaskStat, error) {
	rows, err := s.db.Query(historyQuery + ` GROUP BY t.id ORDER BY t.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskStat
	for rows.Next() {
		x, err := scanTaskStat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- todos ----

func (s *Store) TodosFor(taskID int64) ([]Todo, error) {
	rows, err := s.db.Query(`SELECT id,task_id,title,done,position,created_at,updated_at
		FROM todos WHERE task_id=? ORDER BY position ASC, id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Todo
	for rows.Next() {
		var td Todo
		var done int
		var created, updated int64
		if err := rows.Scan(&td.ID, &td.TaskID, &td.Title, &done, &td.Position, &created, &updated); err != nil {
			return nil, err
		}
		td.Done = done != 0
		td.CreatedAt = time.Unix(created, 0)
		td.UpdatedAt = time.Unix(updated, 0)
		out = append(out, td)
	}
	return out, rows.Err()
}

func (s *Store) AddTodo(taskID int64, title string, done bool) (int64, error) {
	now := time.Now().Unix()
	var pos int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1 FROM todos WHERE task_id=?`, taskID).Scan(&pos)
	d := 0
	if done {
		d = 1
	}
	r, err := s.db.Exec(`INSERT INTO todos(task_id,title,done,position,created_at,updated_at) VALUES(?,?,?,?,?,?)`,
		taskID, title, d, pos, now, now)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func (s *Store) UpdateTodoTitle(id int64, title string) error {
	_, err := s.db.Exec(`UPDATE todos SET title=?, updated_at=? WHERE id=?`, title, time.Now().Unix(), id)
	return err
}

func (s *Store) SetTodoDone(id int64, done bool) error {
	d := 0
	if done {
		d = 1
	}
	_, err := s.db.Exec(`UPDATE todos SET done=?, updated_at=? WHERE id=?`, d, time.Now().Unix(), id)
	return err
}

func (s *Store) DeleteTodo(id int64) error {
	_, err := s.db.Exec(`DELETE FROM todos WHERE id=?`, id)
	return err
}

func (s *Store) UncheckedTodoCount(taskID int64) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM todos WHERE task_id=? AND done=0`, taskID).Scan(&n)
	return n, err
}

// ---- focused apps ----

// StartFocus opens an interval during which app had the focus.
func (s *Store) StartFocus(taskID, sessionID int64, app string, at int64) (int64, error) {
	r, err := s.db.Exec(`INSERT INTO focus_log(task_id,session_id,app,started_at,ended_at) VALUES(?,?,?,?,?)`,
		taskID, sessionID, app, at, at)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// EndFocus sets the end of an interval (also used to checkpoint a running one).
func (s *Store) EndFocus(id, at int64) error {
	_, err := s.db.Exec(`UPDATE focus_log SET ended_at=MAX(started_at, ?) WHERE id=?`, at, id)
	return err
}

func (s *Store) DropFocus(id int64) error {
	_, err := s.db.Exec(`DELETE FROM focus_log WHERE id=?`, id)
	return err
}

// AppStat is the time spent in one app.
type AppStat struct {
	App  string
	Secs int
}

// NoLimit is a "to" bound for AppTotals that never excludes anything.
const NoLimit = int64(1) << 62

// AppTotals sums the focus time per app inside [from, to) (unix seconds).
// Intervals crossing a bound are clipped to it. taskID 0 means every task.
func (s *Store) AppTotals(taskID, from, to int64) ([]AppStat, error) {
	rows, err := s.db.Query(`
SELECT app, SUM(MAX(0, MIN(ended_at, ?) - MAX(started_at, ?))) AS secs
FROM focus_log
WHERE (? = 0 OR task_id = ?) AND ended_at > ? AND started_at < ?
GROUP BY app HAVING secs > 0
ORDER BY secs DESC, app`, to, from, taskID, taskID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AppStat
	for rows.Next() {
		var a AppStat
		if err := rows.Scan(&a.App, &a.Secs); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// HasFocusLog reports whether any app time was ever recorded.
func (s *Store) HasFocusLog() bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM focus_log`).Scan(&n)
	return n > 0
}

// ---- history over time ----

// SessionsBetween returns every session that started in [from, to).
func (s *Store) SessionsBetween(from, to int64) ([]Session, error) {
	rows, err := s.db.Query(`SELECT id,type,planned_secs,actual_secs,extensions,pauses,outcome,started_at
		FROM sessions WHERE started_at>=? AND started_at<? ORDER BY id`, from, to)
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

// FirstSession is when the oldest session started (false when there is none).
func (s *Store) FirstSession() (time.Time, bool) {
	var n sql.NullInt64
	if err := s.db.QueryRow(`SELECT MIN(started_at) FROM sessions`).Scan(&n); err != nil || !n.Valid {
		return time.Time{}, false
	}
	return time.Unix(n.Int64, 0), true
}

// ---- obsidian links ----

// Link ties a task to a checkbox line in an Obsidian note.
type Link struct {
	TaskID int64
	Path   string
	Line   int
	Raw    string
}

func (s *Store) SetLink(taskID int64, path string, line int, raw string) error {
	_, err := s.db.Exec(`INSERT INTO task_links(task_id,path,line,raw) VALUES(?,?,?,?)
		ON CONFLICT(task_id) DO UPDATE SET path=excluded.path, line=excluded.line, raw=excluded.raw`,
		taskID, path, line, raw)
	return err
}

func (s *Store) GetLink(taskID int64) (Link, bool) {
	l := Link{TaskID: taskID}
	err := s.db.QueryRow(`SELECT path,line,raw FROM task_links WHERE task_id=?`, taskID).Scan(&l.Path, &l.Line, &l.Raw)
	return l, err == nil
}

// ActiveLinks returns the links of tasks that are still open.
func (s *Store) ActiveLinks() ([]Link, error) {
	rows, err := s.db.Query(`SELECT l.task_id,l.path,l.line,l.raw FROM task_links l
		JOIN tasks t ON t.id=l.task_id WHERE t.status='active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Link
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.TaskID, &l.Path, &l.Line, &l.Raw); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
