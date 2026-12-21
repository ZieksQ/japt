package activity

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"japt/internal/wm"
)

type row struct {
	task, session int64
	app           string
	start, end    int64
	dropped       bool
}

type memSink struct {
	mu   sync.Mutex
	rows []*row
}

func (s *memSink) StartFocus(task, session int64, app string, at int64) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, &row{task: task, session: session, app: app, start: at, end: at})
	return int64(len(s.rows)), nil
}
func (s *memSink) EndFocus(id, at int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[id-1].end = at
	return nil
}
func (s *memSink) DropFocus(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[id-1].dropped = true
	return nil
}

// live returns the rows that were not dropped.
func (s *memSink) live() []row {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []row
	for _, r := range s.rows {
		if !r.dropped {
			out = append(out, *r)
		}
	}
	return out
}

type fakeBackend struct {
	ready chan func(string) // receives emit once Watch has started
	err   error
}

func (f *fakeBackend) Name() string { return "fake" }
func (f *fakeBackend) Watch(ctx context.Context, emit func(string)) error {
	f.ready <- emit
	<-ctx.Done()
	return f.err
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func setup(opt Options) (*Recorder, *memSink, *fakeBackend, *clock) {
	db := &memSink{}
	fb := &fakeBackend{ready: make(chan func(string), 4)}
	ck := &clock{t: time.Unix(1_700_000_000, 0)}
	r := New(db, opt)
	r.detect = func(string) (wm.Backend, error) { return fb, nil }
	r.now = ck.now
	return r, db, fb, ck
}

func emitter(t *testing.T, fb *fakeBackend) func(string) {
	t.Helper()
	select {
	case e := <-fb.ready:
		return e
	case <-time.After(3 * time.Second):
		t.Fatal("backend never started")
		return nil
	}
}

func TestRecordsIntervals(t *testing.T) {
	r, db, fb, ck := setup(Options{MinSecs: 3, Ignore: []string{"Japt-Terminal"}})
	r.Begin(7, 11)
	emit := emitter(t, fb)

	emit("firefox")
	ck.add(60 * time.Second)
	emit("firefox") // same app: no new interval
	ck.add(30 * time.Second)
	emit("japt-terminal") // ignored: closes firefox, opens nothing
	ck.add(20 * time.Second)
	emit("kitty")
	ck.add(10 * time.Second)
	r.Flush()
	ck.add(5 * time.Second)
	r.End()

	got := db.live()
	if len(got) != 2 {
		t.Fatalf("rows = %+v", got)
	}
	f, k := got[0], got[1]
	if f.app != "firefox" || f.end-f.start != 90 || f.task != 7 || f.session != 11 {
		t.Errorf("firefox row = %+v", f)
	}
	if k.app != "kitty" || k.end-k.start != 15 {
		t.Errorf("kitty row = %+v (End should close it at +15s)", k)
	}
	if s := r.Status(); s.Active {
		t.Errorf("status after End = %+v", s)
	}
}

func TestBlipsAreDropped(t *testing.T) {
	r, db, fb, ck := setup(Options{MinSecs: 3})
	r.Begin(1, 1)
	emit := emitter(t, fb)
	emit("a")
	ck.add(40 * time.Second)
	emit("b") // alt-tab passing through
	ck.add(1 * time.Second)
	emit("a")
	ck.add(40 * time.Second)
	r.End()

	got := db.live()
	if len(got) != 2 || got[0].app != "a" || got[1].app != "a" {
		t.Fatalf("rows = %+v", got)
	}
}

func TestMinSecsZeroKeepsEverything(t *testing.T) {
	r, db, fb, ck := setup(Options{MinSecs: 0})
	r.Begin(1, 1)
	emit := emitter(t, fb)
	emit("a")
	ck.add(time.Second)
	emit("b")
	r.End()
	if n := len(db.live()); n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
}

func TestStaleWatcherIsIgnored(t *testing.T) {
	r, db, fb, ck := setup(Options{})
	r.Begin(1, 1)
	old := emitter(t, fb)
	old("a")
	ck.add(10 * time.Second)
	r.End()

	old("late") // the previous watcher fires after End
	r.Begin(1, 2)
	emit := emitter(t, fb)
	emit("b")
	ck.add(10 * time.Second)
	r.End()

	for _, row := range db.live() {
		if row.app == "late" {
			t.Fatal("event from a finished watcher was recorded")
		}
	}
	if n := len(db.live()); n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
}

func TestNoBackend(t *testing.T) {
	r, db, _, _ := setup(Options{})
	r.detect = func(string) (wm.Backend, error) { return nil, errors.New("no supported window manager IPC found") }
	r.Begin(1, 1)
	deadline := time.Now().Add(3 * time.Second)
	for r.Status().Err == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	s := r.Status()
	if !s.Active || s.Err == "" || s.Backend != "" {
		t.Fatalf("status = %+v", s)
	}
	r.End()
	if len(db.live()) != 0 {
		t.Fatal("nothing should be recorded")
	}
}

func TestLostConnectionClosesInterval(t *testing.T) {
	r, db, fb, ck := setup(Options{})
	fb.err = errors.New("EOF")
	r.Begin(1, 1)
	emit := emitter(t, fb)
	emit("a")
	ck.add(30 * time.Second)
	r.mu.Lock()
	r.cancel() // makes the fake Watch return its error
	r.mu.Unlock()
	deadline := time.Now().Add(3 * time.Second)
	for r.Status().Err == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if r.Status().Err == "" {
		t.Fatal("want an error status after the connection dropped")
	}
	if got := db.live(); len(got) != 1 || got[0].end-got[0].start != 30 {
		t.Fatalf("rows = %+v", got)
	}
}

func TestNilRecorderIsSafe(t *testing.T) {
	var r *Recorder
	r.Begin(1, 1)
	r.Flush()
	r.End()
	if r.Status().Active {
		t.Fatal("nil recorder must be inactive")
	}
}
