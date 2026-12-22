package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"japt/internal/obsidian"
	"japt/internal/store"
)

type pickKind int

const (
	pickImport pickKind = iota
	pickExport
)

type pickItem struct{ label, detail string }

// picker is a small type-to-filter list. Typing narrows it (every word must
// match), arrows move, tab marks (import only), enter confirms.
type picker struct {
	kind  pickKind
	title string
	input textinput.Model
	all   []pickItem
	hay   []string
	shown []int // indexes into all
	cur   int   // position in shown
	top   int   // first visible position in shown
	sel   map[int]bool
	multi bool
}

func (m *Model) newPicker(kind pickKind, title string, items []pickItem, multi bool) (*picker, tea.Cmd) {
	ti := textinput.New()
	ti.Prompt = "› "
	ti.Placeholder = "type to filter"
	ti.CharLimit = 60
	ti.Width = 40
	ti.PromptStyle = m.sty.primary
	ti.TextStyle = m.sty.text
	ti.PlaceholderStyle = m.sty.muted
	ti.Cursor.Style = m.sty.primary
	p := &picker{kind: kind, title: title, input: ti, all: items, sel: map[int]bool{}, multi: multi}
	for _, it := range items {
		p.hay = append(p.hay, strings.ToLower(it.label+" "+it.detail))
	}
	p.refilter()
	return p, p.input.Focus()
}

func (p *picker) refilter() {
	terms := strings.Fields(strings.ToLower(p.input.Value()))
	p.shown = p.shown[:0]
	for i, h := range p.hay {
		ok := true
		for _, t := range terms {
			if !strings.Contains(h, t) {
				ok = false
				break
			}
		}
		if ok {
			p.shown = append(p.shown, i)
		}
	}
	p.cur, p.top = 0, 0
}

func (p *picker) move(d, rows int) {
	if len(p.shown) == 0 {
		return
	}
	p.cur = max(0, min(len(p.shown)-1, p.cur+d))
	if p.cur < p.top {
		p.top = p.cur
	}
	if p.cur >= p.top+rows {
		p.top = p.cur - rows + 1
	}
}

func (m *Model) pickRows() int {
	if m.h <= 0 {
		return 10
	}
	return max(4, min(14, m.h-16))
}

func (m *Model) closePicker() {
	m.pk = nil
	m.sc = scMenu
}

func (m *Model) pickKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.pk
	rows := m.pickRows()
	switch k.String() {
	case "esc":
		m.closePicker()
		return m, nil
	case "up", "ctrl+p":
		p.move(-1, rows)
	case "down", "ctrl+n":
		p.move(1, rows)
	case "pgup":
		p.move(-rows, rows)
	case "pgdown":
		p.move(rows, rows)
	case "tab":
		if p.multi && len(p.shown) > 0 {
			i := p.shown[p.cur]
			if p.sel[i] {
				delete(p.sel, i)
			} else {
				p.sel[i] = true
			}
			p.move(1, rows)
		}
	case "ctrl+a":
		if p.multi {
			all := len(p.shown) > 0
			for _, i := range p.shown {
				if !p.sel[i] {
					all = false
				}
			}
			for _, i := range p.shown {
				if all {
					delete(p.sel, i)
				} else {
					p.sel[i] = true
				}
			}
		}
	case "enter":
		return m.pickConfirm()
	default:
		before := p.input.Value()
		var cmd tea.Cmd
		p.input, cmd = p.input.Update(k)
		if p.input.Value() != before {
			p.refilter()
		}
		return m, cmd
	}
	return m, nil
}

