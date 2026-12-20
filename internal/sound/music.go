package sound

import (
	"math/rand"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Mode decides what plays after a track ends.
type Mode int

const (
	ModeNext   Mode = iota // play in order, wrap around at the end
	ModeLoop               // repeat the current track
	ModeRandom             // pick a random other track
)

func (m Mode) String() string {
	switch m {
	case ModeLoop:
		return "loop"
	case ModeRandom:
		return "random"
	}
	return "next"
}

// ParseMode understands "loop", "random" (or "shuffle"); anything else is ModeNext.
func ParseMode(s string) Mode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "loop":
		return ModeLoop
	case "random", "shuffle":
		return ModeRandom
	}
	return ModeNext
}

// Status is a snapshot for the UI.
type Status struct {
	Available  bool // music configured and sound enabled
	Active     bool // a player is running (focus phase is running)
	Paused     bool // not audible because of a pause (user or timer)
	UserPaused bool // paused with the music key
	Muted      bool
	CanMute    bool // needs mpv
	Title      string
	Artist     string
	Pos, Total int // 1-based position in the playlist, and its length
	Mode       Mode
	Err        string
}

// engine is one way of actually making noise. Events come from other goroutines.
type engine interface {
	load(file string)
	setPaused(bool)
	setMuted(bool)
	stop()
}

type engineEvents struct {
	loaded func(file, title, artist string) // metadata of the playing file (mpv only)
	ended  func(ok bool)                    // track finished (ok) or could not be played (!ok)
	dead   func()                           // the player process went away
}

// Music owns the playlist and the controls. All methods are safe for concurrent use.
type Music struct {
	mu      sync.Mutex
	enabled bool
	hasMPV  bool

	tracks []string
	idx    int
	mode   Mode
	hist   []int // previously played indexes, for "previous"

	userPaused, timerPaused, muted bool
	active                         bool
	eng                            engine
	gen                            int // identifies the current engine; stale events are dropped
	fails                          int
	err                            string
	meta                           map[string][2]string

	// newEngine can be replaced in tests.
	newEngine func(ev engineEvents) engine
}

func newMusic(enabled bool) *Music {
	_, err := exec.LookPath("mpv")
	m := &Music{enabled: enabled, hasMPV: err == nil, meta: map[string][2]string{}}
	m.newEngine = m.defaultEngine
	return m
}

func (m *Music) defaultEngine(ev engineEvents) engine {
	if m.hasMPV {
		if e, err := newMPV(ev); err == nil {
			return e
		}
	}
	if _, ok := pick(""); !ok {
		return nil
	}
	return newProc(ev)
}

// Set installs the track list and starting mode. One track always loops.
func (m *Music) Set(tracks []string, mode Mode) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tracks = tracks
	if len(tracks) == 1 {
		mode = ModeLoop
	}
	m.mode = mode
	m.idx = 0
	if mode == ModeRandom && len(tracks) > 1 {
		m.idx = rand.Intn(len(tracks))
	}
}

func (m *Music) available() bool { return m.enabled && len(m.tracks) > 0 }

// Available reports whether there is anything to play.
func (m *Music) Available() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.available()
}

func (m *Music) effectivePaused() bool { return m.userPaused || m.timerPaused }

// Begin is called when a focus phase starts or resumes.
func (m *Music) Begin() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.available() {
		return
	}
	m.timerPaused = false
	if m.active && m.eng != nil {
		m.eng.setPaused(m.userPaused)
		return
	}
	m.startLocked()
}

func (m *Music) startLocked() {
	m.err = ""
	m.gen++
	gen := m.gen
	eng := m.newEngine(engineEvents{
		loaded: func(file, title, artist string) { m.onLoaded(gen, file, title, artist) },
		ended:  func(ok bool) { m.onEnded(gen, ok) },
		dead:   func() { m.onDead(gen) },
	})
	if eng == nil {
		m.err = "no audio player found (install mpv)"
		return
	}
	m.eng, m.active, m.fails = eng, true, 0
	eng.setMuted(m.muted)
	eng.setPaused(m.effectivePaused())
	eng.load(m.tracks[m.idx])
}

