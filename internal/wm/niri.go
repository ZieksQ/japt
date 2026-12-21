package wm

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
)

// niri: send "EventStream", then read one JSON event per line.
type niri struct{ sock string }

func (b *niri) Name() string { return "niri" }

type niriWindow struct {
	ID        uint64  `json:"id"`
	AppID     *string `json:"app_id"`
	IsFocused bool    `json:"is_focused"`
}

func (w niriWindow) app() string {
	if w.AppID == nil {
		return ""
	}
	return *w.AppID
}

func (b *niri) Watch(ctx context.Context, emit func(string)) error {
	conn, err := net.Dial("unix", b.sock)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()

	if _, err := io.WriteString(conn, "\"EventStream\"\n"); err != nil {
		return watchErr(ctx, err)
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20) // WindowsChanged lists every window
	if !sc.Scan() {
		return watchErr(ctx, firstErr(sc.Err(), io.ErrUnexpectedEOF))
	}
	if !strings.HasPrefix(sc.Text(), `{"Ok"`) {
		return errors.New("niri refused the event stream: " + sc.Text())
	}

	wins := map[uint64]string{}
	var focus uint64 // 0 = nothing focused
	for sc.Scan() {
		var ev map[string]json.RawMessage
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		if raw, ok := ev["WindowsChanged"]; ok {
			var v struct {
				Windows []niriWindow `json:"windows"`
			}
			if json.Unmarshal(raw, &v) != nil {
				continue
			}
			wins, focus = map[uint64]string{}, 0
			for _, w := range v.Windows {
				wins[w.ID] = w.app()
				if w.IsFocused {
					focus = w.ID
				}
			}
			emit(wins[focus])
		} else if raw, ok := ev["WindowOpenedOrChanged"]; ok {
			var v struct {
				Window niriWindow `json:"window"`
			}
			if json.Unmarshal(raw, &v) != nil {
				continue
			}
			wins[v.Window.ID] = v.Window.app()
			if v.Window.IsFocused {
				focus = v.Window.ID
			}
			if focus == v.Window.ID {
				emit(wins[focus])
			}
		} else if raw, ok := ev["WindowFocusChanged"]; ok {
			var v struct {
				ID *uint64 `json:"id"`
			}
			if json.Unmarshal(raw, &v) != nil {
				continue
			}
			focus = 0
			if v.ID != nil {
				focus = *v.ID
			}
			emit(wins[focus])
		} else if raw, ok := ev["WindowClosed"]; ok {
			var v struct {
				ID uint64 `json:"id"`
			}
			if json.Unmarshal(raw, &v) != nil {
				continue
			}
			delete(wins, v.ID)
			if v.ID == focus {
				focus = 0
				emit("")
			}
		}
	}
	return watchErr(ctx, sc.Err())
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
