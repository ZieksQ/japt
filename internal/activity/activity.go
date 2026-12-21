// Package activity records which application has focus while a timer runs.
//
// It sits between a wm.Backend (which pushes focus changes) and the database:
// every change closes the previous interval and opens a new one, so time per
// app is exact and nothing polls.
package activity

import (
	"context"
	"strings"
	"sync"
	"time"

	"japt/internal/wm"
)

// Sink is where intervals are stored (implemented by store.Store).
type Sink interface {
	// StartFocus opens an interval and returns its id; at is a unix time.
	StartFocus(taskID, sessionID int64, app string, at int64) (int64, error)
	// EndFocus sets the end of an interval. Calling it again just moves the end,
	// which is how a running interval is checkpointed.
	EndFocus(id, at int64) error
	DropFocus(id int64) error
}

type Options struct {
	Backend string   // auto | niri | hyprland | sway | i3
	MinSecs int      // intervals shorter than this are dropped (alt-tab blips)
	Ignore  []string // apps that are never recorded (case-insensitive)
}

// Status is what the timer screen shows.
type Status struct {
	Active  bool   // between Begin and End
	Backend string // "" until a backend was found
	App     string // focused (recorded) app right now
	Err     string // why nothing is recorded
}

type Recorder struct {
	db     Sink
	opt    Options
	ignore map[string]bool
	detect func(pref string) (wm.Backend, error)
	now    func() time.Time

	mu       sync.Mutex
	gen      int // bumped by Begin and End; stale watchers are ignored
	cancel   context.CancelFunc
	taskID   int64
	session  int64
	st       Status
	curID    int64
	curStart time.Time
	cur      string
}

func New(db Sink, opt Options) *Recorder {
	r := &Recorder{db: db, opt: opt, ignore: map[string]bool{}, detect: wm.Detect, now: time.Now}
	for _, a := range opt.Ignore {
		r.ignore[strings.ToLower(strings.TrimSpace(a))] = true
	}
	return r
}

// Begin starts recording for a task's running session. It looks up which IPC is
// available right now and subscribes to it; that happens in the background so
// the UI never waits. All methods are safe to call on a nil Recorder.
func (r *Recorder) Begin(taskID, sessionID int64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.stopLocked()
	r.gen++
	gen := r.gen
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel, r.taskID, r.session = cancel, taskID, sessionID
	r.st = Status{Active: true}
	r.mu.Unlock()

	go r.run(ctx, gen)
}

func (r *Recorder) run(ctx context.Context, gen int) {
	b, err := r.detect(r.opt.Backend)
	if err != nil {
		r.fail(gen, err.Error())
		return
	}
	r.mu.Lock()
	if gen != r.gen {
		r.mu.Unlock()
		return
	}
	r.st.Backend = b.Name()
	r.mu.Unlock()

	err = b.Watch(ctx, func(app string) { r.onFocus(gen, app, r.now()) })
	if err == nil {
		err = context.Cause(ctx) // cancelled by End: nothing to report
		if err == context.Canceled {
			return
		}
	}
	r.fail(gen, "lost connection to "+b.Name()+": "+err.Error())
}

func (r *Recorder) fail(gen int, msg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.gen {
		return
	}
	r.closeLocked(r.now())
	r.st.Err, r.st.App = msg, ""
}

func (r *Recorder) onFocus(gen int, app string, at time.Time) {
	app = strings.TrimSpace(app)
	if r.ignore[strings.ToLower(app)] {
		app = ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.gen || app == r.cur {
		return
	}
	r.closeLocked(at)
	r.cur, r.st.App = app, app
	if app == "" {
		return
	}
	if id, err := r.db.StartFocus(r.taskID, r.session, app, at.Unix()); err == nil {
		r.curID, r.curStart = id, at
	}
}

// closeLocked ends the open interval at the given time (dropping blips).
func (r *Recorder) closeLocked(at time.Time) {
	if r.curID != 0 {
		if at.Sub(r.curStart) < time.Duration(r.opt.MinSecs)*time.Second {
			_ = r.db.DropFocus(r.curID)
		} else {
			_ = r.db.EndFocus(r.curID, at.Unix())
		}
	}
	r.curID, r.cur = 0, ""
}

func (r *Recorder) stopLocked() {
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.closeLocked(r.now())
}

// End stops recording and closes the open interval.
func (r *Recorder) End() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gen++
	r.stopLocked()
	r.st = Status{}
}

// Flush saves the length of the open interval so a crash loses almost nothing.
// The timer calls it every few seconds, so this adds no extra wake-ups.
func (r *Recorder) Flush() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.curID != 0 {
		_ = r.db.EndFocus(r.curID, r.now().Unix())
	}
}

func (r *Recorder) Status() Status {
	if r == nil {
		return Status{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.st
}
