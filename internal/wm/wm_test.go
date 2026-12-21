package wm

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func listen(t *testing.T, name string) (string, net.Listener) {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return p, l
}

// collect runs b.Watch and returns a channel with every emitted app.
func collect(t *testing.T, b Backend) (<-chan string, context.CancelFunc, <-chan error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ch, done := make(chan string, 32), make(chan error, 1)
	go func() { done <- b.Watch(ctx, func(a string) { ch <- a }) }()
	return ch, cancel, done
}

func want(t *testing.T, ch <-chan string, apps ...string) {
	t.Helper()
	for _, w := range apps {
		select {
		case got := <-ch:
			if got != w {
				t.Fatalf("got focus %q, want %q", got, w)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %q", w)
		}
	}
}

func stops(t *testing.T, cancel context.CancelFunc, done <-chan error) {
	t.Helper()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Watch after cancel returned %v, want nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Watch did not stop after cancel")
	}
}

// ---------------------------------------------------------------- sway / i3

const treeFocusedKitty = `{"focused":false,"nodes":[{"focused":false,"nodes":[
 {"focused":false,"app_id":"firefox","nodes":[]},
 {"focused":true,"app_id":"kitty","nodes":[]}]}],"floating_nodes":[]}`

const treeX11 = `{"focused":false,"nodes":[{"focused":true,"app_id":null,
 "window_properties":{"class":"Navigator","instance":"navigator"},"nodes":[]}]}`

const treeEmptyWorkspace = `{"focused":false,"nodes":[{"focused":true,"type":"workspace","nodes":[]}]}`

// fakeI3 answers GET_TREE with *tree and pushes whatever arrives on events to
// subscribers.
func fakeI3(t *testing.T, tree *string) (sock string, events chan [2]any) {
	t.Helper()
	sock, l := listen(t, "i3.sock")
	events = make(chan [2]any, 16)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				typ, _, err := i3Recv(r)
				if err != nil {
					return
				}
				switch typ {
				case i3GetTree:
					_ = i3Send(c, i3GetTree, []byte(*tree))
				case i3Subscribe:
					_ = i3Send(c, i3Subscribe, []byte(`{"success":true}`))
					for ev := range events {
						if i3Send(c, ev[0].(uint32), []byte(ev[1].(string))) != nil {
							return
						}
					}
				}
			}()
		}
	}()
	return sock, events
}

func TestI3Family(t *testing.T) {
	tree := treeFocusedKitty
	sock, events := fakeI3(t, &tree)
	b := &i3{name: "sway", sock: sock}
	ch, cancel, done := collect(t, b)

	want(t, ch, "kitty") // initial state comes from GET_TREE

	events <- [2]any{uint32(i3EvWindow), `{"change":"focus","container":{"app_id":"firefox","window_properties":{"class":""}}}`}
	want(t, ch, "firefox")

	// X11 window: no app_id, class is used
	events <- [2]any{uint32(i3EvWindow), `{"change":"focus","container":{"app_id":null,"window_properties":{"class":"Navigator"}}}`}
	want(t, ch, "Navigator")

	// title changes are not focus changes
	events <- [2]any{uint32(i3EvWindow), `{"change":"title","container":{"app_id":"zzz"}}`}
	// closing the last window: tree says nothing is focused
	tree = treeEmptyWorkspace
	events <- [2]any{uint32(i3EvWindow), `{"change":"close","container":{"app_id":"Navigator"}}`}
	want(t, ch, "")

	// switching workspace re-reads the tree
	tree = treeX11
	events <- [2]any{uint32(i3EvWorkspace), `{"change":"focus"}`}
	want(t, ch, "Navigator")
	events <- [2]any{uint32(i3EvWorkspace), `{"change":"init"}`} // ignored

	stops(t, cancel, done)
	close(events)
}

func TestI3RefusedSubscription(t *testing.T) {
	sock, l := listen(t, "bad.sock")
	go func() {
		c, _ := l.Accept()
		r := bufio.NewReader(c)
		i3Recv(r)
		i3Send(c, i3Subscribe, []byte(`{"success":false}`))
	}()
	err := (&i3{name: "i3", sock: sock}).Watch(context.Background(), func(string) {})
	if err == nil {
		t.Fatal("want an error when the subscription is refused")
	}
}

// ---------------------------------------------------------------- hyprland

func TestHyprland(t *testing.T) {
	dir := t.TempDir()
	evSock, evL := listen2(t, filepath.Join(dir, ".socket2.sock"))
	cmdSock, cmdL := listen2(t, filepath.Join(dir, ".socket.sock"))

	go func() { // command socket: j/activewindow
		for {
			c, err := cmdL.Accept()
			if err != nil {
				return
			}
			buf := make([]byte, 64)
			n, _ := c.Read(buf)
			if string(buf[:n]) == "j/activewindow" {
				io.WriteString(c, `{"address":"0x1","class":"foot","title":"a, b"}`)
			}
			c.Close()
		}
	}()
	conns := make(chan net.Conn, 1)
	go func() {
		c, err := evL.Accept()
		if err == nil {
			conns <- c
		}
	}()

	ch, cancel, done := collect(t, &hypr{events: evSock, cmd: cmdSock})
	want(t, ch, "foot")

	c := <-conns
	io.WriteString(c, "workspace>>2\nactivewindowv2>>0xabc\nactivewindow>>firefox,Some page, with commas\n")
	want(t, ch, "firefox")
	io.WriteString(c, "closewindow>>0xabc\nactivewindow>>,\n")
	want(t, ch, "")

	stops(t, cancel, done)
	c.Close()
}

