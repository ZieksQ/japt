// Package ui is the Bubble Tea front end for JAPT.
package ui

import (
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"japt/internal/config"
	"japt/internal/obsidian"
	"japt/internal/sound"
	"japt/internal/store"
)

const (
	phWork  = "work"
	phShort = "short"
	phLong  = "long"
)

type screen int

const (
	scMenu screen = iota
	scForm
	scTimer
	scHistory
	scPick
)

type tickMsg struct{ gen int }

type timer struct {
	task      store.Task
	total     time.Duration // current phase length incl. +1 min additions
	remaining time.Duration // valid while not running
	endAt     time.Time     // valid while running
	running   bool
	started   bool // session row exists
	sessionID int64
	ext       int
	pauses    int
	lastSave  time.Time
}

func (t *timer) left() time.Duration {
	if t.running {
		return time.Until(t.endAt)
	}
	return t.remaining
}

func (t *timer) actualSecs() int {
	if !t.started {
		return 0
	}
	a := int((t.total - t.left()).Seconds())
	if a < 0 {
		a = 0
	}
	return a
}

func (t *timer) reset(d time.Duration) {
	t.total, t.remaining = d, d
	t.running, t.started = false, false
	t.sessionID, t.ext, t.pauses = 0, 0, 0
}

type Model struct {
	cfg     config.Config
	db      *store.Store
	snd     *sound.Player
	alarm   string
	sty     styles
	w, h    int
	sc      screen
	msg     string
	confirm bool

	tasks  []store.Task
	cursor int
	linked map[int64]bool // active tasks tied to an Obsidian checkbox

	inputs []textinput.Model
	focus  int
	editID int64 // task being edited in the form (0 = new task)

	pk         *picker // Obsidian import / export chooser
	vaultItems []obsidian.Item
	vaultFiles []string
	exportTask store.Task

	t   *timer
	gen int

	stats    []store.TaskStat
	tbl      table.Model
	sessions []store.Session
}

func New(cfg config.Config, db *store.Store, snd *sound.Player, alarm string) *Model {
	m := &Model{cfg: cfg, db: db, snd: snd, alarm: alarm, sty: newStyles(cfg)}
	m.reloadTasks()
	return m
}

func (m *Model) Init() tea.Cmd { return nil }

func dur(t store.Task, ph string) time.Duration {
	switch ph {
	case phShort:
		return time.Duration(t.ShortSecs) * time.Second
	case phLong:
		return time.Duration(t.LongSecs) * time.Second
	}
	return time.Duration(t.WorkSecs) * time.Second
}

func (m *Model) label(ph string) string {
	switch ph {
	case phShort:
		return m.cfg.UI.Labels.ShortBreak
	case phLong:
		return m.cfg.UI.Labels.LongBreak
	}
	return m.cfg.UI.Labels.Work
}

func (m *Model) reloadTasks() {
	m.tasks, _ = m.db.ActiveTasks()
	m.linked = map[int64]bool{}
	if ls, err := m.db.ActiveLinks(); err == nil {
		for _, l := range ls {
			m.linked[l.TaskID] = true
		}
	}
	if m.cursor >= len(m.tasks) {
		m.cursor = len(m.tasks) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m *Model) center(s string) string {
	if m.w > 0 && m.h > 0 {
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, s)
	}
	return s
}

func (m *Model) hint(s string) string { return m.sty.muted.Render(s) }

// trunc shortens s to at most n runes, ending in "…".
func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:max(0, n-1)]) + "…"
}

func (m *Model) selectTask(id int64) {
	for i, t := range m.tasks {
		if t.ID == id {
			m.cursor = i
			return
		}
	}
}

// finishTask marks a task done and, when it is linked to an Obsidian note,
// ticks its checkbox there. The returned text is a status message (may be empty).
func (m *Model) finishTask(id int64) string {
	_ = m.db.FinishTask(id)
	l, ok := m.db.GetLink(id)
	if !ok {
		return ""
	}
	if err := obsidian.Check(l.Path, l.Line, l.Raw); err != nil {
		return "Marked done, but couldn’t tick it in Obsidian: " + err.Error()
	}
	return "Done — checked off in Obsidian"
}