func (m *Model) pickView() string {
	p := m.pk
	rows := m.pickRows()
	var b strings.Builder
	head := m.sty.primary.Bold(true).Render(p.title)
	count := fmt.Sprintf("  %d of %d", len(p.shown), len(p.all))
	if p.multi && len(p.sel) > 0 {
		count += fmt.Sprintf(" · %d selected", len(p.sel))
	}
	b.WriteString(head + m.sty.muted.Render(count) + "\n\n")
	b.WriteString(p.input.View() + "\n\n")
	if len(p.shown) == 0 {
		b.WriteString(m.sty.muted.Render("nothing matches") + "\n")
	}
	end := min(len(p.shown), p.top+rows)
	for pos := p.top; pos < end; pos++ {
		i := p.shown[pos]
		it := p.all[i]
		box := ""
		if p.multi {
			box = "[ ] "
			if p.sel[i] {
				box = "[x] "
			}
		}
		label := trunc(it.label, 52)
		switch {
		case pos == p.cur:
			b.WriteString(m.sty.primary.Bold(true).Render("▸ " + box + label))
		case p.multi && p.sel[i]:
			b.WriteString(m.sty.accent.Render("  " + box + label))
		default:
			b.WriteString(m.sty.text.Render("  " + box + label))
		}
		if it.detail != "" {
			b.WriteString("  " + m.sty.muted.Render(trunc(it.detail, 28)))
		}
		b.WriteString("\n")
	}
	if m.cfg.UI.ShowCommands {
		b.WriteString("\n")
		if p.kind == pickImport {
			b.WriteString(m.hint("↑/↓ move · tab select · ctrl+a all · enter import · esc cancel"))
		} else {
			b.WriteString(m.hint("↑/↓ move · enter add the task as a new last line · esc cancel"))
		}
	}
	return m.renderBox(m.sty.box, b.String())
}

// ---------------------------------------------------------------- obsidian flows

const noVaultMsg = "No Obsidian vault set — run: japt obsidian --vault-dir <dir>"

type scanDoneMsg struct {
	notes []obsidian.NoteInfo
	err   error
}

func (m *Model) startImport() (tea.Model, tea.Cmd) {
	vault := m.cfg.Obsidian.Vault
	if vault == "" {
		m.msg = noVaultMsg
		return m, nil
	}
	m.msg = "Scanning vault…"
	return m, func() tea.Msg {
		notes, err := obsidian.ScanNotes(vault)
		return scanDoneMsg{notes, err}
	}
}

func (m *Model) onScanDone(msg scanDoneMsg) (tea.Model, tea.Cmd) {
	if m.sc != scMenu {
		return m, nil
	}
	m.msg = ""
	if msg.err != nil {
		m.msg = "Obsidian: " + msg.err.Error()
		return m, nil
	}
	// hide notes that are already linked to an active task
	have := map[string]bool{}
	if ls, err := m.db.ActiveLinks(); err == nil {
		for _, l := range ls {
			have[l.Path] = true
		}
	}
	m.vaultNotes = m.vaultNotes[:0]
	var items []pickItem
	for _, n := range msg.itemsOrEmpty(msg.notes) {
		if have[n.Path] {
			continue
		}
		m.vaultNotes = append(m.vaultNotes, n)
		detail := fmt.Sprintf("%d open · %d done", n.Open, n.Done)
		if n.Open == 0 && n.Done == 0 {
			detail = "no checkboxes"
		}
		items = append(items, pickItem{n.Title, detail})
	}
	if len(items) == 0 {
		m.msg = "No unlinked notes (.md) found in the vault"
		return m, nil
	}
	p, cmd := m.newPicker(pickImport, "Import note from Obsidian", items, true)
	m.pk, m.sc = p, scPick
	return m, cmd
}

func (msg scanDoneMsg) itemsOrEmpty(notes []obsidian.NoteInfo) []obsidian.NoteInfo {
	return notes
}

func (m *Model) startExport() (tea.Model, tea.Cmd) {
	if len(m.tasks) == 0 {
		return m, nil
	}
	vault := m.cfg.Obsidian.Vault
	if vault == "" {
		m.msg = noVaultMsg
		return m, nil
	}
	t := m.tasks[m.cursor]
	if _, linked := m.db.GetLink(t.ID); linked {
		m.msg = "This task is already linked to an Obsidian note"
		return m, nil
	}
	m.exportTask = t
	defName := obsidian.SanitizeFilename(t.Name)
	if !m.cfg.Obsidian.ExportPrompt {
		m.doExport(defName)
		return m, nil
	}
	ti := textinput.New()
	ti.Prompt = "› "
	ti.Placeholder = defName
	ti.SetValue(defName)
	ti.CursorEnd()
	ti.CharLimit = 120
	ti.Width = 44
	ti.PromptStyle = m.sty.primary
	ti.TextStyle = m.sty.text
	ti.PlaceholderStyle = m.sty.muted
	ti.Cursor.Style = m.sty.primary
	m.exportInput = ti
	m.exportPrompt = true
	m.msg = ""
	return m, m.exportInput.Focus()
}

