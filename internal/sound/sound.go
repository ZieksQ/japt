// Package sound plays the alarm and the focus music (a single looping file or a
// playlist) by shelling out to whatever player is installed. mpv gives the full
// set of controls (pause, mute, next, ...); pw-play, paplay, ffplay, afplay and
// aplay still work with a reduced set. No CGO, no deps.
package sound

import (
	"context"
	_ "embed"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed alarm.wav
var defaultAlarm []byte

type player struct {
	bin  string
	args []string
	// formats it can't decode are skipped (empty = anything)
	compressed bool
}

var candidates = []player{
	{"pw-play", nil, false},
	{"paplay", nil, false},
	{"mpv", []string{"--no-video", "--really-quiet"}, true},
	{"ffplay", []string{"-nodisp", "-autoexit", "-loglevel", "quiet"}, true},
	{"afplay", nil, true},
	{"aplay", []string{"-q"}, false},
}

func pick(file string) (player, bool) {
	ext := strings.ToLower(filepath.Ext(file))
	needsCodec := ext == ".mp3" || ext == ".m4a" || ext == ".aac" || ext == ".opus"
	for _, c := range candidates {
		if _, err := exec.LookPath(c.bin); err != nil {
			continue
		}
		if needsCodec && !c.compressed {
			continue
		}
		return c, true
	}
	return player{}, false
}

func (p player) cmd(ctx context.Context, file string) *exec.Cmd {
	args := append(append([]string{}, p.args...), file)
	return exec.CommandContext(ctx, p.bin, args...)
}

var exts = []string{".wav", ".ogg", ".flac", ".mp3", ".opus", ".m4a", ".aac"}

// Find returns dir/base.<ext> for the first extension that exists, or "".
func Find(dir, base string) string {
	if dir == "" {
		return ""
	}
	for _, e := range exts {
		p := filepath.Join(dir, base+e)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func isAudio(p string) bool {
	e := strings.ToLower(filepath.Ext(p))
	for _, x := range exts {
		if e == x {
			return true
		}
	}
	return false
}

// ListTracks returns every audio file under dir (hidden folders skipped),
// sorted case-insensitively by path.
func ListTracks(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if isAudio(p) {
			out = append(out, p)
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// ResolveMusic turns the `music` setting into a track list. A file is a
// one-track list (it loops); a directory is a playlist. With no setting it
// falls back to dir/music.<ext> or a dir/music/ folder.
func ResolveMusic(path, dir string) []string {
	if path != "" {
		st, err := os.Stat(path)
		switch {
		case err != nil:
			return nil
		case st.IsDir():
			return abs(ListTracks(path))
		default:
			return abs([]string{path})
		}
	}
	if dir == "" {
		return nil
	}
	if f := Find(dir, "music"); f != "" {
		return abs([]string{f})
	}
	if st, err := os.Stat(filepath.Join(dir, "music")); err == nil && st.IsDir() {
		return abs(ListTracks(filepath.Join(dir, "music")))
	}
	return nil
}

func abs(in []string) []string {
	out := make([]string, 0, len(in))
	for _, p := range in {
		if a, err := filepath.Abs(p); err == nil {
			p = a
		}
		out = append(out, p)
	}
	return out
}

type Player struct {
	Enabled bool
	// Music is the focus-music controller (single file loop or playlist).
	Music *Music

	cache     string
	mu        sync.Mutex
	alarmStop context.CancelFunc
}

func New(cacheDir string, enabled bool) *Player {
	return &Player{Enabled: enabled, cache: cacheDir, Music: newMusic(enabled)}
}

// Backend reports which player binary will be used ("none" if nothing found).
func (p *Player) Backend() string {
	if c, ok := pick(""); ok {
		return c.bin
	}
	return "none"
}

func (p *Player) builtin() string {
	dest := filepath.Join(p.cache, "alarm.wav")
	if _, err := os.Stat(dest); err != nil {
		_ = os.MkdirAll(p.cache, 0o755)
		_ = os.WriteFile(dest, defaultAlarm, 0o644)
	}
	return dest
}

// Alarm plays file once (empty = built-in chime). Non-blocking.
func (p *Player) Alarm(file string) {
	if !p.Enabled {
		return
	}
	if file == "" {
		file = p.builtin()
	}
	c, ok := pick(file)
	if !ok {
		return
	}
	go func() { _ = c.cmd(context.Background(), file).Run() }()
}

// AlarmLoop rings file again and again until StopAlarm. Non-blocking.
func (p *Player) AlarmLoop(file string) {
	if !p.Enabled {
		return
	}
	if file == "" {
		file = p.builtin()
	}
	c, ok := pick(file)
	if !ok {
		return
	}
	p.StopAlarm()
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.alarmStop = cancel
	p.mu.Unlock()
	go func() {
		for ctx.Err() == nil {
			start := time.Now()
			_ = c.cmd(ctx, file).Run()
			gap := 1500 * time.Millisecond
			if time.Since(start) < time.Second {
				gap = 3 * time.Second // player failed instantly; don't spin
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(gap):
			}
		}
	}()
}

// StopAlarm silences a looping alarm (no-op if none is ringing).
func (p *Player) StopAlarm() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.alarmStop != nil {
		p.alarmStop()
		p.alarmStop = nil
	}
}

// Ringing reports whether a looping alarm is active.
func (p *Player) Ringing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.alarmStop != nil
}