// ---------------------------------------------------------------- update

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case tickMsg:
		return m.onTick(msg)
	case scanDoneMsg:
		return m.onScanDone(msg)
	case filesDoneMsg:
		return m.onFilesDone(msg)
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.shutdown()
			return m, tea.Quit
		}
		switch m.sc {
		case scMenu:
			return m.menuKey(msg)
		case scForm:
			return m.formKey(msg)
		case scTimer:
			return m.timerKey(msg)
		case scHistory:
			return m.historyKey(msg)
		case scPick:
			return m.pickKey(msg)
		}
	}
	if m.sc == scForm && len(m.inputs) > 0 {
		var cmd tea.Cmd
		m.inputs[m.focus], cmd = m.inputs[m.focus].Update(msg)
		return m, cmd
	}
	if m.sc == scPick && m.pk != nil {
		var cmd tea.Cmd
		m.pk.input, cmd = m.pk.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) shutdown() {
	if m.sc == scTimer && m.t != nil {
		m.persist()
	}
	m.snd.Music.Stop()
	m.snd.StopAlarm()
}

// ---------------------------------------------------------------- menu

func (m *Model) menuKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if key != "x" {
		m.confirm = false
	}
	m.msg = ""
	switch key {
	case "q", "esc":
		m.shutdown()
		return m, tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.tasks)-1 {
			m.cursor++
		}
	case "n":
		return m, m.openForm(nil)
	case "t":
		if len(m.tasks) > 0 {
			t := m.tasks[m.cursor]
			return m, m.openForm(&t)
		}
	case "i":
		return m.startImport()
	case "o":
		return m.startExport()
	case "h":
		m.openHistory()
	case "enter":
		if len(m.tasks) > 0 {
			return m, m.openTimer(m.tasks[m.cursor])
		}
	case "x":
		if len(m.tasks) == 0 {
			break
		}
		if !m.confirm {
			m.confirm = true
			m.msg = "Press x again to mark “" + trunc(m.tasks[m.cursor].Name, 40) + "” as done"
			break
		}
		m.confirm = false
		note := m.finishTask(m.tasks[m.cursor].ID)
		m.reloadTasks()
		m.msg = note
	}
	return m, nil
}

func (m *Model) menuView() string {
	var b strings.Builder
	b.WriteString(m.sty.primary.Bold(true).Render("JAPT") + m.sty.muted.Render("  just another pomodoro timer") + "\n\n")
	if len(m.tasks) == 0 {
		b.WriteString(m.sty.muted.Render("No active tasks. Press n to create one.") + "\n")
	}
	for i, t := range m.tasks {
		left := fmt.Sprintf("%02d:%02d", t.Remaining/60, t.Remaining%60)
		info := fmt.Sprintf("%d done · next: %s · %s left", t.WorkDone, m.label(t.Phase), left)
		if m.linked[t.ID] {
			info += " · obsidian"
		}
		name := trunc(t.Name, 50)
		if i == m.cursor {
			b.WriteString(m.sty.primary.Bold(true).Render("▸ "+name) + "  " + m.sty.muted.Render(info) + "\n")
		} else {
			b.WriteString(m.sty.text.Render("  "+name) + "  " + m.sty.muted.Render(info) + "\n")
		}
	}
	b.WriteString("\n")
	if m.msg != "" {
		b.WriteString(m.sty.accent.Render(m.msg) + "\n\n")
	}
	b.WriteString(m.hint("↑/↓ select · enter resume · n new · t edit · h history · x done · q quit"))
	if m.cfg.Obsidian.Vault != "" {
		b.WriteString("\n" + m.hint("i import from Obsidian · o export task to Obsidian"))
	}
	return m.center(m.sty.box.Render(b.String()))
}

// ---------------------------------------------------------------- form

