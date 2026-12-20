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

func TestImportSingleThenSetTimesThenDoneTicksVault(t *testing.T) {
	e := newEnv(t)
	e.press("i")
	if e.m.sc != scPick || len(e.m.pk.all) != 3 {
		t.Fatalf("picker: sc=%v items=%d msg=%q", e.m.sc, len(e.m.pk.all), e.m.msg)
	}
	e.typ("report acme") // every word must match; wikilink is flattened to "Acme"
	if len(e.m.pk.shown) != 1 {
		t.Fatalf("filter: %d shown", len(e.m.pk.shown))
	}
	if v := e.m.View(); !strings.Contains(v, "Write quarterly report for Acme") {
		t.Fatalf("view missing task:\n%s", v)
	}
	e.press("enter")
	if e.m.sc != scForm || e.m.editID == 0 {
		t.Fatalf("a single import should open the edit form, sc=%v", e.m.sc)
	}
	if got := e.m.inputs[0].Value(); got != "Write quarterly report for Acme" {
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
	// already imported tasks are hidden next time
	e.press("i")
	if len(e.m.pk.all) != 2 {
		t.Fatalf("imported task should be hidden, have %d", len(e.m.pk.all))
	}
	e.press("esc")
	if e.m.sc != scMenu {
		t.Fatal("esc should close picker")
	}
	// finishing the task ticks the box
	e.press("x", "x")
	if !strings.Contains(e.read("inbox.md"), "- [x] Write quarterly report for [[Acme Corp|Acme]]") {
		t.Fatalf("vault not ticked:\n%s", e.read("inbox.md"))
	}
	if !strings.Contains(e.m.msg, "Obsidian") {
		t.Fatalf("msg %q", e.m.msg)
	}
	if len(e.m.tasks) != 0 {
		t.Fatalf("task should be gone from active list: %v", e.names())
	}
}

func TestBulkImportAllAndSetTimesLater(t *testing.T) {
	e := newEnv(t)
	e.press("i", "ctrl+a")
	if len(e.m.pk.sel) != 3 {
		t.Fatalf("ctrl+a selected %d", len(e.m.pk.sel))
	}
	e.press("enter")
	if e.m.sc != scMenu || len(e.m.tasks) != 3 || !strings.Contains(e.m.msg, "Imported 3") {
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

func TestExportThenDoneTicksTheNewLine(t *testing.T) {
	e := newEnv(t)
	e.feed(key("n"))
	e.typ("Plan the offsite")
	for i := 0; i < 5; i++ {
		e.feed(key("enter"))
	}
	if e.m.sc != scTimer {
		t.Fatalf("new task should open the timer, sc=%v", e.m.sc)
	}
	e.feed(key("esc")) // back to menu
	e.press("o")
	if e.m.sc != scPick || e.m.pk.kind != pickExport {
		t.Fatalf("export picker: sc=%v msg=%q", e.m.sc, e.m.msg)
	}
	e.typ("inbox")
	e.press("enter")
	if e.m.sc != scMenu || !strings.Contains(e.m.msg, "Added to inbox.md") {
		t.Fatalf("msg=%q", e.m.msg)
	}
	want := "# Inbox\n- [ ] Write quarterly report for [[Acme Corp|Acme]]\n- [x] Already done\n- [ ] Email Sam ^blk1\n- [ ] Plan the offsite\n"
	if e.read("inbox.md") != want {
		t.Fatalf("appended wrong:\n%s", e.read("inbox.md"))
	}
	// exporting twice is refused
	e.press("o")
	if e.m.sc != scMenu || !strings.Contains(e.m.msg, "already linked") {
		t.Fatalf("msg=%q", e.m.msg)
	}
	// the exported task is not offered for import again
	e.press("i")
	for _, it := range e.m.pk.all {
		if strings.Contains(it.label, "Plan the offsite") {
			t.Fatal("exported task offered for import")
		}
	}
	e.press("esc")
	e.press("x", "x")
	if !strings.Contains(e.read("inbox.md"), "- [x] Plan the offsite\n") {
		t.Fatalf("not ticked:\n%s", e.read("inbox.md"))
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
	for _, want := range []string{"♪ one  1/3", "[ prev", "a pause", "] next", "l mode:next"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q in:\n%s", want, v)
		}
	}
	e.feed(key("]"))
	e.feed(key("l"))
	e.feed(key("a"))
	v = e.m.View()
	for _, want := range []string{"⏸ two  2/3", "a play", "l mode:loop"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q in:\n%s", want, v)
		}
	}
	// breaks hide the music display
	e.m.t.task.Phase = phShort
	if strings.Contains(e.m.View(), "♪") || strings.Contains(e.m.View(), "⏸ two") {
		t.Fatal("music line must be hidden during breaks")
	}
}
