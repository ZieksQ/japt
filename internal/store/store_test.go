package store

import (
	"path/filepath"
	"testing"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func mkTask(t *testing.T, db *Store, name string) int64 {
	t.Helper()
	id, err := db.CreateTask(Task{Name: name, WorkSecs: 1500, ShortSecs: 300, LongSecs: 900, Intervals: 3})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func focus(t *testing.T, db *Store, task int64, app string, from, to int64) {
	t.Helper()
	id, err := db.StartFocus(task, 1, app, from)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.EndFocus(id, to); err != nil {
		t.Fatal(err)
	}
}

func TestAppTotals(t *testing.T) {
	db := openTest(t)
	a, b := mkTask(t, db, "a"), mkTask(t, db, "b")
	focus(t, db, a, "firefox", 1000, 1600) // 600
	focus(t, db, a, "kitty", 1600, 1900)   // 300
	focus(t, db, a, "firefox", 1900, 2000) // 100
	focus(t, db, b, "kitty", 3000, 3500)   // 500

	all, err := db.AppTotals(0, 0, NoLimit)
	if err != nil {
		t.Fatal(err)
	}
	// ordered by time spent: kitty 800 > firefox 700
	if all[0].App != "kitty" || all[0].Secs != 800 || all[1].App != "firefox" || all[1].Secs != 700 {
		t.Fatalf("all = %+v", all)
	}

	one, _ := db.AppTotals(a, 0, NoLimit)
	if len(one) != 2 || one[0] != (AppStat{"firefox", 700}) || one[1] != (AppStat{"kitty", 300}) {
		t.Fatalf("task a = %+v", one)
	}

	// a range cutting through intervals clips them: [1500, 1700) holds
	// firefox 1500-1600 (100s) and kitty 1600-1700 (100s)
	clip, _ := db.AppTotals(a, 1500, 1700)
	if len(clip) != 2 || clip[0].Secs != 100 || clip[1].Secs != 100 {
		t.Fatalf("clipped = %+v", clip)
	}
	// outside every interval
	none, _ := db.AppTotals(0, 5000, 6000)
	if len(none) != 0 {
		t.Fatalf("none = %+v", none)
	}
}

func TestFocusCheckpointDropAndCascade(t *testing.T) {
	db := openTest(t)
	a := mkTask(t, db, "a")
	id, _ := db.StartFocus(a, 1, "x", 100)
	_ = db.EndFocus(id, 160)
	_ = db.EndFocus(id, 190) // checkpoint again: moves the end
	if got, _ := db.AppTotals(0, 0, NoLimit); len(got) != 1 || got[0].Secs != 90 {
		t.Fatalf("after checkpoint = %+v", got)
	}
	_ = db.EndFocus(id, 50) // never ends before it started
	if got, _ := db.AppTotals(0, 0, NoLimit); len(got) != 0 {
		t.Fatalf("zero length must not count: %+v", got)
	}
	if !db.HasFocusLog() {
		t.Fatal("HasFocusLog")
	}
	_ = db.DropFocus(id)
	if db.HasFocusLog() {
		t.Fatal("row was not dropped")
	}
	focus(t, db, a, "y", 10, 100)
	if _, err := db.db.Exec(`DELETE FROM tasks WHERE id=?`, a); err != nil {
		t.Fatal(err)
	}
	if db.HasFocusLog() {
		t.Fatal("focus rows must go with their task")
	}
}

func TestSessionsBetweenAndFirst(t *testing.T) {
	db := openTest(t)
	if _, ok := db.FirstSession(); ok {
		t.Fatal("no sessions yet")
	}
	a := mkTask(t, db, "a")
	for i := 0; i < 3; i++ {
		id, err := db.StartSession(a, "work", 1500)
		if err != nil {
			t.Fatal(err)
		}
		db.UpdateSession(id, 1500, 1500, 0, 0, "completed")
	}
	// force known start times
	db.db.Exec(`UPDATE sessions SET started_at = 1000 * id`)
	if f, ok := db.FirstSession(); !ok || f.Unix() != 1000 {
		t.Fatalf("first = %v %v", f, ok)
	}
	got, err := db.SessionsBetween(1500, 3000)
	if err != nil || len(got) != 1 || got[0].Started.Unix() != 2000 {
		t.Fatalf("between = %+v, %v", got, err)
	}
}

func TestTodosAndHistoryCounts(t *testing.T) {
	db := openTest(t)
	a := mkTask(t, db, "alpha")
	id1, err := db.AddTodo(a, "first", false)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := db.AddTodo(a, "second", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateTodoTitle(id1, "first edited"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTodoDone(id1, true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetTodoDone(id2, false); err != nil {
		t.Fatal(err)
	}

	todos, err := db.TodosFor(a)
	if err != nil || len(todos) != 2 {
		t.Fatalf("todos = %+v, %v", todos, err)
	}
	if todos[0].Title != "first edited" || !todos[0].Done || todos[1].Done {
		t.Fatalf("unexpected todos: %+v", todos)
	}

	if n, err := db.UncheckedTodoCount(a); err != nil || n != 1 {
		t.Fatalf("unchecked = %d, %v", n, err)
	}

	// Ensure History() does not multiply session sums by todo rows
	sid, _ := db.StartSession(a, "work", 1500)
	_ = db.UpdateSession(sid, 1500, 1200, 0, 1, "completed")
	stats, err := db.History()
	if err != nil || len(stats) != 1 {
		t.Fatalf("stats = %+v, %v", stats, err)
	}
	if stats[0].FocusSecs != 1200 || stats[0].Pomodoros != 1 || stats[0].TodosTotal != 2 || stats[0].TodosUnchecked != 1 {
		t.Fatalf("stat = %+v", stats[0])
	}

	if err := db.DeleteTodo(id1); err != nil {
		t.Fatal(err)
	}
	if todos, _ := db.TodosFor(a); len(todos) != 1 {
		t.Fatalf("expected 1 todo after delete, got %d", len(todos))
	}
}
