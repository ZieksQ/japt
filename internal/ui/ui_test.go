package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"japt/internal/config"
	"japt/internal/sound"
	"japt/internal/store"
)

type env struct {
	t     *testing.T
	m     *Model
	vault string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	vault := filepath.Join(dir, "vault")
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(vault, "Projects"), 0o755))
	must(os.MkdirAll(filepath.Join(vault, ".obsidian"), 0o755))
	must(os.WriteFile(filepath.Join(vault, "inbox.md"),
		[]byte("# Inbox\n- [ ] Write quarterly report for [[Acme Corp|Acme]]\n- [x] Already done\n- [ ] Email Sam ^blk1\n"), 0o644))
	must(os.WriteFile(filepath.Join(vault, "Projects", "japt.md"),
		[]byte("- [ ] Review playlist feature\n"), 0o644))
	must(os.WriteFile(filepath.Join(vault, ".obsidian", "x.md"), []byte("- [ ] hidden\n"), 0o644))

	db, err := store.Open(filepath.Join(dir, "japt.db"))
	must(err)
	t.Cleanup(func() { db.Close() })
	cfg := config.Default()
	cfg.Obsidian.Vault = vault
	m := New(cfg, db, sound.New(filepath.Join(dir, "cache"), false), "")
	m.w, m.h = 100, 40
	return &env{t: t, m: m, vault: vault}
}

