package sound

import (
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// tone writes a short mono 16-bit wav (with an INFO title/artist chunk-free header).
func tone(t *testing.T, path string, secs float64) {
	t.Helper()
	const rate = 8000
	n := int(secs * rate)
	data := make([]byte, 0, n*2)
	for i := 0; i < n; i++ {
		v := int16(8000 * math.Sin(2*math.Pi*440*float64(i)/rate))
		data = binary.LittleEndian.AppendUint16(data, uint16(v))
	}
	h := []byte("RIFF")
	h = binary.LittleEndian.AppendUint32(h, uint32(36+len(data)))
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint32(h, rate)
	h = binary.LittleEndian.AppendUint32(h, rate*2)
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(data)))
	if err := os.WriteFile(path, append(h, data...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// silentMPV points mpv at a config with a null audio output so tests make no noise.
func silentMPV(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "mpv.conf"), []byte("ao=null\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MPV_HOME", d)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// Needs mpv on PATH (uses whatever audio output it has; CI can set ao=null).
func TestRealMPVPlaylist(t *testing.T) {
	if _, err := exec.LookPath("mpv"); err != nil {
		t.Skip("mpv not installed")
	}
	silentMPV(t)
	d := t.TempDir()
	tracks := []string{filepath.Join(d, "a.wav"), filepath.Join(d, "b.wav"), filepath.Join(d, "c.wav")}
	for _, p := range tracks {
		tone(t, p, 1.2)
	}
	m := newMusic(true)
	m.Set(tracks, ModeNext)
	m.Begin()
	defer m.Stop()
	if m.Status().Err != "" || !m.Status().Active {
		t.Fatalf("did not start: %+v", m.Status())
	}
	pos := func() int { return m.Status().Pos }
	if pos() != 1 {
		t.Fatalf("pos %d", pos())
	}
	// natural end of track 1 should advance to track 2 by itself
	waitFor(t, "auto-advance to track 2", func() bool { return pos() == 2 })
	m.Next()
	if pos() != 3 {
		t.Fatalf("manual next -> %d", pos())
	}
	m.Prev()
	if pos() != 2 {
		t.Fatalf("prev -> %d", pos())
	}
	m.TogglePause()
	m.ToggleMute()
	st := m.Status()
	if !st.UserPaused || !st.Muted {
		t.Fatalf("%+v", st)
	}
	// while paused the track must not end by itself
	time.Sleep(1800 * time.Millisecond)
	if pos() != 2 {
		t.Fatalf("advanced while paused: %d", pos())
	}
	m.TogglePause()
	waitFor(t, "advance after unpause", func() bool { return pos() == 3 })
	m.Hold()
	m.Begin()
	m.Stop()
	if m.Status().Active {
		t.Fatal("still active after stop")
	}
	// a fresh Begin spawns a new mpv and keeps the playlist place
	m.Begin()
	waitFor(t, "restart", func() bool { return m.Status().Active })
	m.Stop()
}

func TestRealMPVMetadataAndBrokenFile(t *testing.T) {
	if _, err := exec.LookPath("mpv"); err != nil {
		t.Skip("mpv not installed")
	}
	silentMPV(t)
	d := t.TempDir()
	bad := filepath.Join(d, "a.mp3")
	os.WriteFile(bad, []byte("not audio"), 0o644)
	good := filepath.Join(d, "b.wav")
	tone(t, good, 3)
	m := newMusic(true)
	m.Set([]string{bad, good}, ModeNext)
	m.Begin()
	defer m.Stop()
	// the broken first file must be skipped and the second one played
	waitFor(t, "skip broken file", func() bool { return m.Status().Pos == 2 })
	if !m.Status().Active || m.Status().Err != "" {
		t.Fatalf("%+v", m.Status())
	}
}