// openForm shows the task form: empty for a new task, prefilled when edit != nil.
func (m *Model) openForm(edit *store.Task) tea.Cmd {
	d := m.cfg.Defaults
	mins := func(secs int) string { return strconv.Itoa(max(1, (secs+30)/60)) }
	var ph, vals []string
	m.editID = 0
	if edit != nil {
		m.editID = edit.ID
		vals = []string{edit.Name, mins(edit.WorkSecs), mins(edit.ShortSecs), mins(edit.LongSecs), strconv.Itoa(edit.Intervals)}
		ph = vals
	} else {
		def, _ := m.db.UniqueName("Task", true)
		ph = []string{def, strconv.Itoa(d.Work), strconv.Itoa(d.ShortBreak), strconv.Itoa(d.LongBreak), strconv.Itoa(d.Intervals)}
	}
	m.inputs = make([]textinput.Model, len(ph))
	for i := range m.inputs {
		ti := textinput.New()
		ti.Prompt = ""
		ti.Placeholder = ph[i]
		ti.CharLimit = 3
		if i == 0 {
			ti.CharLimit = 80
		}
		if vals != nil {
			ti.SetValue(vals[i])
		}
		ti.Width = 24
		if i == 0 {
			ti.Width = 40
		}
		ti.TextStyle = m.sty.text
		ti.PlaceholderStyle = m.sty.muted
		ti.Cursor.Style = m.sty.primary
		m.inputs[i] = ti
	}
	m.focus, m.msg, m.sc = 0, "", scForm
	return m.inputs[0].Focus()
}

func (m *Model) moveFocus(d int) tea.Cmd {
	m.inputs[m.focus].Blur()
	m.focus = (m.focus + d + len(m.inputs)) % len(m.inputs)
	return m.inputs[m.focus].Focus()
}

func (m *Model) formKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.sc, m.msg, m.editID = scMenu, "", 0
		return m, nil
	case "tab", "down":
		return m, m.moveFocus(1)
	case "shift+tab", "up":
		return m, m.moveFocus(-1)
	case "enter":
		if m.focus < len(m.inputs)-1 {
			return m, m.moveFocus(1)
		}
		return m.submitForm()
	}
	var cmd tea.Cmd
	m.inputs[m.focus], cmd = m.inputs[m.focus].Update(k)
	return m, cmd
}

func (m *Model) submitForm() (tea.Model, tea.Cmd) {
	d := m.cfg.Defaults
	defs := []int{d.Work, d.ShortBreak, d.LongBreak, d.Intervals}
	var cur store.Task
	if m.editID != 0 {
		var err error
		if cur, err = m.db.GetTask(m.editID); err != nil {
			m.msg = err.Error()
			return m, nil
		}
		defs = []int{cur.WorkSecs / 60, cur.ShortSecs / 60, cur.LongSecs / 60, cur.Intervals}
	}
	mins := []int{1, 1, 1, 0}
	names := []string{"Focus", "Short break", "Long break", "Intervals"}
	var v [4]int
	for i := 0; i < 4; i++ {
		s := strings.TrimSpace(m.inputs[i+1].Value())
		if s == "" {
			v[i] = defs[i]
			continue
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < mins[i] {
			m.msg = fmt.Sprintf("%s must be a whole number ≥ %d", names[i], mins[i])
			return m, nil
		}
		v[i] = n
	}
	name := strings.TrimSpace(m.inputs[0].Value())
	if m.editID != 0 {
		if name == "" {
			name = cur.Name
		}
		if err := m.db.UpdateTask(cur.ID, name, v[0]*60, v[1]*60, v[2]*60, v[3]); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				m.msg = "A task with that name already exists"
			} else {
				m.msg = err.Error()
			}
			return m, nil
		}
		m.editID = 0
		m.reloadTasks()
		m.selectTask(cur.ID)
		m.sc, m.msg = scMenu, "Saved “"+trunc(name, 40)+"”"
		return m, nil
	}
	isDefault := name == ""
	if isDefault {
		name = "Task"
	}
	name, err := m.db.UniqueName(name, isDefault)
	if err != nil {
		m.msg = err.Error()
		return m, nil
	}
	id, err := m.db.CreateTask(store.Task{Name: name, WorkSecs: v[0] * 60, ShortSecs: v[1] * 60, LongSecs: v[2] * 60, Intervals: v[3]})
	if err != nil {
		m.msg = err.Error()
		return m, nil
	}
	task, err := m.db.GetTask(id)
	if err != nil {
		m.msg = err.Error()
		return m, nil
	}
	return m, m.openTimer(task)
}

