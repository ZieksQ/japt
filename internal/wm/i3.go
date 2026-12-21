package wm

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
)

// i3 and sway speak the same IPC: "i3-ipc" + payload length + message type
// (both uint32, native endian) followed by a JSON payload.
const (
	i3Magic     = "i3-ipc"
	i3Subscribe = 2
	i3GetTree   = 4

	i3EvWorkspace = 0x80000000
	i3EvWindow    = 0x80000003
)

type i3 struct{ name, sock string }

func (b *i3) Name() string { return b.name }

func i3Send(w io.Writer, typ uint32, payload []byte) error {
	buf := make([]byte, 14, 14+len(payload))
	copy(buf, i3Magic)
	binary.NativeEndian.PutUint32(buf[6:], uint32(len(payload)))
	binary.NativeEndian.PutUint32(buf[10:], typ)
	_, err := w.Write(append(buf, payload...))
	return err
}

func i3Recv(r io.Reader) (uint32, []byte, error) {
	var h [14]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	if string(h[:6]) != i3Magic {
		return 0, nil, errors.New("not an i3 IPC message")
	}
	n := binary.NativeEndian.Uint32(h[6:10])
	if n > 64<<20 {
		return 0, nil, errors.New("i3 IPC message too large")
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return 0, nil, err
	}
	return binary.NativeEndian.Uint32(h[10:14]), p, nil
}

type i3Node struct {
	Focused bool    `json:"focused"`
	AppID   *string `json:"app_id"` // sway, native Wayland windows
	Props   struct {
		Class    string `json:"class"`
		Instance string `json:"instance"`
	} `json:"window_properties"` // X11 windows (i3, sway Xwayland)
	Nodes    []i3Node `json:"nodes"`
	Floating []i3Node `json:"floating_nodes"`
}

func (n *i3Node) app() string {
	switch {
	case n.AppID != nil && *n.AppID != "":
		return *n.AppID
	case n.Props.Class != "":
		return n.Props.Class
	}
	return n.Props.Instance
}

func findFocused(n *i3Node) *i3Node {
	if n.Focused {
		return n
	}
	for i := range n.Nodes {
		if f := findFocused(&n.Nodes[i]); f != nil {
			return f
		}
	}
	for i := range n.Floating {
		if f := findFocused(&n.Floating[i]); f != nil {
			return f
		}
	}
	return nil
}

// focused asks for the whole tree once; used for the initial state and for
// events that don't say what got focus (a window closing, an empty workspace).
func (b *i3) focused() string {
	c, err := net.Dial("unix", b.sock)
	if err != nil {
		return ""
	}
	defer c.Close()
	if i3Send(c, i3GetTree, nil) != nil {
		return ""
	}
	r := bufio.NewReader(c)
	for {
		typ, p, err := i3Recv(r)
		if err != nil {
			return ""
		}
		if typ != i3GetTree {
			continue
		}
		var root i3Node
		if json.Unmarshal(p, &root) != nil {
			return ""
		}
		if f := findFocused(&root); f != nil {
			return f.app()
		}
		return ""
	}
}

func (b *i3) Watch(ctx context.Context, emit func(string)) error {
	conn, err := net.Dial("unix", b.sock)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()

	if err := i3Send(conn, i3Subscribe, []byte(`["window","workspace"]`)); err != nil {
		return watchErr(ctx, err)
	}
	r := bufio.NewReader(conn)
	typ, p, err := i3Recv(r)
	if err != nil {
		return watchErr(ctx, err)
	}
	var ack struct {
		Success bool `json:"success"`
	}
	if typ != i3Subscribe || json.Unmarshal(p, &ack) != nil || !ack.Success {
		return fmt.Errorf("%s refused the event subscription", b.name)
	}
	emit(b.focused()) // subscribed first, so no change can slip through

	for {
		typ, p, err := i3Recv(r)
		if err != nil {
			return watchErr(ctx, err)
		}
		switch typ {
		case i3EvWindow:
			var ev struct {
				Change    string `json:"change"`
				Container i3Node `json:"container"`
			}
			if json.Unmarshal(p, &ev) != nil {
				continue
			}
			switch ev.Change {
			case "focus":
				emit(ev.Container.app())
			case "close":
				emit(b.focused()) // the next window gets focus, or nothing does
			}
		case i3EvWorkspace:
			var ev struct {
				Change string `json:"change"`
			}
			if json.Unmarshal(p, &ev) == nil && ev.Change == "focus" {
				emit(b.focused())
			}
		}
	}
}
