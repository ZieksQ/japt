// Package obsidian reads open checkbox tasks from a vault of markdown files,
// appends new ones, and ticks them off again. It only ever touches single lines.
package obsidian

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Item is one open `- [ ] text` line.
type Item struct {
	Path string // absolute path of the note
	Line int    // 1-based line number when it was read
	Raw  string // the text after the checkbox, exactly as in the file (trimmed)
}

var (
	// groups: 1 = everything up to and including "[", 2 = "]" + spaces, 3 = task text
	openRe   = regexp.MustCompile(`^(\s*(?:[-*+]|\d+[.)])\s+\[) (\]\s+)(\S.*?)\s*$`)
	closedRe = regexp.MustCompile(`^(\s*(?:[-*+]|\d+[.)])\s+\[)[xX](\]\s+)(\S.*?)\s*$`)

	wikiRe    = regexp.MustCompile(`\[\[(?:[^\]|]*\|)?([^\]]*)\]\]`)
	mdLinkRe  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	blockIDRe = regexp.MustCompile(`\s+\^[A-Za-z0-9-]+$`)
	spacesRe  = regexp.MustCompile(`\s+`)
)

// ErrNotFound means the task line is no longer in the file.
var ErrNotFound = errors.New("task line not found in the note (was it edited?)")

// Name is the task text made readable: links flattened, block ids dropped,
// at most 80 characters.
func (i Item) Name() string { return CleanName(i.Raw) }

// CleanName turns raw markdown task text into a short plain title.
func CleanName(raw string) string {
	s := blockIDRe.ReplaceAllString(raw, "")
	s = wikiRe.ReplaceAllString(s, "$1")
	s = mdLinkRe.ReplaceAllString(s, "$1")
	s = strings.TrimSpace(spacesRe.ReplaceAllString(s, " "))
	if s == "" {
		s = strings.TrimSpace(raw)
	}
	if r := []rune(s); len(r) > 80 {
		s = string(r[:79]) + "…"
	}
	return s
}

// Rel is the note path relative to the vault, for display.
func (i Item) Rel(vault string) string {
	if r, err := filepath.Rel(vault, i.Path); err == nil {
		return r
	}
	return i.Path
}

func skipDir(name string) bool { return strings.HasPrefix(name, ".") }

// hiddenPath reports whether path sits inside a dot-folder of the vault.
func hiddenPath(vault, path string) bool {
	rel, err := filepath.Rel(vault, path)
	if err != nil {
		return false
	}
	for _, part := range strings.Split(filepath.Dir(rel), string(filepath.Separator)) {
		if part != "." && skipDir(part) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- scanning

// Scan lists every open task in the vault's .md files. It uses grep when it is
// installed (fast on big vaults) and a built-in walker otherwise.
func Scan(vault string) ([]Item, error) {
	if st, err := os.Stat(vault); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", vault)
	}
	vault, _ = filepath.Abs(vault)
	items, err := scanGrep(vault)
	if err != nil {
		items, err = scanWalk(vault)
	}
	if err != nil {
		return nil, err
	}
	sort.SliceStable(items, func(a, b int) bool {
		if items[a].Path != items[b].Path {
			return items[a].Path < items[b].Path
		}
		return items[a].Line < items[b].Line
	})
	return items, nil
}

const grepPattern = `^[[:space:]]*([-*+]|[0-9]+[.)])[[:space:]]+\[ \][[:space:]]+[^[:space:]]`

func scanGrep(vault string) ([]Item, error) {
	bin, err := exec.LookPath("grep")
	if err != nil {
		return nil, err
	}
	// --null puts a NUL after the file name, so odd paths parse safely.
	out, err := exec.Command(bin, "-rnHI", "--null", "-E",
		"--include=*.md", "--exclude-dir=.obsidian", "--exclude-dir=.git", "--exclude-dir=.trash",
		grepPattern, vault).Output()
	if err != nil {
		var ee *exec.ExitError
		switch {
		case errors.As(err, &ee) && ee.ExitCode() == 1:
			return nil, nil // no matches
		case errors.As(err, &ee) && ee.ExitCode() == 2 && len(out) > 0:
			// some file was unreadable; keep what we got
		default:
			return nil, err
		}
	}
	var items []Item
	for _, ln := range bytes.Split(out, []byte("\n")) {
		z := bytes.IndexByte(ln, 0)
		if z < 0 {
			continue
		}
		rest := ln[z+1:]
		c := bytes.IndexByte(rest, ':')
		if c < 0 {
			continue
		}
		n, err := strconv.Atoi(string(rest[:c]))
		if err != nil {
			continue
		}
		path := string(ln[:z])
		if hiddenPath(vault, path) {
			continue
		}
		if m := openRe.FindStringSubmatch(string(rest[c+1:])); m != nil {
			items = append(items, Item{Path: path, Line: n, Raw: m[3]})
		}
	}
	return items, nil
}

func scanWalk(vault string) ([]Item, error) {
	var items []Item
	err := filepath.WalkDir(vault, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if p != vault && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".md") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		for i, l := range strings.Split(string(data), "\n") {
			if m := openRe.FindStringSubmatch(l); m != nil {
				items = append(items, Item{Path: p, Line: i + 1, Raw: m[3]})
			}
		}
		return nil
	})
	return items, err
}

