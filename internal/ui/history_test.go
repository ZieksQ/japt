package ui

import (
	"strings"
	"testing"
	"time"

	"japt/internal/store"
)

func at(y int, mo time.Month, d, h int) time.Time { return time.Date(y, mo, d, h, 0, 0, 0, time.Local) }

func TestRangeSpan(t *testing.T) {
	now := at(2026, 12, 16, 15)  // a Wednesday afternoon
	first := at(2026, 11, 30, 9) // 17 days earlier
	cases := []struct {
		r        histRange
		from     time.Time
		days     int
		hasFirst bool
	}{
		{rgToday, at(2026, 12, 16, 0), 1, true},
		{rg7d, at(2026, 12, 10, 0), 7, true},
		{rgMonth, at(2026, 12, 1, 0), 16, true},
		{rgAll, at(2026, 11, 30, 0), 17, true},
		{rgAll, at(2026, 12, 16, 0), 1, false}, // no sessions yet
	}
	for _, c := range cases {
		sp := rangeSpan(c.r, now, first, c.hasFirst)
		if !sp.from.Equal(c.from) || sp.days != c.days || !sp.to.Equal(at(2026, 12, 17, 0)) {
			t.Errorf("%s: %+v, want from %v days %d", rangeNames[c.r], sp, c.from, c.days)
		}
	}
}

func TestSummarizeAndAverages(t *testing.T) {
	now := at(2026, 12, 16, 15)
	sp := rangeSpan(rg7d, now, now, true) // Dec 10 .. Dec 16
	mk := func(typ string, secs int, when time.Time, outcome string) store.Session {
		return store.Session{Type: typ, Actual: secs, Started: when, Outcome: outcome}
	}
	ss := []store.Session{
		mk("work", 3600, at(2026, 12, 10, 9), "completed"),
		mk("work", 1800, at(2026, 12, 10, 14), "interrupted"),
		mk("short", 300, at(2026, 12, 10, 10), "completed"),
		mk("work", 7200, at(2026, 12, 16, 10), "completed"),
		mk("work", 999, at(2026, 12, 1, 10), "completed"), // outside the span: ignored
	}
	s := summarize(ss, sp)
	if s.focus != 3600+1800+7200 || s.brk != 300 || s.pomos != 2 {
		t.Fatalf("summary = %+v", s)
	}
	if s.activeDays != 2 || s.perDay[0] != 5400 || s.perDay[6] != 7200 || len(s.perDay) != 7 {
		t.Fatalf("per day = %v active %d", s.perDay, s.activeDays)
	}
	// averages of a hand-made summary: 14h over 14 days, 7 of them active
	a := summary{focus: 14 * 3600, days: 14, activeDays: 7}.avgs()
	if a.day != 3600 || a.activeDay != 7200 || a.week != 7*3600 || !a.showWeek || a.showMonth {
		t.Fatalf("avgs = %+v", a)
	}
	a = summary{focus: 60 * 3600, days: 60, activeDays: 30}.avgs()
	if !a.showMonth || a.month != int(float64(60*3600)*30.4375/60) {
		t.Fatalf("monthly = %+v", a)
	}
	a = summary{focus: 3600, days: 3, activeDays: 1}.avgs()
	if a.showWeek || a.showMonth || a.activeDay != 3600 || a.day != 1200 {
		t.Fatalf("short span = %+v", a)
	}
}

func TestMergeAppsUsesNames(t *testing.T) {
	e := newEnv(t)
	e.m.cfg.Activity.Names = map[string]string{"org.mozilla.firefox": "Firefox", "FIREFOX": "Firefox"}
	got := e.m.mergeApps([]store.AppStat{
		{App: "kitty", Secs: 500}, {App: "org.mozilla.firefox", Secs: 300}, {App: "firefox", Secs: 400}, {App: "vlc", Secs: 10},
	})
	if len(got) != 3 || got[0] != (store.AppStat{App: "Firefox", Secs: 700}) || got[1].App != "kitty" || got[2].App != "vlc" {
		t.Fatalf("merged = %+v", got)
	}
}

// seed adds a finished task with two apps tracked today.
func seed(t *testing.T, e *env, name string) int64 {
	t.Helper()
	id, err := e.m.db.CreateTask(store.Task{Name: name, WorkSecs: 1500, ShortSecs: 300, LongSecs: 900, Intervals: 3})
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := e.m.db.StartSession(id, "work", 1500)
	e.m.db.UpdateSession(sid, 1500, 1500, 0, 0, "completed")
	base := time.Now().Add(-30 * time.Minute).Unix()
	for _, f := range []struct {
		app  string
		a, b int64
	}{{"firefox", 0, 900}, {"kitty", 900, 1200}} {
		fid, _ := e.m.db.StartFocus(id, sid, f.app, base+f.a)
		e.m.db.EndFocus(fid, base+f.b)
	}
	return id
}