func (m *Model) formView() string {
	labels := []string{"Title (optional)", "Focus (min)", "Short break (min)", "Long break (min)", "Short breaks before long"}
	var b strings.Builder
	title := "New task"
	if m.editID != 0 {
		title = "Edit task"
	}
	b.WriteString(m.sty.primary.Bold(true).Render(title) + "\n\n")
	for i, in := range m.inputs {
		l := m.sty.muted
		if i == m.focus {
			l = m.sty.primary
		}
		b.WriteString(l.Render(fmt.Sprintf("%-26s", labels[i])) + in.View() + "\n")
	}
	b.WriteString("\n")
	if m.msg != "" {
		b.WriteString(m.sty.danger.Render(m.msg) + "\n\n")
	}
	if m.editID != 0 {
		b.WriteString(m.hint("enter next / save on last field · tab move · esc cancel\nempty fields keep their current value"))
	} else {
		b.WriteString(m.hint("enter next / start on last field · tab move · esc cancel\nempty fields use the defaults shown"))
	}
	return m.center(m.sty.box.Render(b.String()))
}

// ---------------------------------------------------------------- timer

func (m *Model) tick() tea.Cmd {
	gen := m.gen
	return tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{gen} })
}

func (m *Model) openTimer(task store.Task) tea.Cmd {
	t := &timer{task: task}
	full := dur(task, task.Phase)
	t.reset(full)
	if task.SessionID != 0 {
		if s, err := m.db.GetSession(task.SessionID); err == nil {
			t.total = time.Duration(s.Planned) * time.Second
			t.ext, t.pauses = s.Ext, s.Pauses
			t.sessionID, t.started = s.ID, true
		}
	}
	if task.Remaining > 0 {
		t.remaining = time.Duration(task.Remaining) * time.Second
		if t.remaining > t.total {
			t.total = t.remaining
		}
	}
	m.t, m.sc, m.msg, m.confirm = t, scTimer, "", false
	m.gen++
	return m.tick()
}

func (m *Model) onTick(msg tickMsg) (tea.Model, tea.Cmd) {
	if m.sc != scTimer || msg.gen != m.gen {
		return m, nil
	}
	t := m.t
	if t.running {
		if t.left() <= 0 {
			m.finish("completed")
		} else if time.Since(t.lastSave) > 5*time.Second {
			m.persist()
		}
	}
	return m, m.tick()
}

func (m *Model) persist() {
	t := m.t
	t.lastSave = time.Now()
	left := t.left()
	if left < 0 {
		left = 0
	}
	if t.started {
		_ = m.db.UpdateSession(t.sessionID, int(t.total.Seconds()), t.actualSecs(), t.ext, t.pauses, "interrupted")
	}
	t.task.Remaining = int(math.Ceil(left.Seconds()))
	t.task.SessionID = t.sessionID
	_ = m.db.SaveTaskState(t.task)
}

func (m *Model) start() {
	t := m.t
	if !t.started {
		id, err := m.db.StartSession(t.task.ID, t.task.Phase, int(t.total.Seconds()))
		if err == nil {
			t.sessionID, t.started = id, true
		}
	}
	t.running = true
	t.endAt = time.Now().Add(t.remaining)
	m.snd.StopAlarm() // a looping alarm rings until the next phase is started
	if t.task.Phase == phWork {
		m.snd.Music.Begin()
	} else {
		m.snd.Music.Stop()
	}
	m.persist()
}

func (m *Model) pause() {
	t := m.t
	t.remaining = t.left()
	t.running = false
	t.pauses++
	m.snd.Music.Hold()
	m.persist()
}

func (m *Model) addMinute() {
	t := m.t
	t.total += time.Minute
	if t.running {
		t.endAt = t.endAt.Add(time.Minute)
	} else {
		t.remaining += time.Minute
	}
	t.ext++
	m.persist()
}