// Hold is called when the timer pauses: the music pauses but keeps its place.
func (m *Music) Hold() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.timerPaused = true
	if m.active && m.eng != nil {
		m.eng.setPaused(true)
	}
}

// Stop ends playback (focus phase over, leaving the timer, quitting).
func (m *Music) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked()
}

func (m *Music) stopLocked() {
	m.gen++
	if m.eng != nil {
		m.eng.stop()
	}
	m.eng, m.active, m.timerPaused = nil, false, false
}

// TogglePause is the music's own pause/play. It survives timer pauses.
func (m *Music) TogglePause() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.available() {
		return
	}
	m.userPaused = !m.userPaused
	if m.active && m.eng != nil {
		m.eng.setPaused(m.effectivePaused())
	}
}

// ToggleMute reports false when the backend cannot mute (anything but mpv).
func (m *Music) ToggleMute() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.hasMPV {
		return false
	}
	m.muted = !m.muted
	if m.eng != nil {
		m.eng.setMuted(m.muted)
	}
	return true
}

// Next skips to the next track (a random one in random mode).
func (m *Music) Next() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.available() || len(m.tracks) < 2 {
		return
	}
	m.userPaused = false
	m.advanceLocked(false, false)
}

// Prev goes back to the previously played track.
func (m *Music) Prev() {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.tracks)
	if !m.available() || n < 2 {
		return
	}
	m.userPaused = false
	if k := len(m.hist); k > 0 {
		m.idx = m.hist[k-1]
		m.hist = m.hist[:k-1]
	} else {
		m.idx = (m.idx - 1 + n) % n
	}
	m.playLocked()
}

// CycleMode switches loop → random → next → loop.
func (m *Music) CycleMode() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.tracks) < 2 {
		return
	}
	switch m.mode {
	case ModeLoop:
		m.mode = ModeRandom
	case ModeRandom:
		m.mode = ModeNext
	default:
		m.mode = ModeLoop
	}
}

// advanceLocked moves to the following track. auto means the previous one
// ended by itself; failed means it could not be played at all.
func (m *Music) advanceLocked(auto, failed bool) {
	n, prev := len(m.tracks), m.idx
	switch {
	case n == 1:
	case m.mode == ModeLoop && auto && !failed:
	case m.mode == ModeRandom:
		m.idx = (prev + 1 + rand.Intn(n-1)) % n // anything but prev
	default:
		m.idx = (prev + 1) % n
	}
	if m.idx != prev {
		m.hist = append(m.hist, prev)
		if len(m.hist) > 50 {
			m.hist = m.hist[len(m.hist)-50:]
		}
	}
	m.playLocked()
}

func (m *Music) playLocked() {
	if m.active && m.eng != nil {
		m.eng.setPaused(m.effectivePaused())
		m.eng.load(m.tracks[m.idx])
	}
}

// ---- engine events ----

func (m *Music) onLoaded(gen int, file, title, artist string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if gen != m.gen {
		return
	}
	m.fails = 0
	if file != "" && (title != "" || artist != "") {
		m.meta[file] = [2]string{title, artist}
	}
}

func (m *Music) onEnded(gen int, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if gen != m.gen || !m.active {
		return
	}
	if ok {
		m.fails = 0
	} else {
		m.fails++
		if m.fails >= len(m.tracks) {
			m.stopLocked()
			m.err = "couldn't play the music (is the file or player OK?)"
			return
		}
	}
	m.advanceLocked(true, !ok)
}

func (m *Music) onDead(gen int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if gen != m.gen {
		return
	}
	m.eng, m.active = nil, false
	m.err = "the audio player exited"
}

// Status returns what the UI needs to draw the music line.
func (m *Music) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := Status{
		Available: m.available(), Active: m.active, UserPaused: m.userPaused,
		Paused: m.userPaused || m.timerPaused, Muted: m.muted, CanMute: m.hasMPV,
		Total: len(m.tracks), Mode: m.mode, Err: m.err,
	}
	if len(m.tracks) == 0 {
		return s
	}
	f := m.tracks[m.idx]
	s.Pos = m.idx + 1
	s.Title = strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
	if md, ok := m.meta[f]; ok {
		if md[0] != "" {
			s.Title = md[0]
		}
		s.Artist = md[1]
	}
	return s
}
