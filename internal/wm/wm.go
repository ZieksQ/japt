// Package wm reports which window has focus, using the IPC of the running
// compositor / window manager. Every backend is event driven: the compositor
// pushes a message when the focus changes and nothing is ever polled.
//
//	Compositor -> WM IPC -> focus changed -> JAPT
package wm

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Backend streams focus changes from one window manager.
type Backend interface {
	Name() string
	// Watch calls emit with the focused app (app_id / class) right away and then
	// on every change; "" means nothing is focused. It blocks until ctx is
	// cancelled (returns nil) or the connection drops (returns the error).
	Watch(ctx context.Context, emit func(app string)) error
}

// Names lists the supported backends in auto-detection order.
var Names = []string{"niri", "hyprland", "sway", "i3"}

// Detect picks the IPC to use. pref is "auto" (or "") or one of Names. With
// "auto" the first backend whose socket can actually be reached wins, so a
// stale $SWAYSOCK left in the environment does not fool it.
func Detect(pref string) (Backend, error) {
	return detect(pref, os.Getenv, i3SocketFromCLI)
}

func detect(pref string, getenv func(string) string, i3cli func() string) (Backend, error) {
	pref = strings.ToLower(strings.TrimSpace(pref))
	if pref == "" || pref == "auto" {
		for _, n := range Names {
			if b, sock := lookup(n, getenv, i3cli); b != nil && reachable(sock) {
				return b, nil
			}
		}
		return nil, fmt.Errorf("no supported window manager IPC found (%s)", strings.Join(Names, ", "))
	}
	known := false
	for _, n := range Names {
		known = known || n == pref
	}
	if !known {
		return nil, fmt.Errorf("unknown backend %q (use auto, %s)", pref, strings.Join(Names, ", "))
	}
	b, sock := lookup(pref, getenv, i3cli)
	if b == nil {
		return nil, fmt.Errorf("backend %q selected but its IPC socket was not found", pref)
	}
	if !reachable(sock) {
		return nil, fmt.Errorf("backend %q selected but %s is not reachable", pref, sock)
	}
	return b, nil
}

// lookup builds a backend from the environment; the second result is the
// socket used to probe whether it is alive.
func lookup(name string, getenv func(string) string, i3cli func() string) (Backend, string) {
	switch name {
	case "niri":
		if p := getenv("NIRI_SOCKET"); p != "" {
			return &niri{sock: p}, p
		}
	case "hyprland":
		sig := getenv("HYPRLAND_INSTANCE_SIGNATURE")
		if sig == "" {
			return nil, ""
		}
		for _, base := range []string{filepath.Join(getenv("XDG_RUNTIME_DIR"), "hypr"), "/tmp/hypr"} {
			dir := filepath.Join(base, sig)
			if _, err := os.Stat(filepath.Join(dir, ".socket2.sock")); err == nil {
				return &hypr{events: filepath.Join(dir, ".socket2.sock"), cmd: filepath.Join(dir, ".socket.sock")},
					filepath.Join(dir, ".socket2.sock")
			}
		}
	case "sway":
		if p := getenv("SWAYSOCK"); p != "" {
			return &i3{name: "sway", sock: p}, p
		}
	case "i3":
		p := getenv("I3SOCK")
		if p == "" {
			p = i3cli()
		}
		if p != "" {
			return &i3{name: "i3", sock: p}, p
		}
	}
	return nil, ""
}

func reachable(sock string) bool {
	c, err := net.DialTimeout("unix", sock, 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// i3SocketFromCLI asks i3 itself, for setups that don't export $I3SOCK.
func i3SocketFromCLI() string {
	p, err := exec.LookPath("i3")
	if err != nil {
		return ""
	}
	out, err := exec.Command(p, "--get-socketpath").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// watchErr hides the error caused by our own cancellation closing the socket.
func watchErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}
