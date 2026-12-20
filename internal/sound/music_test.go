package sound

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

type fakeEngine struct {
	mu      sync.Mutex
	loads   []string
	paused  bool
	muted   bool
	stopped bool
	ev      engineEvents
}

func (f *fakeEngine) load(file string) { f.mu.Lock(); f.loads = append(f.loads, file); f.mu.Unlock() }
func (f *fakeEngine) setPaused(p bool) { f.mu.Lock(); f.paused = p; f.mu.Unlock() }
func (f *fakeEngine) setMuted(m bool)  { f.mu.Lock(); f.muted = m; f.mu.Unlock() }
func (f *fakeEngine) stop()            { f.mu.Lock(); f.stopped = true; f.mu.Unlock() }
func (f *fakeEngine) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.loads) == 0 {
		return ""
	}
	return f.loads[len(f.loads)-1]
}

func setup(tracks []string, mode Mode) (*Music, *[]*fakeEngine) {
	m := newMusic(true)
	m.hasMPV = true
	var engines []*fakeEngine
	m.newEngine = func(ev engineEvents) engine {
		e := &fakeEngine{ev: ev}
		engines = append(engines, e)
		return e
	}
	m.Set(tracks, mode)
	return m, &engines
}

var abc = []string{"/m/a.mp3", "/m/b.mp3", "/m/c.mp3"}

func TestSingleFileLoopsAndHasNoPlaylistControls(t *testing.T) {
	m, es := setup([]string{"/m/only.mp3"}, ModeRandom)
	if m.Status().Mode != ModeLoop {
		t.Fatal("single file must be loop mode")
	}
	m.Begin()
	e := (*es)[0]
	m.Next()
	m.Prev()
	m.CycleMode()
	if len(e.loads) != 1 {
		t.Fatalf("next/prev must be no-ops: %v", e.loads)
	}
	e.ev.ended(true) // track ended -> loop again
	if len(e.loads) != 2 || e.last() != "/m/only.mp3" {
		t.Fatalf("expected reload, got %v", e.loads)
	}
}

func TestNextWrapsAndPrevGoesBack(t *testing.T) {
	m, es := setup(abc, ModeNext)
	m.Begin()
	e := (*es)[0]
	if e.last() != "/m/a.mp3" {
		t.Fatal(e.loads)
	}
	e.ev.ended(true)
	e.ev.ended(true)
	e.ev.ended(true) // a -> b -> c -> a
	if e.last() != "/m/a.mp3" || m.Status().Pos != 1 {
		t.Fatalf("%v pos=%d", e.loads, m.Status().Pos)
	}
	m.Next() // b
	m.Next() // c
	m.Prev() // back to b
	if e.last() != "/m/b.mp3" {
		t.Fatalf("%v", e.loads)
	}
	m.Prev() // a
	m.Prev() // history had a<-c<-b... keeps walking back through history
	if m.Status().Pos == 0 {
		t.Fatal("bad pos")
	}
}

func TestLoopModeRepeatsButManualNextAdvances(t *testing.T) {
	m, es := setup(abc, ModeLoop)
	m.Begin()
	e := (*es)[0]
	e.ev.ended(true)
	if e.last() != "/m/a.mp3" || len(e.loads) != 2 {
		t.Fatalf("loop should repeat: %v", e.loads)
	}
	m.Next()
	if e.last() != "/m/b.mp3" {
		t.Fatalf("manual next should advance: %v", e.loads)
	}
	e.ev.ended(true)
	if e.last() != "/m/b.mp3" {
		t.Fatalf("still loop mode: %v", e.loads)
	}
}

func TestRandomNeverRepeatsImmediately(t *testing.T) {
	m, es := setup(abc, ModeRandom)
	m.Begin()
	e := (*es)[0]
	for i := 0; i < 200; i++ {
		before := e.last()
		e.ev.ended(true)
		if e.last() == before {
			t.Fatalf("repeated %s", before)
		}
	}
}

func TestCycleModeOrder(t *testing.T) {
	m, _ := setup(abc, ModeNext)
	var got []Mode
	for i := 0; i < 4; i++ {
		m.CycleMode()
		got = append(got, m.Status().Mode)
	}
	want := []Mode{ModeLoop, ModeRandom, ModeNext, ModeLoop}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%v want %v", got, want)
		}
	}
}

func TestPauseLayers(t *testing.T) {
	m, es := setup(abc, ModeNext)
	m.Begin()
	e := (*es)[0]
	m.Hold() // timer pause
	if !e.paused {
		t.Fatal("hold should pause")
	}
	m.Begin() // timer resume: same engine, same track, unpaused
	if e.paused || len(*es) != 1 || len(e.loads) != 1 {
		t.Fatalf("resume restarted: paused=%v engines=%d loads=%v", e.paused, len(*es), e.loads)
	}
	m.TogglePause() // user pause
	if !e.paused {
		t.Fatal("user pause")
	}
	m.Hold()
	m.Begin() // timer resume must NOT override the user's pause
	if !e.paused {
		t.Fatal("timer resume overrode user pause")
	}
	m.TogglePause()
	if e.paused {
		t.Fatal("user resume")
	}
	m.Hold()
	m.TogglePause()
	m.TogglePause() // timer still paused, music must stay paused
	if !e.paused {
		t.Fatal("music played while timer paused")
	}
}

func TestNextWhilePausedUnpausesUnlessTimerPaused(t *testing.T) {
	m, es := setup(abc, ModeNext)
	m.Begin()
	e := (*es)[0]
	m.TogglePause()
	m.Next()
	if e.paused || e.last() != "/m/b.mp3" {
		t.Fatalf("paused=%v %v", e.paused, e.loads)
	}
	m.Hold()
	m.Next()
	if !e.paused {
		t.Fatal("must stay paused while the timer is paused")
	}
}

