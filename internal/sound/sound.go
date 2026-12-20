// Package sound plays an alarm and optional looping music by shelling out to
// whatever player is installed (pw-play, paplay, ffplay, mpv, ...). No CGO, no deps.
package sound

import (
	"context"
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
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

var exts = []string{".wav", ".ogg", ".flac", ".mp3", ".opus", ".m4a"}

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

type Player struct {
	Enabled bool
	cache   string
	mu      sync.Mutex
	cancel  context.CancelFunc
}

func New(cacheDir string, enabled bool) *Player { return &Player{Enabled: enabled, cache: cacheDir} }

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

// StartMusic loops file until StopMusic. Non-blocking.
func (p *Player) StartMusic(file string) {
	if !p.Enabled || file == "" {
		return
	}
	p.StopMusic()
	c, ok := pick(file)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.mu.Lock()
	p.cancel = cancel
	p.mu.Unlock()
	go func() {
		for ctx.Err() == nil {
			start := time.Now()
			_ = c.cmd(ctx, file).Run()
			if time.Since(start) < time.Second && ctx.Err() == nil {
				time.Sleep(time.Second) // player failed instantly; don't spin
			}
		}
	}()
}

func (p *Player) StopMusic() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
}