// finish closes the current phase and loads the next one (waiting for space unless auto_start).
func (m *Model) finish(outcome string) {
	t := m.t
	m.snd.Music.Stop()
	m.snd.StopAlarm()
	if t.started {
		actual := t.actualSecs()
		if outcome == "completed" {
			actual = int(t.total.Seconds())
		}
		_ = m.db.UpdateSession(t.sessionID, int(t.total.Seconds()), actual, t.ext, t.pauses, outcome)
	}
	prev := m.label(t.task.Phase)
	next := phWork
	if t.task.Phase == phWork {
		t.task.WorkDone++
		if t.task.WorkDone%(t.task.Intervals+1) == 0 {
			next = phLong
		} else {
			next = phShort
		}
	}
	t.task.Phase = next
	t.reset(dur(t.task, next))
	t.task.Remaining = int(t.total.Seconds())
	t.task.SessionID = 0
	_ = m.db.SaveTaskState(t.task)
	if outcome == "completed" {
		if m.cfg.Sound.LoopAlarm && !m.cfg.Defaults.AutoStart {
			m.snd.AlarmLoop(m.alarm) // rings until the user starts the next phase
		} else {
			m.snd.Alarm(m.alarm)
		}
		if m.cfg.Notifications.Enabled {
			notify("JAPT", fmt.Sprintf("%s finished — next: %s", prev, m.label(next)))
		}
	}
	if m.cfg.Defaults.AutoStart {
		m.start()
	}
}

func notify(title, body string) {
	p, err := exec.LookPath("notify-send")
	if err != nil {
		return
	}
	go func() { _ = exec.Command(p, "-a", "JAPT", "-i", "alarm-clock", title, body).Run() }()
}

func (m *Model) leaveTimer() {
	m.snd.Music.Stop()
	m.snd.StopAlarm()
	if m.t != nil {
		m.persist()
	}
	m.reloadTasks()
	m.sc, m.msg, m.confirm = scMenu, "", false
}

func (m *Model) timerKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	if key != "d" {
		m.confirm, m.msg = false, ""
	}
	switch key {
	case " ", "space", "p":
		if m.t.running {
			m.pause()
		} else {
			m.start()
		}
	case "+", "=":
		m.addMinute()
	case "s":
		m.finish("skipped")
	case "[", "]", "a", "m", "l":
		m.musicKey(key)
	case "d":
		if !m.confirm {
			m.confirm, m.msg = true, "Press d again to finish this task for good"
			break
		}
		m.snd.Music.Stop()
		m.snd.StopAlarm()
		if m.t.started {
			_ = m.db.UpdateSession(m.t.sessionID, int(m.t.total.Seconds()), m.t.actualSecs(), m.t.ext, m.t.pauses, "interrupted")
		}
		note := m.finishTask(m.t.task.ID)
		m.reloadTasks()
		m.sc, m.msg, m.confirm = scMenu, note, false
	case "esc", "q":
		m.leaveTimer()
	}
	return m, nil
}

// musicKey handles the playlist keys (only during a focus phase with music).
func (m *Model) musicKey(key string) {
	mu := m.snd.Music
	if m.t.task.Phase != phWork || !mu.Available() {
		return
	}
	switch key {
	case "[":
		mu.Prev()
	case "]":
		mu.Next()
	case "a":
		mu.TogglePause()
	case "m":
		if !mu.ToggleMute() {
			m.msg = "mute needs mpv installed"
		}
	case "l":
		mu.CycleMode()
	}
}

// musicLines is the minimal two-line music display: what's playing, then the keys.
func (m *Model) musicLines() []string {
	st := m.snd.Music.Status()
	if !st.Available {
		return nil
	}
	if st.Err != "" {
		return []string{m.sty.muted.Render("♪ " + st.Err)}
	}
	icon := "♪"
	if st.Paused {
		icon = "⏸"
	}
	name := st.Title
	if st.Artist != "" {
		name += " — " + st.Artist
	}
	line := icon + " " + trunc(name, 48)
	if st.Total > 1 {
		line += fmt.Sprintf("  %d/%d", st.Pos, st.Total)
	}
	var keys []string
	if st.Total > 1 {
		keys = append(keys, "[ prev")
	}
	if st.UserPaused {
		keys = append(keys, "a play")
	} else {
		keys = append(keys, "a pause")
	}
	if st.Total > 1 {
		keys = append(keys, "] next")
	}
	if st.CanMute {
		if st.Muted {
			keys = append(keys, "m unmute")
		} else {
			keys = append(keys, "m mute")
		}
	}
	if st.Total > 1 {
		keys = append(keys, "l mode:"+st.Mode.String())
	}
	return []string{m.sty.muted.Render(line), m.sty.muted.Render(strings.Join(keys, " · "))}
}

