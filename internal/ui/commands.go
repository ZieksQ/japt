package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"japt/internal/config"
)

type cmdEntry struct {
	key  string
	desc string
}

func (m *Model) toggleCommands() {
	m.cfg.UI.ShowCommands = !m.cfg.UI.ShowCommands
	_ = config.SetBool("ui", "show_commands", m.cfg.UI.ShowCommands)
}

func (m *Model) pageCommands() (string, []cmdEntry) {
	switch m.sc {
	case scTimer:
		if m.todoOpen {
			return "Session Todos", []cmdEntry{
				{"↑/k, ↓/j", "move selection"},
				{"space / enter", "check or uncheck todo"},
				{"a / n", "add new todo"},
				{"e", "edit selected todo"},
				{"d / x", "delete selected todo"},
				{"t / esc", "back to timer"},
			}
		}
		cmds := []cmdEntry{
			{"space / p", "start or pause timer"},
			{"+", "add 1 minute"},
			{"t", "open task todo list"},
			{"s", "skip current phase"},
			{"d", "finish task (confirms if todos left)"},
			{"esc / q", "back to menu (saves progress)"},
		}
		if m.t != nil && m.t.task.Phase == phWork && m.snd.Music.Available() {
			cmds = append(cmds,
				cmdEntry{"[ / ]", "previous / next track"},
				cmdEntry{"a", "pause / resume music"},
				cmdEntry{"m", "mute / unmute music"},
				cmdEntry{"l", "cycle playlist mode"},
			)
		}
		return "Pomodoro Timer", cmds
	case scHistory:
		if m.hTab == tabTasks {
			return "History · Tasks", []cmdEntry{
				{"↑ / ↓", "select task"},
				{"tab", "switch to All tab"},
				{"esc / q / h", "back to menu"},
			}
		}
		return "History · All", []cmdEntry{
			{"← / →", "change date range"},
			{"tab", "switch to Tasks tab"},
			{"esc / q / h", "back to menu"},
		}
	default:
		cmds := []cmdEntry{
			{"↑/k, ↓/j", "select task"},
			{"enter", "start or resume task"},
			{"n", "new task"},
			{"t", "edit selected task"},
			{"h", "open history"},
			{"x", "mark selected task done"},
			{"q / esc", "quit"},
		}
		if m.cfg.Obsidian.Vault != "" {
			cmds = append(cmds,
				cmdEntry{"i", "import Obsidian note"},
				cmdEntry{"o", "export task as Obsidian note"},
			)
		}
		return "Menu", cmds
	}
}

func (m *Model) commandsKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "/", "esc", "q":
		m.helpOpen = false
	case "c":
		m.toggleCommands()
	}
	return m, nil
}

func (m *Model) commandsView() string {
	page, cmds := m.pageCommands()
	var b strings.Builder
	b.WriteString(m.sty.primary.Bold(true).Render("Commands · "+page) + "\n\n")
	for _, c := range cmds {
		b.WriteString(m.sty.accent.Render(fmt.Sprintf("%-15s", c.key)) + m.sty.text.Render(c.desc) + "\n")
	}
	state := "shown"
	if !m.cfg.UI.ShowCommands {
		state = "hidden"
	}
	b.WriteString("\n")
	b.WriteString(m.sty.accent.Render(fmt.Sprintf("%-15s", "c")) + m.sty.text.Render(fmt.Sprintf("toggle bottom command hints (%s)", state)) + "\n")
	b.WriteString(m.sty.accent.Render(fmt.Sprintf("%-15s", "/ or esc")) + m.sty.text.Render("close this help") + "\n")
	return m.renderBox(m.sty.box, b.String())
}
