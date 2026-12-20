//go:build !windows

package sound

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Simulates a system without mpv: a fake pw-play that "plays" for 1.2 s.
func TestProcEngineFallback(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "pw-play"), []byte("#!/bin/sh\nexec sleep 1.2\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")

	m := newMusic(true)
	m.hasMPV = false
	m.newEngine = m.defaultEngine
	tracks := []string{"/x/a.wav", "/x/b.wav", "/x/c.wav"}
	m.Set(tracks, ModeNext)
	m.Begin()
	defer m.Stop()
	if m.Status().Err != "" {
		t.Fatalf("%+v", m.Status())
	}
	waitFor(t, "advance a->b", func() bool { return m.Status().Pos == 2 })

	m.TogglePause() // SIGSTOP: the "track" must not finish while paused
	time.Sleep(1600 * time.Millisecond)
	if m.Status().Pos != 2 {
		t.Fatalf("advanced while paused: %d", m.Status().Pos)
	}
	m.TogglePause() // SIGCONT: finishes, moves on
	waitFor(t, "advance after resume", func() bool { return m.Status().Pos == 3 })

	m.Next()
	if m.Status().Pos != 1 {
		t.Fatalf("next wraps: %d", m.Status().Pos)
	}
	if m.ToggleMute() {
		t.Fatal("mute must be unsupported without mpv")
	}
	// timer pause, then a manual next: the new track must wait for the timer
	m.Hold()
	m.Next()
	time.Sleep(1500 * time.Millisecond)
	if m.Status().Pos != 2 {
		t.Fatalf("track started or advanced while the timer was paused: %d", m.Status().Pos)
	}
	m.Begin() // timer resumes -> b plays, then c
	waitFor(t, "advance after timer resume", func() bool { return m.Status().Pos == 3 })
}
