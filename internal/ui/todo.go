package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"japt/internal/obsidian"
)

type todoMode int

const (
	todoList todoMode = iota
	todoAdd
	todoEdit
)

func (m *Model) reloadTodos() {
	if m.t == nil {
		m.todos = nil
		m.todoCur = 0
		return
	}
	m.todos, _ = m.db.TodosFor(m.t.task.ID)
	if m.todoCur >= len(m.todos) {
		m.todoCur = len(m.todos) - 1
	}
	if m.todoCur < 0 {
		m.todoCur = 0
	}
}

func (m *Model) openTodo() tea.Cmd {
	m.todoOpen = true
	m.todoMode = todoList
	m.confirm = false
	m.msg = ""
	m.reloadTodos()
	return nil
}

func (m *Model) newTodoInput(val, placeholder string) tea.Cmd {
	ti := textinput.New()
	ti.Prompt = "› "
	ti.Placeholder = placeholder
	ti.CharLimit = 120
	ti.Width = 44
	ti.PromptStyle = m.sty.primary
	ti.TextStyle = m.sty.text
	ti.PlaceholderStyle = m.sty.muted
	ti.Cursor.Style = m.sty.primary
	if val != "" {
		ti.SetValue(val)
		ti.CursorEnd()
	}
	m.todoInput = ti
	return m.todoInput.Focus()
}

func (m *Model) syncLinkedNote(taskID int64) {
	l, ok := m.db.GetLink(taskID)
	if !ok || l.Line != 0 {
		return
	}
	todos, err := m.db.TodosFor(taskID)
	if err != nil {
		return
	}
	cbs := make([]obsidian.Checkbox, len(todos))
	for i, td := range todos {
		cbs[i] = obsidian.Checkbox{Text: td.Title, Done: td.Done}
	}
	_ = obsidian.SyncNoteCheckboxes(l.Path, cbs)
}

func (m *Model) todoKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if m.todoMode == todoAdd || m.todoMode == todoEdit {
		switch key {
		case "esc":
			m.todoMode = todoList
			m.todoEditID = 0
			return m, nil
		case "enter":
			title := strings.TrimSpace(m.todoInput.Value())
			if title != "" {
				if m.todoMode == todoAdd {
					if id, err := m.db.AddTodo(m.t.task.ID, title, false); err == nil {
						m.reloadTodos()
						for i, td := range m.todos {
							if td.ID == id {
								m.todoCur = i
								break
							}
						}
					}
				} else if m.todoEditID != 0 {
					_ = m.db.UpdateTodoTitle(m.todoEditID, title)
					m.reloadTodos()
				}
				m.syncLinkedNote(m.t.task.ID)
			}
			m.todoMode = todoList
			m.todoEditID = 0
			return m, nil
		}
		var cmd tea.Cmd
		m.todoInput, cmd = m.todoInput.Update(k)
		return m, cmd
	}

	switch key {
	case "t", "esc", "q":
		m.todoOpen = false
		return m, nil
	case "/":
		m.helpOpen = true
		return m, nil
	case "c":
		m.toggleCommands()
		return m, nil
	case "up", "k":
		if m.todoCur > 0 {
			m.todoCur--
		}
	case "down", "j":
		if m.todoCur < len(m.todos)-1 {
			m.todoCur++
		}
	case " ", "space", "enter":
		if len(m.todos) > 0 {
			td := m.todos[m.todoCur]
			_ = m.db.SetTodoDone(td.ID, !td.Done)
			m.reloadTodos()
			m.syncLinkedNote(m.t.task.ID)
		}
	case "a", "n":
		m.todoMode = todoAdd
		return m, m.newTodoInput("", "New todo item")
	case "e":
		if len(m.todos) > 0 {
			td := m.todos[m.todoCur]
			m.todoMode = todoEdit
			m.todoEditID = td.ID
			return m, m.newTodoInput(td.Title, "Edit todo item")
		}
	case "d", "x", "backspace":
		if len(m.todos) > 0 {
			td := m.todos[m.todoCur]
			_ = m.db.DeleteTodo(td.ID)
			m.reloadTodos()
			m.syncLinkedNote(m.t.task.ID)
		}
	}
	return m, nil
}

func (m *Model) todoSummary() (done, total int) {
	for _, td := range m.todos {
		total++
		if td.Done {
			done++
		}
	}
	return done, total
}

func (m *Model) todoView() string {
	t := m.t
	left := t.left()
	if left < 0 {
		left = 0
	}
	secs := int(math.Ceil(left.Seconds()))
	clock := fmt.Sprintf("%02d:%02d", secs/60, secs%60)

	state := "● READY"
	if t.running {
		state = "▶ RUNNING"
	} else if t.started {
		state = "⏸ PAUSED"
	}

	done, total := m.todoSummary()
	header := m.sty.primary.Bold(true).Render("Todos — "+trunc(t.task.Name, 34)) +
		m.sty.muted.Render(fmt.Sprintf("  (%d/%d)", done, total))
	timerBadge := m.sty.accent.Render(fmt.Sprintf("%s %s · %s", state, clock, m.label(t.task.Phase)))

	var b strings.Builder
	b.WriteString(header + "\n")
	b.WriteString(timerBadge + "\n\n")

	if m.todoMode == todoAdd || m.todoMode == todoEdit {
		label := "Add todo:"
		if m.todoMode == todoEdit {
			label = "Edit todo:"
		}
		b.WriteString(m.sty.muted.Render(label) + "\n")
		b.WriteString(m.todoInput.View() + "\n\n")
	}

	if len(m.todos) == 0 {
		b.WriteString(m.sty.muted.Render("No todos yet. Press a to add one.") + "\n")
	} else {
		maxRows := len(m.todos)
		if m.h > 0 {
			maxRows = max(3, min(len(m.todos), m.h-14))
		}
		top := 0
		if m.todoCur >= maxRows {
			top = m.todoCur - maxRows + 1
		}
		end := min(len(m.todos), top+maxRows)
		for i := top; i < end; i++ {
			td := m.todos[i]
			box := "[ ] "
			if td.Done {
				box = "[x] "
			}
			line := box + trunc(td.Title, 52)
			switch {
			case i == m.todoCur:
				b.WriteString(m.sty.primary.Bold(true).Render("▸ "+line) + "\n")
			case td.Done:
				b.WriteString(m.sty.muted.Render("  "+line) + "\n")
			default:
				b.WriteString(m.sty.text.Render("  "+line) + "\n")
			}
		}
	}

	if m.cfg.UI.ShowCommands {
		b.WriteString("\n")
		if m.todoMode != todoList {
			b.WriteString(m.hint("enter save · esc cancel"))
		} else {
			b.WriteString(m.hint("↑/↓ move · space toggle · a add · e edit · d delete · / cmds · t/esc timer"))
		}
	}
	return m.renderBox(m.sty.box, b.String())
}
