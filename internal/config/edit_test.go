package config

import (
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestSetKeyReplaceKeepsComment(t *testing.T) {
	src := "[sound]\nenabled = true\nmusic = \"\"   # my note\nalarm = \"\"\n\n[ui]\nclock = \"big\"\n"
	out := setKey(src, "sound", "music", "/home/u/Music")
	want := "music = \"/home/u/Music\"   # my note"
	if !strings.Contains(out, want) {
		t.Fatalf("missing %q in:\n%s", want, out)
	}
	var c Config
	if _, err := toml.Decode(out, &c); err != nil || c.Sound.Music != "/home/u/Music" {
		t.Fatalf("decode: %v %q", err, c.Sound.Music)
	}
}

func TestSetKeyInsertsIntoExistingSection(t *testing.T) {
	src := "[sound]\nenabled = true\n[ui]\nclock = \"big\"\n"
	out := setKey(src, "sound", "dir", `C:\Music`)
	var c Config
	if _, err := toml.Decode(out, &c); err != nil || c.Sound.Dir != `C:\Music` || !c.Sound.Enabled || c.UI.Clock != "big" {
		t.Fatalf("bad result %v %+v\n%s", err, c.Sound, out)
	}
}

func TestSetKeyKeyInOtherSectionUntouched(t *testing.T) {
	src := "[ui]\nmusic = \"x\"\n[sound]\nenabled = true\n"
	out := setKey(src, "sound", "music", "/m")
	if !strings.Contains(out, "[ui]\nmusic = \"x\"") {
		t.Fatalf("touched wrong section:\n%s", out)
	}
	var c Config
	if _, err := toml.Decode(out, &c); err != nil || c.Sound.Music != "/m" {
		t.Fatalf("%v %q", err, c.Sound.Music)
	}
}

func TestSetKeyCreatesSectionAndEmptyFile(t *testing.T) {
	for _, src := range []string{"", "[ui]\nclock = \"big\"", "[ui]\nclock = \"big\"\n"} {
		out := setKey(src, "obsidian", "vault", "/v")
		var c Config
		if _, err := toml.Decode(out, &c); err != nil || c.Obsidian.Vault != "/v" {
			t.Fatalf("src %q: %v %q\n%s", src, err, c.Obsidian.Vault, out)
		}
	}
}

func TestSetKeyCRLFAndReset(t *testing.T) {
	src := "[sound]\r\nmusic = \"/a\"\r\n"
	out := setKey(src, "sound", "music", "")
	if !strings.Contains(out, "music = \"\"\r\n") {
		t.Fatalf("%q", out)
	}
	var c Config
	if _, err := toml.Decode(out, &c); err != nil || c.Sound.Music != "" {
		t.Fatalf("%v", err)
	}
}

func TestDefaultConfigParses(t *testing.T) {
	var c Config
	if _, err := toml.Decode(DefaultConfig, &c); err != nil {
		t.Fatal(err)
	}
	if c.Sound.MusicMode != "next" || c.Sound.LoopAlarm {
		t.Fatalf("%+v", c.Sound)
	}
	// and the CLI edit works on the shipped default file
	out := setKey(DefaultConfig, "sound", "dir", "/s")
	out = setKey(out, "obsidian", "vault", "/v")
	var d Config
	if _, err := toml.Decode(out, &d); err != nil || d.Sound.Dir != "/s" || d.Obsidian.Vault != "/v" {
		t.Fatalf("%v %+v %+v", err, d.Sound, d.Obsidian)
	}
}