func (m *Model) exportKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.exportPrompt = false
		m.msg = ""
		return m, nil
	case "enter":
		name := strings.TrimSpace(m.exportInput.Value())
		if name == "" {
			name = obsidian.SanitizeFilename(m.exportTask.Name)
		}
		m.exportPrompt = false
		m.doExport(name)
		return m, nil
	}
	var cmd tea.Cmd
	m.exportInput, cmd = m.exportInput.Update(k)
	return m, cmd
}

func (m *Model) exportView() string {
	var b strings.Builder
	b.WriteString(m.sty.primary.Bold(true).Render("Export to Obsidian") + "\n\n")
	b.WriteString(m.sty.muted.Render("Task: ") + m.sty.text.Render(trunc(m.exportTask.Name, 44)) + "\n\n")
	b.WriteString(m.sty.muted.Render("New note filename (.md):") + "\n")
	b.WriteString(m.exportInput.View())
	if m.cfg.UI.ShowCommands {
		b.WriteString("\n\n" + m.hint("enter create note · esc cancel"))
	}
	return m.renderBox(m.sty.box, b.String())
}

func (m *Model) doExport(rel string) {
	todos, _ := m.db.TodosFor(m.exportTask.ID)
	cbs := make([]obsidian.Checkbox, len(todos))
	for i, td := range todos {
		cbs[i] = obsidian.Checkbox{Text: td.Title, Done: td.Done}
	}
	path, err := obsidian.CreateNote(m.cfg.Obsidian.Vault, rel, m.exportTask.Status, cbs)
	if err != nil {
		m.msg = "Export failed: " + err.Error()
		return
	}
	_ = m.db.SetLink(m.exportTask.ID, path, 0, "")
	m.reloadTasks()
	if !strings.HasSuffix(strings.ToLower(rel), ".md") {
		rel += ".md"
	}
	m.msg = "Exported to " + rel + " — status & todos linked"
}

func (m *Model) pickConfirm() (tea.Model, tea.Cmd) {
	p := m.pk
	if len(p.shown) == 0 {
		return m, nil
	}
	var idxs []int
	for i := range p.sel {
		idxs = append(idxs, i)
	}
	sort.Ints(idxs)
	if len(idxs) == 0 {
		idxs = []int{p.shown[p.cur]}
	}
	d := m.cfg.Defaults
	var first int64
	n := 0
	for _, i := range idxs {
		note := m.vaultNotes[i]
		name, err := m.db.UniqueName(note.Title, false)
		if err != nil {
			continue
		}
		id, err := m.db.CreateTask(store.Task{Name: name, WorkSecs: d.Work * 60, ShortSecs: d.ShortBreak * 60,
			LongSecs: d.LongBreak * 60, Intervals: d.Intervals})
		if err != nil {
			continue
		}
		if cbs, err := obsidian.ReadCheckboxes(note.Path); err == nil {
			for _, cb := range cbs {
				_, _ = m.db.AddTodo(id, cb.Text, cb.Done)
			}
		}
		_ = m.db.SetLink(id, note.Path, 0, "")
		if first == 0 {
			first = id
		}
		n++
	}
	m.closePicker()
	m.reloadTasks()
	switch {
	case n == 0:
		m.msg = "Nothing imported"
	case n == 1:
		// one task: set up its times right away, before starting
		t, err := m.db.GetTask(first)
		if err == nil {
			m.selectTask(first)
			return m, m.openForm(&t)
		}
	default:
		m.selectTask(first)
		m.msg = fmt.Sprintf("Imported %d tasks — t to set times, enter to start", n)
	}
	return m, nil
}
