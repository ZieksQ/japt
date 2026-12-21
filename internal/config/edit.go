package config

import (
	"os"
	"regexp"
	"strconv"
	"strings"
)

// SetKey sets `key = "value"` inside [section] of config.toml, creating the
// file (from the commented example), the section or the key when missing. Comments and the rest of the file
// are left alone, so hand-written configs survive CLI edits.
func SetKey(section, key, value string) error {
	if err := os.MkdirAll(ConfigDir(), 0o755); err != nil {
		return err
	}
	src := DefaultConfig // no file yet: start from the commented example
	if data, err := os.ReadFile(Path()); err == nil {
		src = string(data)
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(Path(), []byte(setKey(src, section, key, value)), 0o644)
}

// SetBool sets `key = true|false` inside [section], like SetKey.
func SetBool(section, key string, value bool) error {
	if err := os.MkdirAll(ConfigDir(), 0o755); err != nil {
		return err
	}
	src := DefaultConfig
	if data, err := os.ReadFile(Path()); err == nil {
		src = string(data)
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(Path(), []byte(setLiteral(src, section, key, strconv.FormatBool(value))), 0o644)
}

func setKey(src, section, key, value string) string {
	return setLiteral(src, section, key, strconv.Quote(value))
}

// setLiteral is setKey with the value already written as TOML.
func setLiteral(src, section, key, q string) string {
	eol := "\n"
	if strings.Contains(src, "\r\n") {
		eol = "\r\n"
	}
	header := "[" + section + "]"
	keyRe := regexp.MustCompile(`^(\s*` + regexp.QuoteMeta(key) + `\s*=\s*)("(?:[^"\\]|\\.)*"|'[^']*'|[^#\r\n]*?)(\s*(?:#.*)?)$`)

	lines := strings.Split(src, "\n")
	inSection, headerIdx := false, -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			if j := strings.Index(t, "#"); j >= 0 {
				t = strings.TrimSpace(t[:j])
			}
			inSection = t == header
			if inSection && headerIdx < 0 {
				headerIdx = i
			}
			continue
		}
		if inSection {
			if m := keyRe.FindStringSubmatch(l); m != nil {
				lines[i] = m[1] + q + m[3]
				return strings.Join(lines, "\n")
			}
		}
	}
	if headerIdx >= 0 {
		ins := key + " = " + q
		if strings.HasSuffix(lines[headerIdx], "\r") {
			ins += "\r"
		}
		lines = append(lines[:headerIdx+1], append([]string{ins}, lines[headerIdx+1:]...)...)
		return strings.Join(lines, "\n")
	}
	out := src
	if out != "" {
		if !strings.HasSuffix(out, "\n") {
			out += eol
		}
		out += eol
	}
	return out + header + eol + key + " = " + q + eol
}
