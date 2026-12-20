package sound

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var sockCounter atomic.Int64

// mpvEngine drives one long-lived `mpv --idle` through its JSON IPC socket.
// That gives instant pause, mute and track switching, plus tag metadata.
type mpvEngine struct {
	ev   engineEvents
	cmd  *exec.Cmd
	conn net.Conn
	sock string

	wmu sync.Mutex // serialises writes

	mu      sync.Mutex
	cur     string
	stopped bool
	nextID  int
	pending map[int]func(json.RawMessage, bool)
}

func newMPV(ev engineEvents) (*mpvEngine, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	sock := filepath.Join(dir, fmt.Sprintf("japt-%d-%d.sock", os.Getpid(), sockCounter.Add(1)))
	_ = os.Remove(sock)

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "mpv",
		"--no-video", "--idle=yes", "--really-quiet", "--no-terminal", "--audio-display=no",
		"--input-ipc-server="+sock)
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()

	var conn net.Conn
	deadline := time.Now().Add(3 * time.Second)
	for conn == nil {
		c, err := net.Dial("unix", sock)
		if err == nil {
			conn = c
			break
		}
		select {
		case <-exited:
			cancel()
			return nil, errors.New("mpv exited during startup")
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			_ = os.Remove(sock)
			return nil, errors.New("mpv IPC socket did not appear")
		}
		time.Sleep(25 * time.Millisecond)
	}

	e := &mpvEngine{ev: ev, cmd: cmd, conn: conn, sock: sock, pending: map[int]func(json.RawMessage, bool){}}
	go func() { <-exited; cancel() }()
	go e.read()
	return e, nil
}

type mpvMsg struct {
	Event     string          `json:"event"`
	Reason    string          `json:"reason"`
	RequestID int             `json:"request_id"`
	Error     string          `json:"error"`
	Data      json.RawMessage `json:"data"`
}

func (e *mpvEngine) read() {
	r := bufio.NewReader(e.conn)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			break
		}
		var m mpvMsg
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		switch {
		case m.Event == "file-loaded":
			e.requestMeta()
		case m.Event == "end-file":
			// "stop" = we replaced it ourselves; only react to real ends.
			switch m.Reason {
			case "eof":
				e.ev.ended(true)
			case "error":
				e.ev.ended(false)
			}
		case m.Event == "":
			e.mu.Lock()
			cb := e.pending[m.RequestID]
			delete(e.pending, m.RequestID)
			e.mu.Unlock()
			if cb != nil {
				cb(m.Data, m.Error == "success")
			}
		}
	}
	e.mu.Lock()
	stopped := e.stopped
	e.mu.Unlock()
	if !stopped {
		e.ev.dead()
	}
}

func (e *mpvEngine) send(cb func(json.RawMessage, bool), args ...any) {
	e.mu.Lock()
	e.nextID++
	id := e.nextID
	if cb != nil {
		e.pending[id] = cb
	}
	e.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"command": args, "request_id": id})
	e.wmu.Lock()
	_, _ = e.conn.Write(append(b, '\n'))
	e.wmu.Unlock()
}

func (e *mpvEngine) requestMeta() {
	e.mu.Lock()
	file := e.cur
	e.mu.Unlock()
	e.send(func(data json.RawMessage, ok bool) {
		var title, artist string
		if ok {
			var tags map[string]any
			if json.Unmarshal(data, &tags) == nil {
				for k, v := range tags {
					s, _ := v.(string)
					switch strings.ToLower(k) {
					case "title":
						title = strings.TrimSpace(s)
					case "artist":
						artist = strings.TrimSpace(s)
					}
				}
			}
		}
		e.ev.loaded(file, title, artist)
	}, "get_property", "metadata")
}

func (e *mpvEngine) load(file string) {
	e.mu.Lock()
	e.cur = file
	e.mu.Unlock()
	e.send(nil, "loadfile", file, "replace")
}

func (e *mpvEngine) setPaused(p bool) { e.send(nil, "set_property", "pause", p) }
func (e *mpvEngine) setMuted(m bool)  { e.send(nil, "set_property", "mute", m) }

func (e *mpvEngine) stop() {
	e.mu.Lock()
	if e.stopped {
		e.mu.Unlock()
		return
	}
	e.stopped = true
	e.mu.Unlock()
	e.send(nil, "quit")
	_ = e.conn.Close()
	if e.cmd.Process != nil {
		_ = e.cmd.Process.Kill()
	}
	_ = os.Remove(e.sock)
}