func (m *Model) timerView() string {
	t := m.t
	ph := t.task.Phase
	ps := m.sty.phase(ph)
	left := t.left()
	if left < 0 {
		left = 0
	}
	secs := int(math.Ceil(left.Seconds()))
	clock := fmt.Sprintf("%02d:%02d", secs/60, secs%60)
	if m.cfg.UI.Clock == "big" {
		clock = bigClock(clock)
	}

	n := t.task.Intervals + 1
	cyc := t.task.WorkDone % n
	if ph == phLong {
		cyc = n
	}
	var dots []string
	for i := 0; i < n; i++ {
		switch {
		case i < cyc:
			dots = append(dots, m.sty.work.Render("●"))
		case i == cyc && ph == phWork:
			dots = append(dots, m.sty.work.Render("◉"))
		default:
			dots = append(dots, m.sty.muted.Render("○"))
		}
	}

	status := m.sty.accent.Render("▶ RUNNING")
	if !t.running && t.started {
		status = m.sty.accent.Render("⏸ PAUSED")
	} else if !t.running {
		status = m.sty.accent.Render("● READY — press space to start")
		if m.snd.Ringing() {
			status = m.sty.accent.Render("● ALARM — press space to start")
		}
	}

	rows := []string{
		m.sty.text.Bold(true).Render(trunc(t.task.Name, 48)),
		ps.Bold(true).Render(m.label(ph)) + "  " + strings.Join(dots, " "),
		"",
		ps.Bold(true).Render(clock),
	}
	if m.cfg.UI.ProgressBar {
		width := 36
		ratio := 1 - left.Seconds()/math.Max(t.total.Seconds(), 1)
		f := int(math.Round(ratio * float64(width)))
		f = max(0, min(width, f))
		rows = append(rows, "",
			ps.Render(strings.Repeat(m.cfg.UI.BarFilled, f))+m.sty.muted.Render(strings.Repeat(m.cfg.UI.BarEmpty, width-f)))
	}
	rows = append(rows, "", status,
		m.sty.muted.Render(fmt.Sprintf("+1m ×%d · paused ×%d · pomodoros %d", t.ext, t.pauses, t.task.WorkDone)))
	if ph == phWork {
		if ml := m.musicLines(); len(ml) > 0 {
			rows = append(rows, "")
			rows = append(rows, ml...)
		}
	}
	if m.msg != "" {
		rows = append(rows, "", m.sty.danger.Render(m.msg))
	}
	rows = append(rows, "", m.hint("space pause · + add 1 min · s skip · d done · esc menu"))
	body := lipgloss.JoinVertical(lipgloss.Center, rows...)
	return m.center(m.sty.box.Render(body))
}

// ---------------------------------------------------------------- history

func (m *Model) openHistory() {
	m.stats, _ = m.db.History()
	cols := []table.Column{
		{Title: "Task", Width: 18}, {Title: "Status", Width: 7}, {Title: "Pomos", Width: 6},
		{Title: "Focus", Width: 8}, {Title: "Break", Width: 8}, {Title: "Total", Width: 8},
		{Title: "+1m F", Width: 6}, {Title: "+1m B", Width: 6}, {Title: "Pauses", Width: 7},
	}
	var rows []table.Row
	for _, s := range m.stats {
		rows = append(rows, table.Row{
			s.Name, s.Status, strconv.Itoa(s.Pomodoros),
			fmtDur(s.FocusSecs), fmtDur(s.BreakSecs), fmtDur(s.FocusSecs + s.BreakSecs),
			strconv.Itoa(s.FocusExt), strconv.Itoa(s.BreakExt), strconv.Itoa(s.Pauses),
		})
	}
	height := max(3, min(len(rows)+1, 8))
	m.tbl = table.New(table.WithColumns(cols), table.WithRows(rows), table.WithFocused(true), table.WithHeight(height))
	st := table.DefaultStyles()
	st.Header = st.Header.Bold(true).Foreground(m.sty.primary.GetForeground()).
		BorderStyle(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color(m.cfg.Theme.Border)).BorderBottom(true)
	st.Cell = st.Cell.Foreground(m.sty.text.GetForeground())
	st.Selected = lipgloss.NewStyle().Bold(true).Foreground(m.sty.accent.GetForeground())
	m.tbl.SetStyles(st)
	m.loadSessions()
	m.sc = scHistory
}