// Files lists the vault's notes (paths relative to the vault), newest first.
func Files(vault string) ([]string, error) {
	if st, err := os.Stat(vault); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", vault)
	}
	type f struct {
		rel string
		mod time.Time
	}
	var fs_ []f
	err := filepath.WalkDir(vault, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if p != vault && skipDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".md") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(vault, p)
		fs_ = append(fs_, f{rel, info.ModTime()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(fs_, func(a, b int) bool { return fs_[a].mod.After(fs_[b].mod) })
	out := make([]string, len(fs_))
	for i, x := range fs_ {
		out[i] = x.rel
	}
	return out, nil
}

// ---------------------------------------------------------------- writing

// Append adds `- [ ] text` as a new last line of the note rel (relative to the
// vault) and returns where it went.
func Append(vault, rel, text string) (Item, error) {
	text = strings.TrimSpace(spacesRe.ReplaceAllString(text, " "))
	if text == "" {
		return Item{}, errors.New("empty task text")
	}
	vault, _ = filepath.Abs(vault)
	path := filepath.Join(vault, rel)
	if r, err := filepath.Rel(vault, path); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return Item{}, errors.New("note is outside the vault")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Item{}, err
	}
	eol := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		eol = "\r\n"
	}
	buf := append([]byte(nil), data...)
	if len(buf) > 0 && buf[len(buf)-1] != '\n' {
		buf = append(buf, eol...)
	}
	line := bytes.Count(buf, []byte("\n")) + 1
	buf = append(buf, []byte("- [ ] "+text+eol)...)
	if err := writeFile(path, buf); err != nil {
		return Item{}, err
	}
	return Item{Path: path, Line: line, Raw: text}, nil
}

// Check turns `- [ ] raw` into `- [x] raw`. It tries the remembered line first,
// then searches the file, so edits above the task don't break the link. A task
// that is already ticked counts as success.
func Check(path string, line int, raw string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	matches := func(re *regexp.Regexp, i int) []int {
		m := re.FindStringSubmatchIndex(lines[i])
		if m == nil || lines[i][m[6]:m[7]] != raw {
			return nil
		}
		return m
	}
	tick := func(i int, m []int) error {
		l := lines[i]
		lines[i] = l[:m[3]] + "x" + l[m[3]+1:] // m[3] = end of group 1 = the space inside [ ]
		return writeFile(path, []byte(strings.Join(lines, "\n")))
	}
	if i := line - 1; i >= 0 && i < len(lines) {
		if m := matches(openRe, i); m != nil {
			return tick(i, m)
		}
	}
	for i := range lines {
		if m := matches(openRe, i); m != nil {
			return tick(i, m)
		}
	}
	for i := range lines {
		if matches(closedRe, i) != nil {
			return nil
		}
	}
	return ErrNotFound
}

// writeFile replaces path atomically (keeping mode, following symlinks).
func writeFile(path string, data []byte) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".japt-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