func TestHistoryAllTabShowsAppsAndSwitchesRange(t *testing.T) {
	e := newEnv(t)
	seed(t, e, "Write docs")
	e.m.cfg.Activity.Names = map[string]string{"firefox": "Firefox"}
	e.press("h")
	if e.m.sc != scHistory || e.m.hTab != tabAll || e.m.hRange != rgToday {
		t.Fatalf("defaults: sc=%v tab=%v range=%v", e.m.sc, e.m.hTab, e.m.hRange)
	}
	v := e.m.View()
	for _, want := range []string{"[All]", "Today", "Focused apps · today", "Firefox", "15m", "kitty", "5m", "75%", "Pomodoros 1"} {
		if !strings.Contains(v, want) {
			t.Errorf("all/today view missing %q:\n%s", want, v)
		}
	}
	e.press("right") // 7 days
	if e.m.hRange != rg7d {
		t.Fatalf("range = %v", e.m.hRange)
	}
	v = e.m.View()
	for _, want := range []string{"Focused apps · 7 days", "Avg per day", "per active day", "per week", "Focus/day", "Active days 1/7"} {
		if !strings.Contains(v, want) {
			t.Errorf("7d view missing %q:\n%s", want, v)
		}
	}
	e.press("right", "right") // all time
	if e.m.hRange != rgAll {
		t.Fatalf("range = %v", e.m.hRange)
	}
	e.press("right") // wraps to today
	e.press("left")  // and back to all time
	if e.m.hRange != rgAll {
		t.Fatalf("range wrap = %v", e.m.hRange)
	}
}

func TestHistoryTasksTabAppsPerTask(t *testing.T) {
	e := newEnv(t)
	seed(t, e, "Write docs")
	seed(t, e, "Review")
	e.press("h", "tab")
	if e.m.hTab != tabTasks {
		t.Fatal("tab did not switch")
	}
	v := e.m.View()
	for _, want := range []string{"[Tasks]", "Focused apps · Review", "firefox", "kitty", "Focus trend"} {
		if !strings.Contains(v, want) {
			t.Errorf("tasks view missing %q:\n%s", want, v)
		}
	}
	e.press("down") // moves to the second task: apps follow the selection
	if !strings.Contains(e.m.View(), "Focused apps · Write docs") {
		t.Errorf("apps did not follow the selected task:\n%s", e.m.View())
	}
	e.press("right") // range keys do nothing here
	if e.m.hRange != rgToday {
		t.Fatal("range changed on the tasks tab")
	}
	e.press("tab")
	if e.m.hTab != tabAll {
		t.Fatal("tab did not switch back")
	}
}

func TestHistoryConfigStartsOnTasksTab(t *testing.T) {
	e := newEnv(t)
	seed(t, e, "x")
	e.m.cfg.History.Tab, e.m.cfg.History.Range = "tasks", "month"
	e.press("h")
	if e.m.hTab != tabTasks || e.m.hRange != rgMonth {
		t.Fatalf("tab=%v range=%v", e.m.hTab, e.m.hRange)
	}
}

func TestHistoryTopAppsLimit(t *testing.T) {
	e := newEnv(t)
	id := seed(t, e, "x")
	base := time.Now().Add(-20 * time.Minute).Unix()
	for i, a := range []string{"a1", "a2", "a3"} {
		fid, _ := e.m.db.StartFocus(id, 1, a, base+int64(i)*10)
		e.m.db.EndFocus(fid, base+int64(i)*10+8)
	}
	e.m.cfg.History.TopApps = 2
	e.press("h")
	v := e.m.View()
	if !strings.Contains(v, "+3 more") || strings.Contains(v, "a3") {
		t.Fatalf("top_apps = 2 not applied:\n%s", v)
	}
}

func TestHistoryHintWhenTrackingOff(t *testing.T) {
	e := newEnv(t)
	e.press("h")
	if v := e.m.View(); !strings.Contains(v, "App tracking is off") {
		t.Fatalf("want the off hint:\n%s", v)
	}
	e.m.cfg.Activity.Enabled = true
	if v := e.m.View(); !strings.Contains(v, "No app activity recorded") {
		t.Fatalf("want the empty hint:\n%s", v)
	}
}

func TestTimerNoTrackingByDefault(t *testing.T) {
	e := newEnv(t)
	if e.m.rec != nil {
		t.Fatal("tracking must be off by default")
	}
	id, _ := e.m.db.CreateTask(store.Task{Name: "t", WorkSecs: 60, ShortSecs: 60, LongSecs: 60, Intervals: 1})
	task, _ := e.m.db.GetTask(id)
	e.m.openTimer(task)
	e.m.start()
	if e.m.trackLine() != "" || strings.Contains(e.m.View(), "⌖") {
		t.Fatal("no tracking line expected")
	}
}

func TestTimerEnabledWithoutWMShowsReason(t *testing.T) {
	e := newEnv(t)
	t.Setenv("NIRI_SOCKET", "")
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "")
	t.Setenv("SWAYSOCK", "")
	t.Setenv("I3SOCK", "")
	t.Setenv("PATH", "") // no i3 binary to ask either
	e.m.cfg.Activity.Enabled = true
	e.m.cfg.Activity.Backend = "auto"
	e2 := New(e.m.cfg, e.m.db, e.m.snd, "")
	e2.w, e2.h = 100, 40
	id, _ := e2.db.CreateTask(store.Task{Name: "t", WorkSecs: 60, ShortSecs: 60, LongSecs: 60, Intervals: 1})
	task, _ := e2.db.GetTask(id)
	e2.openTimer(task)
	e2.start()
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(e2.trackLine(), "no supported window manager") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if l := e2.trackLine(); !strings.Contains(l, "no supported window manager") {
		t.Fatalf("track line = %q", l)
	}
	if !strings.Contains(e2.View(), "⌖") {
		t.Fatal("timer view should show the tracking line")
	}
	e2.pause()
	if e2.trackLine() != "" {
		t.Fatal("pausing must stop tracking")
	}
	e2.Close()
}
