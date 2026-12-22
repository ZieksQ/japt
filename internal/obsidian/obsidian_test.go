package obsidian

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, rel, body string) string {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func vault(t *testing.T) string {
	d := t.TempDir()
	write(t, d, "inbox.md", "# Inbox\n- [ ] write report\n- [x] done thing\n  - [ ] nested [[Project X|px]] task ^abc123\n* [ ] star item\n1. [ ] numbered\n- [ ]\n- [ ] \n-[ ] nospace\n")
	write(t, d, "sub dir/Weird: name.md", "text\n- [ ] colon file\n")
	write(t, d, ".obsidian/hidden.md", "- [ ] should be skipped\n")
	write(t, d, ".trash/old.md", "- [ ] trashed\n")
	write(t, d, "notes.txt", "- [ ] not markdown\n")
	return d
}

func raws(items []Item) string {
	var r []string
	for _, i := range items {
		r = append(r, i.Raw)
	}
	return strings.Join(r, "|")
}

func TestScanGrepAndWalkAgree(t *testing.T) {
	d := vault(t)
	g, err := scanGrep(d)
	if err != nil {
		t.Skip("grep unavailable:", err)
	}
	w, err := scanWalk(d)
	if err != nil {
		t.Fatal(err)
	}
	all, err := Scan(d)
	if err != nil {
		t.Fatal(err)
	}
	want := "write report|nested [[Project X|px]] task ^abc123|star item|numbered|colon file"
	if got := raws(all); got != want {
		t.Fatalf("Scan\n got %q\nwant %q", got, want)
	}
	if len(g) != 5 || len(w) != 5 {
		t.Fatalf("grep=%d walk=%d", len(g), len(w))
	}
	for _, it := range all {
		if it.Line < 1 || it.Path == "" {
			t.Fatalf("bad item %+v", it)
		}
	}
}

func TestScanHiddenParentOfVault(t *testing.T) {
	// the vault itself lives under a dot-folder: must still be scanned
	d := filepath.Join(t.TempDir(), ".config", "vault")
	write(t, d, "a.md", "- [ ] hello\n")
	items, err := Scan(d)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%v err=%v", items, err)
	}
}

func TestNames(t *testing.T) {
	cases := map[string]string{
		"nested [[Project X|px]] task ^abc123": "nested px task",
		"see [site](https://x.y) now":          "see site now",
		"[[Plain]]":                            "Plain",
		"  spaced   out ":                      "spaced out",
	}
	for in, want := range cases {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q)=%q want %q", in, got, want)
		}
	}
	if n := []rune(CleanName(strings.Repeat("x", 200))); len(n) != 80 {
		t.Errorf("len=%d", len(n))
	}
}

