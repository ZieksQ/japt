package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"japt/internal/config"
)

type styles struct {
	text, muted, primary, accent, danger lipgloss.Style
	work, short, long                    lipgloss.Style
	box                                  lipgloss.Style
	border                               lipgloss.Border
	borderColor                          lipgloss.Color
}

func newStyles(c config.Config) styles {
	th := c.Theme
	fg := func(col string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(col)) }
	var b lipgloss.Border
	switch c.UI.Border {
	case "normal":
		b = lipgloss.NormalBorder()
	case "thick":
		b = lipgloss.ThickBorder()
	case "double":
		b = lipgloss.DoubleBorder()
	case "hidden":
		b = lipgloss.HiddenBorder()
	default:
		b = lipgloss.RoundedBorder()
	}
	bc := lipgloss.Color(th.Border)
	return styles{
		text: fg(th.Text), muted: fg(th.Muted), primary: fg(th.Primary),
		accent: fg(th.Accent), danger: fg(th.Danger),
		work: fg(th.Work), short: fg(th.ShortBreak), long: fg(th.LongBreak),
		border:      b,
		borderColor: bc,
		box:         lipgloss.NewStyle().Border(b).BorderForeground(bc).Padding(1, 4),
	}
}

func (s styles) timerBox(ph string, running bool) lipgloss.Style {
	bc := s.borderColor
	if running {
		bc = lipgloss.Color(fmt.Sprint(s.phase(ph).GetForeground()))
	}
	return lipgloss.NewStyle().Border(s.border).BorderForeground(bc).Padding(1, 5)
}

func (s styles) phase(ph string) lipgloss.Style {
	switch ph {
	case phShort:
		return s.short
	case phLong:
		return s.long
	}
	return s.work
}

var glyphs = map[rune][3]string{
	'0': {"┏━┓", "┃ ┃", "┗━┛"}, '1': {" ╻ ", " ┃ ", " ╹ "},
	'2': {"╺━┓", "┏━┛", "┗━╸"}, '3': {"╺━┓", "╺━┫", "╺━┛"},
	'4': {"╻ ╻", "┗━┫", "  ╹"}, '5': {"┏━╸", "┗━┓", "╺━┛"},
	'6': {"┏━╸", "┣━┓", "┗━┛"}, '7': {"╺━┓", "  ┃", "  ╹"},
	'8': {"┏━┓", "┣━┫", "┗━┛"}, '9': {"┏━┓", "┗━┫", "╺━┛"},
	':': {" ", "▪", " "},
}

func bigClock(s string) string {
	rows := make([]string, 3)
	for _, r := range s {
		g, ok := glyphs[r]
		if !ok {
			continue
		}
		for i := range rows {
			rows[i] += g[i] + " "
		}
	}
	return strings.Join(rows, "\n")
}

func fmtDur(secs int) string {
	h, m := secs/3600, secs%3600/60
	switch {
	case h > 0:
		return fmt.Sprintf("%dh %02dm", h, m)
	case m > 0:
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%ds", secs)
}

var blocks = []rune("▁▂▃▄▅▆▇█")

func maxOf(v []float64) float64 {
	m := 0.0
	for _, x := range v {
		m = math.Max(m, x)
	}
	return m
}

func spark(v []float64) string {
	m := maxOf(v)
	var b strings.Builder
	for _, x := range v {
		i := 0
		if m > 0 {
			i = int(math.Round(x / m * 7))
		}
		b.WriteRune(blocks[i])
	}
	return b.String()
}