func TestStopThenBeginSpawnsFreshAndKeepsPlaceAndSettings(t *testing.T) {
	m, es := setup(abc, ModeNext)
	m.Begin()
	m.Next() // b
	m.ToggleMute()
	m.Stop()
	if !(*es)[0].stopped {
		t.Fatal("not stopped")
	}
	m.Begin()
	if len(*es) != 2 || (*es)[1].last() != "/m/b.mp3" || !(*es)[1].muted {
		t.Fatalf("engines=%d last=%q muted=%v", len(*es), (*es)[1].last(), (*es)[1].muted)
	}
}

func TestControlsBeforeStartApplyAtStart(t *testing.T) {
	m, es := setup(abc, ModeNext)
	m.Next()
	m.TogglePause()
	m.ToggleMute()
	m.CycleMode()
	if len(*es) != 0 {
		t.Fatal("must not spawn a player before the timer starts")
	}
	m.Begin()
	e := (*es)[0]
	if e.last() != "/m/b.mp3" || !e.paused || !e.muted || m.Status().Mode != ModeLoop {
		t.Fatalf("%v paused=%v muted=%v mode=%v", e.loads, e.paused, e.muted, m.Status().Mode)
	}
}

func TestMuteUnsupportedWithoutMPV(t *testing.T) {
	m, _ := setup(abc, ModeNext)
	m.hasMPV = false
	if m.ToggleMute() || m.Status().CanMute {
		t.Fatal("mute should be unsupported")
	}
}

func TestStaleEventsIgnoredAfterStop(t *testing.T) {
	m, es := setup(abc, ModeNext)
	m.Begin()
	e := (*es)[0]
	m.Stop()
	e.ev.ended(true) // late event from the old engine
	if len(e.loads) != 1 || m.Status().Active {
		t.Fatal("stale end-of-track restarted playback")
	}
}

func TestAllTracksFailingStops(t *testing.T) {
	m, es := setup(abc, ModeNext)
	m.Begin()
	e := (*es)[0]
	for i := 0; i < 3; i++ {
		e.ev.ended(false)
	}
	st := m.Status()
	if st.Active || st.Err == "" || len(e.loads) > 3 {
		t.Fatalf("active=%v err=%q loads=%d", st.Active, st.Err, len(e.loads))
	}
}

func TestOneBadTrackIsSkipped(t *testing.T) {
	m, es := setup(abc, ModeLoop)
	m.Begin()
	e := (*es)[0]
	e.ev.ended(false) // a fails: even in loop mode, move on
	if e.last() != "/m/b.mp3" {
		t.Fatalf("%v", e.loads)
	}
	e.ev.loaded("/m/b.mp3", "Song B", "Artist")
	e.ev.ended(true)
	if e.last() != "/m/b.mp3" {
		t.Fatalf("loop on good track: %v", e.loads)
	}
}

func TestMetadataShownAfterLoad(t *testing.T) {
	m, es := setup(abc, ModeNext)
	if m.Status().Title != "a" {
		t.Fatalf("filename fallback: %q", m.Status().Title)
	}
	m.Begin()
	(*es)[0].ev.loaded("/m/a.mp3", "Real Title", "Someone")
	if s := m.Status(); s.Title != "Real Title" || s.Artist != "Someone" {
		t.Fatalf("%+v", s)
	}
}

func TestNoEngineSetsError(t *testing.T) {
	m := newMusic(true)
	m.newEngine = func(engineEvents) engine { return nil }
	m.Set(abc, ModeNext)
	m.Begin()
	if m.Status().Err == "" || m.Status().Active {
		t.Fatal("expected error")
	}
}

func TestDisabledSoundIsUnavailable(t *testing.T) {
	m := newMusic(false)
	m.Set(abc, ModeNext)
	if m.Available() {
		t.Fatal("disabled sound must not be available")
	}
}

func TestResolveMusic(t *testing.T) {
	d := t.TempDir()
	mk := func(rel string) string {
		p := filepath.Join(d, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		return p
	}
	single := mk("one.mp3")
	mk("lofi/B.ogg")
	mk("lofi/a.mp3")
	mk("lofi/cover.jpg")
	mk("lofi/.hidden/x.mp3")
	mk("lofi/deep/c.flac")
	if r := ResolveMusic(single, ""); len(r) != 1 || r[0] != single {
		t.Fatalf("%v", r)
	}
	r := ResolveMusic(filepath.Join(d, "lofi"), "")
	if len(r) != 3 || filepath.Base(r[0]) != "a.mp3" || filepath.Base(r[1]) != "B.ogg" || filepath.Base(r[2]) != "c.flac" {
		t.Fatalf("%v", r)
	}
	if r := ResolveMusic(filepath.Join(d, "missing"), ""); r != nil {
		t.Fatalf("%v", r)
	}
	// fallback via sound dir
	sd := t.TempDir()
	if r := ResolveMusic("", sd); r != nil {
		t.Fatalf("%v", r)
	}
	os.MkdirAll(filepath.Join(sd, "music"), 0o755)
	os.WriteFile(filepath.Join(sd, "music", "t1.wav"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(sd, "music", "t2.wav"), []byte("x"), 0o644)
	if r := ResolveMusic("", sd); len(r) != 2 {
		t.Fatalf("%v", r)
	}
	os.WriteFile(filepath.Join(sd, "music.mp3"), []byte("x"), 0o644) // single file wins
	if r := ResolveMusic("", sd); len(r) != 1 {
		t.Fatalf("%v", r)
	}
}
