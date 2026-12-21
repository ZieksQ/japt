package wm

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
)

// Hyprland has two sockets: .socket.sock answers commands, .socket2.sock
// streams "event>>data" lines.
type hypr struct{ events, cmd string }

func (b *hypr) Name() string { return "hyprland" }

func (b *hypr) focused() string {
	c, err := net.Dial("unix", b.cmd)
	if err != nil {
		return ""
	}
	defer c.Close()
	if _, err := io.WriteString(c, "j/activewindow"); err != nil {
		return ""
	}
	data, err := io.ReadAll(c)
	if err != nil {
		return ""
	}
	var w struct {
		Class string `json:"class"`
	}
	if json.Unmarshal(data, &w) != nil {
		return ""
	}
	return w.Class
}

func (b *hypr) Watch(ctx context.Context, emit func(string)) error {
	conn, err := net.Dial("unix", b.events)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()

	emit(b.focused())

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		ev, data, ok := strings.Cut(sc.Text(), ">>")
		if !ok || ev != "activewindow" {
			continue
		}
		class, _, _ := strings.Cut(data, ",") // "class,title"; the title may hold commas
		emit(class)
	}
	return watchErr(ctx, sc.Err())
}
