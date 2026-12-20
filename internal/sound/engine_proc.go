package sound

import (
	"context"
	"os"
	"sync"
	"time"
)

// procEngine plays one track at a time with whatever player is installed
// (pw-play, paplay, ffplay, ...). Pause freezes the process (SIGSTOP), so
// there is no mute, and no tag metadata.
type procEngine struct {
	ev engineEvents

	mu      sync.Mutex
	paused  bool
	pending string // file waiting for un-pause
	cancel  context.CancelFunc
	proc    *os.Process
	gen     int
	stopped bool
}

func newProc(ev engineEvents) *procEngine { return &procEngine{ev: ev} }

func (e *procEngine) load(file string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.killLocked()
	if e.paused {
		e.pending = file
		return
	}
	e.spawnLocked(file)
}

func (e *procEngine) killLocked() {
	e.gen++
	e.pending = ""
	if e.cancel != nil {
		e.cancel()
		e.cancel, e.proc = nil, nil
	}
}

func (e *procEngine) spawnLocked(file string) {
	c, ok := pick(file)
	if !ok {
		go e.ev.ended(false)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := c.cmd(ctx, file)
	if err := cmd.Start(); err != nil {
		cancel()
		go e.ev.ended(false)
		return
	}
	e.cancel, e.proc = cancel, cmd.Process
	g, start := e.gen, time.Now()
	go func() {
		_ = cmd.Wait()
		e.mu.Lock()
		current := e.gen == g && !e.stopped
		e.mu.Unlock()
		if !current || ctx.Err() != nil {
			return
		}
		// a track that "ends" within a second never really played
		e.ev.ended(time.Since(start) >= time.Second)
	}()
}

func (e *procEngine) setPaused(p bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p == e.paused {
		return
	}
	e.paused = p
	if p {
		if e.proc != nil {
			stopProc(e.proc)
		}
		return
	}
	if e.pending != "" {
		f := e.pending
		e.pending = ""
		e.spawnLocked(f)
	} else if e.proc != nil {
		contProc(e.proc)
	}
}

func (e *procEngine) setMuted(bool) {}

func (e *procEngine) stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = true
	e.killLocked()
}