func listen2(t *testing.T, path string) (string, net.Listener) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return path, l
}

// ---------------------------------------------------------------- niri

func TestNiri(t *testing.T) {
	sock, l := listen(t, "niri.sock")
	lines := make(chan string, 16)
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		got, _ := bufio.NewReader(c).ReadString('\n')
		if got != "\"EventStream\"\n" {
			t.Errorf("client sent %q", got)
		}
		io.WriteString(c, "{\"Ok\":\"Handled\"}\n")
		for s := range lines {
			io.WriteString(c, s+"\n")
		}
	}()

	ch, cancel, done := collect(t, &niri{sock: sock})
	lines <- `{"WindowsChanged":{"windows":[{"id":1,"title":"x","app_id":"kitty","is_focused":false},{"id":2,"title":"y","app_id":"firefox","is_focused":true}]}}`
	want(t, ch, "firefox")
	lines <- `{"WindowFocusChanged":{"id":1}}`
	want(t, ch, "kitty")
	lines <- `{"WorkspacesChanged":{"workspaces":[]}}` // unrelated
	lines <- `{"WindowOpenedOrChanged":{"window":{"id":3,"title":"n","app_id":"nautilus","is_focused":true}}}`
	want(t, ch, "nautilus")
	lines <- `{"WindowOpenedOrChanged":{"window":{"id":1,"title":"new title","app_id":"kitty","is_focused":false}}}` // not focused: silent
	lines <- `{"WindowClosed":{"id":3}}`
	want(t, ch, "")
	lines <- `{"WindowFocusChanged":{"id":null}}`
	want(t, ch, "")
	lines <- `{"WindowFocusChanged":{"id":2}}`
	want(t, ch, "firefox")

	stops(t, cancel, done)
	close(lines)
}

func TestNiriRefusal(t *testing.T) {
	sock, l := listen(t, "niri.sock")
	go func() {
		c, _ := l.Accept()
		bufio.NewReader(c).ReadString('\n')
		io.WriteString(c, "{\"Err\":\"nope\"}\n")
	}()
	if err := (&niri{sock: sock}).Watch(context.Background(), func(string) {}); err == nil {
		t.Fatal("want an error when niri answers Err")
	}
}

// ---------------------------------------------------------------- detection

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	alive, l := listen(t, "alive.sock")
	_ = dir
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	dead := filepath.Join(t.TempDir(), "gone.sock")
	none := func() string { return "" }
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	// a stale $SWAYSOCK is skipped, the live i3 wins
	b, err := detect("auto", env(map[string]string{"SWAYSOCK": dead, "I3SOCK": alive}), none)
	if err != nil || b.Name() != "i3" {
		t.Fatalf("auto = %v, %v; want i3", b, err)
	}
	// niri comes first
	b, err = detect("", env(map[string]string{"NIRI_SOCKET": alive, "SWAYSOCK": alive}), none)
	if err != nil || b.Name() != "niri" {
		t.Fatalf("auto = %v, %v; want niri", b, err)
	}
	// i3 socket asked from the i3 binary
	b, err = detect("auto", env(nil), func() string { return alive })
	if err != nil || b.Name() != "i3" {
		t.Fatalf("auto via cli = %v, %v; want i3", b, err)
	}
	// nothing available
	if _, err = detect("auto", env(map[string]string{"SWAYSOCK": dead}), none); err == nil {
		t.Fatal("want an error when nothing is reachable")
	}
	// explicit choice
	b, err = detect("sway", env(map[string]string{"SWAYSOCK": alive, "NIRI_SOCKET": alive}), none)
	if err != nil || b.Name() != "sway" {
		t.Fatalf("sway = %v, %v", b, err)
	}
	if _, err = detect("niri", env(nil), none); err == nil || !strings.Contains(err.Error(), "niri") {
		t.Fatalf("want a niri error, got %v", err)
	}
	if _, err = detect("kde", env(nil), none); err == nil {
		t.Fatal("want an error for an unknown backend")
	}
}

func TestDetectHyprlandPath(t *testing.T) {
	rt := t.TempDir()
	sig := "abc123"
	dir := filepath.Join(rt, "hypr", sig)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, l := listen2(t, filepath.Join(dir, ".socket2.sock"))
	_ = l
	env := func(k string) string {
		return map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": sig, "XDG_RUNTIME_DIR": rt}[k]
	}
	b, err := detect("auto", env, func() string { return "" })
	if err != nil || b.Name() != "hyprland" {
		t.Fatalf("auto = %v, %v; want hyprland", b, err)
	}
	if b.(*hypr).cmd != filepath.Join(dir, ".socket.sock") {
		t.Fatalf("command socket = %s", b.(*hypr).cmd)
	}
}