func (m *Model) loadSessions() {
	m.sessions = nil
	if len(m.stats) == 0 {
		return
	}
	i := m.tbl.Cursor()
	if i >= 0 && i < len(m.stats) {
		m.sessions, _ = m.db.SessionsFor(m.stats[i].ID)
	}
}

func (m *Model) historyKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc", "q", "h":
		m.sc = scMenu
		return m, nil
	}
	var cmd tea.Cmd
	m.tbl, cmd = m.tbl.Update(k)
	m.loadSessions()
	return m, cmd
}

type point struct{ focus, pauses, extF, extB float64 }

func buildPoints(ss []store.Session) []point {
	var pts []point
	for _, s := range ss {
		if s.Type == phWork {
			pts = append(pts, point{focus: float64(s.Actual) / 60, pauses: float64(s.Pauses), extF: float64(s.Ext)})
		} else if len(pts) > 0 {
			pts[len(pts)-1].extB += float64(s.Ext) // break extensions belong to the focus session before them
		}
	}
	return pts
}

func (m *Model) graph() string {
	pts := buildPoints(m.sessions)
	if len(pts) == 0 {
		return m.sty.muted.Render("No focus sessions recorded for this task yet.")
	}
	limit := 40
	if m.w > 0 {
		limit = max(10, min(40, m.w-26))
	}
	if len(pts) > limit {
		pts = pts[len(pts)-limit:]
	}
	n := len(pts)
	focus, pauses, extF, extB, strain := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	for i, p := range pts {
		focus[i], pauses[i], extF[i], extB[i] = p.focus, p.pauses, p.extF, p.extB
		strain[i] = p.pauses + p.extB // interruptions + needing longer breaks
	}
	row := func(label string, v []float64, st lipgloss.Style) string {
		return m.sty.muted.Render(fmt.Sprintf("%-11s", label)) + st.Render(spark(v)) +
			m.sty.muted.Render(fmt.Sprintf("  max %.0f", maxOf(v)))
	}
	lines := []string{
		m.sty.text.Bold(true).Render(fmt.Sprintf("Focus trend · last %d focus sessions", n)),
		row("Focus min", focus, m.sty.work),
		row("Pauses", pauses, m.sty.accent),
		row("+1m focus", extF, m.sty.short),
		row("+1m break", extB, m.sty.long),
		row("Strain", strain, m.sty.danger),
	}
	if n >= 4 {
		avg := func(v []float64) float64 {
			s := 0.0
			for _, x := range v {
				s += x
			}
			return s / float64(len(v))
		}
		a, b := avg(strain[:n/2]), avg(strain[n/2:])
		trend := m.sty.muted.Render("→ strain steady")
		switch {
		case b > a+0.5:
			trend = m.sty.danger.Render("↑ strain rising — consider longer breaks")
		case b < a-0.5:
			trend = m.sty.short.Render("↓ strain easing")
		}
		lines = append(lines, trend)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) historyView() string {
	var f, br int
	for _, s := range m.stats {
		f += s.FocusSecs
		br += s.BreakSecs
	}
	var b strings.Builder
	b.WriteString(m.sty.primary.Bold(true).Render("History") + "\n")
	b.WriteString(m.sty.text.Render(fmt.Sprintf("Focus %s · Break %s · Total %s", fmtDur(f), fmtDur(br), fmtDur(f+br))) + "\n\n")
	if len(m.stats) == 0 {
		b.WriteString(m.sty.muted.Render("Nothing here yet."))
	} else {
		b.WriteString(m.tbl.View() + "\n\n" + m.graph())
	}
	b.WriteString("\n\n" + m.hint("↑/↓ select task · esc back"))
	return lipgloss.NewStyle().Padding(1, 2).Render(b.String())
}

// ---------------------------------------------------------------- view

func (m *Model) View() string {
	switch m.sc {
	case scForm:
		return m.formView()
	case scTimer:
		return m.timerView()
	case scHistory:
		return m.historyView()
	case scPick:
		if m.pk != nil {
			return m.pickView()
		}
	}
	return m.menuView()
}