func TestCheckByLineAndAfterShift(t *testing.T) {
	d := t.TempDir()
	p := write(t, d, "a.md", "one\n- [ ] alpha\n- [ ] beta\n")
	if err := Check(p, 3, "beta"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "one\n- [ ] alpha\n- [x] beta\n" {
		t.Fatalf("%q", b)
	}
	// lines shift: two lines inserted above alpha
	os.WriteFile(p, []byte("x\ny\none\n- [ ] alpha\n- [x] beta\n"), 0o644)
	if err := Check(p, 2, "alpha"); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	if string(b) != "x\ny\none\n- [x] alpha\n- [x] beta\n" {
		t.Fatalf("%q", b)
	}
}

func TestCheckAlreadyDoneMissingAndDuplicates(t *testing.T) {
	d := t.TempDir()
	p := write(t, d, "a.md", "- [x] ticked\n- [ ] dup\n- [ ] dup\n")
	if err := Check(p, 1, "ticked"); err != nil {
		t.Fatalf("already ticked should be ok: %v", err)
	}
	if err := Check(p, 3, "dup"); err != nil { // remembered line wins
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "- [x] ticked\n- [ ] dup\n- [x] dup\n" {
		t.Fatalf("%q", b)
	}
	if err := Check(p, 1, "gone"); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestCheckKeepsCRLFAndTrailingSpace(t *testing.T) {
	d := t.TempDir()
	p := write(t, d, "a.md", "- [ ] win task  \r\n- [ ] other\r\n")
	if err := Check(p, 1, "win task"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "- [x] win task  \r\n- [ ] other\r\n" {
		t.Fatalf("%q", b)
	}
}

func TestCheckIndentedAndNumbered(t *testing.T) {
	d := t.TempDir()
	p := write(t, d, "a.md", "  - [ ] nested\n2. [ ] num\n")
	if err := Check(p, 1, "nested"); err != nil {
		t.Fatal(err)
	}
	if err := Check(p, 2, "num"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != "  - [x] nested\n2. [x] num\n" {
		t.Fatalf("%q", b)
	}
}

func TestAppendNewlineHandlingAndLineNumber(t *testing.T) {
	d := t.TempDir()
	write(t, d, "a.md", "first\nsecond") // no trailing newline
	it, err := Append(d, "a.md", "my  task\nname")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(it.Path)
	if string(b) != "first\nsecond\n- [ ] my task name\n" || it.Line != 3 || it.Raw != "my task name" {
		t.Fatalf("%q %+v", b, it)
	}
	// round trip: Check finds what Append wrote
	if err := Check(it.Path, it.Line, it.Raw); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(it.Path)
	if !strings.HasSuffix(string(b), "- [x] my task name\n") {
		t.Fatalf("%q", b)
	}
	// empty file
	write(t, d, "e.md", "")
	it, err = Append(d, "e.md", "x")
	if err != nil || it.Line != 1 {
		t.Fatalf("%+v %v", it, err)
	}
	// CRLF file
	write(t, d, "w.md", "a\r\n")
	it, _ = Append(d, "w.md", "y")
	b, _ = os.ReadFile(it.Path)
	if string(b) != "a\r\n- [ ] y\r\n" || it.Line != 2 {
		t.Fatalf("%q %+v", b, it)
	}
}

func TestAppendRejectsOutsideVault(t *testing.T) {
	d := t.TempDir()
	if _, err := Append(d, "../evil.md", "x"); err == nil {
		t.Fatal("expected error")
	}
}

func TestNoteImportExportAndStatusSync(t *testing.T) {
	d := t.TempDir()
	write(t, d, "alpha.md", "# Alpha\n- [ ] one\n- [x] two\n")
	write(t, d, ".obsidian/hidden.md", "- [ ] hidden\n")

	notes, err := ScanNotes(d)
	if err != nil || len(notes) != 1 {
		t.Fatalf("notes = %+v, %v", notes, err)
	}
	if notes[0].Title != "alpha" || notes[0].Open != 1 || notes[0].Done != 1 {
		t.Fatalf("note = %+v", notes[0])
	}

	cbs, err := ReadCheckboxes(notes[0].Path)
	if err != nil || len(cbs) != 2 || cbs[0].Done || !cbs[1].Done {
		t.Fatalf("cbs = %+v, %v", cbs, err)
	}

	// CreateNote with frontmatter status and checkboxes (no # title header)
	p, err := CreateNote(d, "My Task.md", "active", []Checkbox{
		{Text: "todo 1", Done: false},
		{Text: "todo 2", Done: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	s := string(data)
	if !strings.Contains(s, "status: active") || strings.Contains(s, "# My Task") ||
		!strings.Contains(s, "- [ ] todo 1") || !strings.Contains(s, "- [x] todo 2") {
		t.Fatalf("created note:\n%s", s)
	}

	// SyncNoteCheckboxes updates checkboxes while keeping frontmatter
	if err := SyncNoteCheckboxes(p, []Checkbox{{Text: "todo 1", Done: true}}); err != nil {
		t.Fatal(err)
	}
	if err := SetFrontmatterMeta(p, NoteMeta{
		Status: "done", FocusTime: "25m", BreakTime: "5m", TotalTime: "30m",
		Pomodoros: 1, Pauses: 2, FocusExtensions: 1, BreakExtensions: 0, UncheckedTodos: 0,
	}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(p)
	s = string(data)
	for _, want := range []string{"status: done", "focus_time: 25m", "break_time: 5m", "total_time: 30m", "pomodoros: 1", "pauses: 2", "focus_extensions: 1", "unchecked_todos: 0", "- [x] todo 1"} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in synced note:\n%s", want, s)
		}
	}
	if strings.Contains(s, "todo 2") {
		t.Fatalf("todo 2 should have been removed:\n%s", s)
	}
}

func TestFilesSkipsHiddenAndNonMD(t *testing.T) {
	d := vault(t)
	f, err := Files(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(f) != 2 {
		t.Fatalf("%v", f)
	}
}

func TestSymlinkedNoteKeepsLink(t *testing.T) {
	d := t.TempDir()
	real := write(t, d, "real/a.md", "- [ ] linked\n")
	link := filepath.Join(d, "link.md")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if err := Check(link, 1, "linked"); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink was replaced")
	}
	b, _ := os.ReadFile(real)
	if string(b) != "- [x] linked\n" {
		t.Fatalf("%q", b)
	}
}