func (e *env) feed(msg tea.Msg) tea.Cmd {
	_, cmd := e.m.Update(msg)
	return cmd
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "ctrl+a":
		return tea.KeyMsg{Type: tea.KeyCtrlA}
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// press sends keys; for the obsidian keys it also runs the async command and feeds its result.
func (e *env) press(keys ...string) {
	for _, k := range keys {
		cmd := e.feed(key(k))
		if (k == "i" || k == "o") && e.m.sc == scMenu && cmd != nil {
			if msg := cmd(); msg != nil {
				e.feed(msg)
			}
		}
	}
}

func (e *env) typ(s string) {
	for _, r := range s {
		e.feed(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

func (e *env) names() []string {
	var n []string
	for _, t := range e.m.tasks {
		n = append(n, t.Name)
	}
	return n
}

func (e *env) read(rel string) string {
	b, err := os.ReadFile(filepath.Join(e.vault, rel))
	if err != nil {
		e.t.Fatal(err)
	}
	return string(b)
}

func TestImportSingleNoteThenSetTimesThenDoneUpdatesStatus(t *testing.T) {
	e := newEnv(t)
	e.press("i")
	if e.m.sc != scPick || len(e.m.pk.all) != 2 {
		t.Fatalf("picker: sc=%v items=%d msg=%q", e.m.sc, len(e.m.pk.all), e.m.msg)
	}
	e.typ("inbox")
	if len(e.m.pk.shown) != 1 {
		t.Fatalf("filter: %d shown", len(e.m.pk.shown))
	}
	e.press("enter")
	if e.m.sc != scForm || e.m.editID == 0 {
		t.Fatalf("a single import should open the edit form, sc=%v", e.m.sc)
	}
	if got := e.m.inputs[0].Value(); got != "inbox" {
		t.Fatalf("title prefill %q", got)
	}
	// set focus time to 40, leave the rest, enter x5 to save
	e.press("tab")
	e.feed(key("backspace"))
	e.feed(key("backspace"))
	e.typ("40")
	e.press("enter", "enter", "enter", "enter")
	if e.m.sc != scMenu {
		t.Fatalf("not saved, sc=%v msg=%q", e.m.sc, e.m.msg)
	}
	task := e.m.tasks[e.m.cursor]
	if task.WorkSecs != 40*60 || task.Remaining != 40*60 || task.ShortSecs != 5*60 {
		t.Fatalf("times not applied: %+v", task)
	}
	if !e.m.linked[task.ID] {
		t.Fatal("task should be linked")
	}
	todos, err := e.m.db.TodosFor(task.ID)
	if err != nil || len(todos) != 3 {
		t.Fatalf("expected 3 imported todos, got %+v (%v)", todos, err)
	}
	if todos[0].Done || !todos[1].Done || todos[2].Done {
		t.Fatalf("unexpected todo states: %+v", todos)
	}

	// already imported note is hidden next time
	e.press("i")
	if len(e.m.pk.all) != 1 {
		t.Fatalf("imported note should be hidden, have %d", len(e.m.pk.all))
	}
	e.press("esc")
	if e.m.sc != scMenu {
		t.Fatal("esc should close picker")
	}
	// finishing a task with unchecked todos prompts first, then updates Obsidian status
	e.press("x")
	if !e.m.confirm || !strings.Contains(e.m.msg, "unchecked") {
		t.Fatalf("expected unchecked warning, confirm=%v msg=%q", e.m.confirm, e.m.msg)
	}
	e.press("y")
	if !strings.Contains(e.read("inbox.md"), "status: done") {
		t.Fatalf("vault status not updated:\n%s", e.read("inbox.md"))
	}
	// unchecked checkboxes stay unchecked
	if !strings.Contains(e.read("inbox.md"), "- [ ] Write quarterly report for [[Acme Corp|Acme]]") {
		t.Fatalf("unchecked todo should remain unchecked:\n%s", e.read("inbox.md"))
	}
	if len(e.m.tasks) != 0 {
		t.Fatalf("task should be gone from active list: %v", e.names())
	}
}

func TestBulkImportAllAndSetTimesLater(t *testing.T) {
	e := newEnv(t)
	e.press("i", "ctrl+a")
	if len(e.m.pk.sel) != 2 {
		t.Fatalf("ctrl+a selected %d", len(e.m.pk.sel))
	}
	e.press("enter")
	if e.m.sc != scMenu || len(e.m.tasks) != 2 || !strings.Contains(e.m.msg, "Imported 2") {
		t.Fatalf("sc=%v tasks=%v msg=%q", e.m.sc, e.names(), e.m.msg)
	}
	for _, tk := range e.m.tasks {
		if tk.WorkSecs != 25*60 {
			t.Fatalf("defaults expected: %+v", tk)
		}
	}
	// edit one: t opens prefilled form; change its title and short break
	e.press("t")
	if e.m.sc != scForm || e.m.inputs[1].Value() != "25" {
		t.Fatalf("edit form: sc=%v %q", e.m.sc, e.m.inputs[1].Value())
	}
	id := e.m.editID
	e.typ(" v2")
	e.press("tab", "tab")
	e.feed(key("backspace"))
	e.typ("9")
	e.press("enter", "enter", "enter")
	got, _ := e.m.db.GetTask(id)
	if e.m.sc != scMenu || !strings.HasSuffix(got.Name, " v2") || got.ShortSecs != 9*60 {
		t.Fatalf("edit not saved sc=%v msg=%q %+v", e.m.sc, e.m.msg, got)
	}
}

func TestEditRejectsDuplicateName(t *testing.T) {
	e := newEnv(t)
	e.press("i", "ctrl+a", "enter")
	first := e.m.tasks[0].Name
	e.m.cursor = 1
	e.press("t")
	for range e.m.inputs[0].Value() {
		e.feed(key("backspace"))
	}
	e.typ(strings.ToUpper(first)) // names are unique, case-insensitively
	for i := 0; i < 5; i++ {
		e.press("enter")
	}
	if e.m.sc != scForm || !strings.Contains(e.m.msg, "already exists") {
		t.Fatalf("sc=%v msg=%q", e.m.sc, e.m.msg)
	}
}

func TestExportCreatesNewNoteWithTodosAndStatus(t *testing.T) {
	e := newEnv(t)
	e.feed(key("n"))
	e.typ("Plan the offsite")
	for i := 0; i < 5; i++ {
		e.feed(key("enter"))
	}
	if e.m.sc != scTimer {
		t.Fatalf("new task should open the timer, sc=%v", e.m.sc)
	}
	// add 2 todos and check 1 while timer is running
	e.feed(key(" "))
	if !e.m.t.running {
		t.Fatal("timer should be running")
	}
	e.feed(key("t"))
	if !e.m.todoOpen || !e.m.t.running {
		t.Fatalf("todo should open without pausing timer: open=%v running=%v", e.m.todoOpen, e.m.t.running)
	}
	e.feed(key("a"))
	e.typ("Book venue")
	e.feed(key("enter"))
	e.feed(key("a"))
	e.typ("Send invites")
	e.feed(key("enter"))
	e.feed(key(" ")) // check Send invites
	e.feed(key("t")) // close todo overlay
	if e.m.todoOpen || !e.m.t.running {
		t.Fatalf("todo should close without pausing: open=%v running=%v", e.m.todoOpen, e.m.t.running)
	}

	e.feed(key("esc")) // back to menu
	e.press("o")
	if !e.m.exportPrompt {
		t.Fatalf("expected export filename prompt, msg=%q", e.m.msg)
	}
	e.press("enter")
	if e.m.sc != scMenu || !strings.Contains(e.m.msg, "Exported to Plan the offsite.md") {
		t.Fatalf("msg=%q", e.m.msg)
	}
	content := e.read("Plan the offsite.md")
	if !strings.Contains(content, "status: active") || strings.Contains(content, "# Plan the offsite") ||
		!strings.Contains(content, "- [ ] Book venue") || !strings.Contains(content, "- [x] Send invites") {
		t.Fatalf("exported note wrong:\n%s", content)
	}
	// exporting twice is refused
	e.press("o")
	if e.m.sc != scMenu || !strings.Contains(e.m.msg, "already linked") {
		t.Fatalf("msg=%q", e.m.msg)
	}
	// finishing with 1 unchecked todo prompts, then updates status: done + stats metadata
	e.press("x")
	if !e.m.confirm || !strings.Contains(e.m.msg, "1 todo(s) unchecked") {
		t.Fatalf("expected unchecked warning, msg=%q", e.m.msg)
	}
	e.press("x")
	doneNote := e.read("Plan the offsite.md")
	for _, want := range []string{"status: done", "focus_time:", "break_time:", "total_time:", "pomodoros: 0", "unchecked_todos: 1"} {
		if !strings.Contains(doneNote, want) {
			t.Fatalf("missing %q in finished note:\n%s", want, doneNote)
		}
	}
}

func TestTodoCRUDAndHistoryLeftColumn(t *testing.T) {
	e := newEnv(t)
	e.feed(key("n"))
	e.typ("Build feature")
	for i := 0; i < 5; i++ {
		e.feed(key("enter"))
	}
	e.feed(key("t"))
	e.feed(key("a"))
	e.typ("Write code")
	e.feed(key("enter"))
	e.feed(key("a"))
	e.typ("Write tests")
	e.feed(key("enter"))
	// edit second todo
	e.feed(key("e"))
	e.typ(" v2")
	e.feed(key("enter"))
	// delete second todo
	e.feed(key("d"))
	if len(e.m.todos) != 1 || e.m.todos[0].Title != "Write code" {
		t.Fatalf("todos = %+v", e.m.todos)
	}
	e.feed(key("t"))
	// try finishing with unchecked todo
	e.feed(key("d"))
	if !e.m.confirm || !strings.Contains(e.m.msg, "1 todo(s) unchecked") {
		t.Fatalf("expected warning, msg=%q", e.m.msg)
	}
	e.feed(key("y"))
	if e.m.sc != scMenu {
		t.Fatalf("expected menu after confirm, sc=%v", e.m.sc)
	}
	// check history Tasks tab shows Left column
	e.feed(key("h"))
	e.feed(key("tab"))
	v := e.m.View()
	if !strings.Contains(v, "Left") {
		t.Fatalf("history missing Left column:\n%s", v)
	}
}

func TestDoneStillWorksWhenNoteWasDeleted(t *testing.T) {
	e := newEnv(t)
	e.press("i", "enter") // single import -> form
	e.press("esc")        // leave the form; the task exists
	if len(e.m.tasks) != 1 {
		t.Fatalf("%v", e.names())
	}
	os.Remove(filepath.Join(e.vault, "inbox.md"))
	os.Remove(filepath.Join(e.vault, "Projects", "japt.md"))
	e.press("x", "x")
	if len(e.m.tasks) != 0 || !strings.Contains(e.m.msg, "Marked done, but") {
		t.Fatalf("tasks=%v msg=%q", e.names(), e.m.msg)
	}
}

func TestNoVaultMessage(t *testing.T) {
	e := newEnv(t)
	e.m.cfg.Obsidian.Vault = ""
	e.press("i")
	if e.m.sc != scMenu || !strings.Contains(e.m.msg, "japt obsidian --vault-dir") {
		t.Fatalf("msg=%q", e.m.msg)
	}
	if strings.Contains(e.m.View(), "import from Obsidian") {
		t.Fatal("obsidian hint should be hidden without a vault")
	}
}

func fakePlayer(t *testing.T) {
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "pw-play"), []byte("#!/bin/sh\nexec sleep 0.3\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func timerEnv(t *testing.T, loop, auto bool) *env {
	fakePlayer(t)
	e := newEnv(t)
	e.m.cfg.Sound.LoopAlarm = loop
	e.m.cfg.Defaults.AutoStart = auto
	e.m.cfg.Notifications.Enabled = false
	e.m.snd = sound.New(t.TempDir(), true)
	id, _ := e.m.db.CreateTask(store.Task{Name: "T", WorkSecs: 60, ShortSecs: 60, LongSecs: 60, Intervals: 3})
	task, _ := e.m.db.GetTask(id)
	e.m.openTimer(task)
	return e
}

func TestLoopAlarmRingsUntilNextPhaseStarts(t *testing.T) {
	e := timerEnv(t, true, false)
	e.feed(key("space")) // start focus
	e.m.t.endAt = time.Now().Add(-time.Second)
	e.feed(tickMsg{e.m.gen}) // focus completes
	if !e.m.snd.Ringing() || e.m.t.task.Phase != phShort || e.m.t.running {
		t.Fatalf("ringing=%v phase=%v running=%v", e.m.snd.Ringing(), e.m.t.task.Phase, e.m.t.running)
	}
	if v := e.m.View(); !strings.Contains(v, "ALARM") {
		t.Fatalf("status line should mention the alarm:\n%s", v)
	}
	e.feed(key("+")) // adding a minute is not "starting": still ringing
	if !e.m.snd.Ringing() {
		t.Fatal("alarm stopped too early")
	}
	e.feed(key("space")) // start the break
	if e.m.snd.Ringing() || !e.m.t.running {
		t.Fatalf("starting the break must silence the alarm: ringing=%v running=%v", e.m.snd.Ringing(), e.m.t.running)
	}
}

func TestLoopAlarmStopsOnLeaveAndSkip(t *testing.T) {
	for _, k := range []string{"esc", "s"} {
		e := timerEnv(t, true, false)
		e.feed(key("space"))
		e.m.t.endAt = time.Now().Add(-time.Second)
		e.feed(tickMsg{e.m.gen})
		if !e.m.snd.Ringing() {
			t.Fatal("should ring")
		}
		e.feed(key(k))
		if e.m.snd.Ringing() {
			t.Fatalf("%q must silence the alarm", k)
		}
	}
}

func TestAlarmOnceByDefaultAndWithAutoStart(t *testing.T) {
	for _, c := range []struct{ loop, auto bool }{{false, false}, {true, true}} {
		e := timerEnv(t, c.loop, c.auto)
		e.feed(key("space"))
		e.m.t.endAt = time.Now().Add(-time.Second)
		e.feed(tickMsg{e.m.gen})
		if e.m.snd.Ringing() {
			t.Fatalf("loop=%v auto=%v: should not loop", c.loop, c.auto)
		}
		if c.auto && !e.m.t.running {
			t.Fatal("auto_start should have started the break")
		}
	}
}

func TestTimerShowsMusicLinesOnlyInFocusAndKeysAreSafeWithoutMusic(t *testing.T) {
	e := timerEnv(t, false, false)
	for _, k := range []string{"[", "]", "a", "m", "l"} { // no music configured: must not panic or change state
		e.feed(key(k))
	}
	if strings.Contains(e.m.View(), "♪") {
		t.Fatal("no music line without music")
	}
	d := t.TempDir()
	var tracks []string
	for _, n := range []string{"one.wav", "two.wav", "three.wav"} {
		p := filepath.Join(d, n)
		os.WriteFile(p, []byte("x"), 0o644)
		tracks = append(tracks, p)
	}
	e.m.snd.Music.Set(tracks, sound.ModeNext)
	v := e.m.View()
	if !strings.Contains(v, "♪ one  1/3") {
		t.Fatalf("missing music line in:\n%s", v)
	}
	e.feed(key("]"))
	e.feed(key("l"))
	e.feed(key("a"))
	v = e.m.View()
	if !strings.Contains(v, "⏸ two  2/3") {
		t.Fatalf("missing paused music line in:\n%s", v)
	}
	// music keys appear in / commands during focus
	e.feed(key("/"))
	hv := e.m.View()
	for _, want := range []string{"Commands · Pomodoro Timer", "[ / ]", "cycle playlist mode"} {
		if !strings.Contains(hv, want) {
			t.Fatalf("missing %q in commands:\n%s", want, hv)
		}
	}
	e.feed(key("/"))
	// breaks hide the music display
	e.m.t.task.Phase = phShort
	if strings.Contains(e.m.View(), "♪") || strings.Contains(e.m.View(), "⏸ two") {
		t.Fatal("music line must be hidden during breaks")
	}
}

func TestSlashCommandsAndShowCommandsToggle(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	e := newEnv(t)
	if !strings.Contains(e.m.View(), "/ cmds") {
		t.Fatalf("expected menu hints by default:\n%s", e.m.View())
	}
	// / opens Menu commands
	e.feed(key("/"))
	if !e.m.helpOpen || !strings.Contains(e.m.View(), "Commands · Menu") {
		t.Fatalf("expected Menu commands overlay:\n%s", e.m.View())
	}
	// c toggles hints off and persists to config.toml
	e.feed(key("c"))
	if e.m.cfg.UI.ShowCommands {
		t.Fatal("ShowCommands should be false")
	}
	if !strings.Contains(e.m.View(), "(hidden)") {
		t.Fatalf("expected (hidden) in commands view:\n%s", e.m.View())
	}
	e.feed(key("esc"))
	if strings.Contains(e.m.View(), "/ cmds") {
		t.Fatalf("menu hints should be hidden:\n%s", e.m.View())
	}
	loaded, err := config.Load()
	if err != nil || loaded.UI.ShowCommands {
		t.Fatalf("persisted ShowCommands = %v, err = %v", loaded.UI.ShowCommands, err)
	}
	// c directly on menu toggles hints back on
	e.feed(key("c"))
	if !e.m.cfg.UI.ShowCommands || !strings.Contains(e.m.View(), "/ cmds") {
		t.Fatalf("expected hints restored:\n%s", e.m.View())
	}
}
