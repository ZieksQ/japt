// Package config loads ~/.config/japt/config.toml (plus an optional colors file).
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type Defaults struct {
	Work       int  `toml:"work"`
	ShortBreak int  `toml:"short_break"`
	LongBreak  int  `toml:"long_break"`
	Intervals  int  `toml:"intervals"`
	AutoStart  bool `toml:"auto_start"`
}

type Sound struct {
	Enabled   bool   `toml:"enabled"`
	Dir       string `toml:"dir"`        // folder with alarm.* (and music.*)
	Alarm     string `toml:"alarm"`      // file
	Music     string `toml:"music"`      // file = loop it, folder = playlist
	MusicMode string `toml:"music_mode"` // next | loop | random
	LoopAlarm bool   `toml:"loop_alarm"` // ring until the next phase is started
}

type Obsidian struct {
	Vault        string `toml:"vault"`
	ExportPrompt bool   `toml:"export_prompt"` // prompt for filename on export (false = create <Task>.md directly)
}

// Activity is the focused-window tracker (off by default).
type Activity struct {
	Enabled     bool              `toml:"enabled"`
	Backend     string            `toml:"backend"`      // auto | niri | hyprland | sway | i3
	TrackBreaks bool              `toml:"track_breaks"` // also record during breaks
	MinSecs     int               `toml:"min_secs"`     // drop focus blips shorter than this
	Ignore      []string          `toml:"ignore"`       // apps that are never recorded
	Names       map[string]string `toml:"names"`        // app id -> display name
}

// History controls the history screen.
type History struct {
	Tab         string `toml:"tab"`          // all | tasks
	Range       string `toml:"range"`        // today | 7d | month | all
	TopApps     int    `toml:"top_apps"`     // apps listed before "+N more"
	TodoDisplay string `toml:"todo_display"` // unchecked | ratio
}

type Notifications struct {
	Enabled bool `toml:"enabled"`
}

type Labels struct {
	Work       string `toml:"work"`
	ShortBreak string `toml:"short_break"`
	LongBreak  string `toml:"long_break"`
}

type UI struct {
	Clock        string `toml:"clock"` // "big" | "plain"
	ProgressBar  bool   `toml:"progress_bar"`
	BarFilled    string `toml:"bar_filled"`
	BarEmpty     string `toml:"bar_empty"`
	Border       string `toml:"border"` // rounded | normal | thick | double | hidden
	ShowCommands bool   `toml:"show_commands"`
	Labels       Labels `toml:"labels"`
}

type Theme struct {
	File       string `toml:"file"`
	Primary    string `toml:"primary"`
	Work       string `toml:"work"`
	ShortBreak string `toml:"short_break"`
	LongBreak  string `toml:"long_break"`
	Text       string `toml:"text"`
	Muted      string `toml:"muted"`
	Border     string `toml:"border"`
	Accent     string `toml:"accent"`
	Danger     string `toml:"danger"`
}

type Config struct {
	Defaults      Defaults      `toml:"defaults"`
	Sound         Sound         `toml:"sound"`
	Notifications Notifications `toml:"notifications"`
	Obsidian      Obsidian      `toml:"obsidian"`
	Activity      Activity      `toml:"activity"`
	History       History       `toml:"history"`
	UI            UI            `toml:"ui"`
	Theme         Theme         `toml:"theme"`
}

func Default() Config {
	return Config{
		Defaults:      Defaults{Work: 25, ShortBreak: 5, LongBreak: 15, Intervals: 3},
		Sound:         Sound{Enabled: true, MusicMode: "next"},
		Notifications: Notifications{Enabled: true},
		Obsidian:      Obsidian{ExportPrompt: true},
		Activity:      Activity{Backend: "auto", MinSecs: 3},
		History:       History{Tab: "all", Range: "today", TopApps: 5, TodoDisplay: "unchecked"},
		UI: UI{
			Clock: "big", ProgressBar: true, BarFilled: "█", BarEmpty: "░", Border: "rounded", ShowCommands: true,
			Labels: Labels{Work: "FOCUS", ShortBreak: "SHORT BREAK", LongBreak: "LONG BREAK"},
		},
		Theme: Theme{
			Primary: "#89b4fa", Work: "#f38ba8", ShortBreak: "#a6e3a1", LongBreak: "#89dceb",
			Text: "#cdd6f4", Muted: "#6c7086", Border: "#45475a", Accent: "#f9e2af", Danger: "#eba0ac",
		},
	}
}

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func xdg(env string, fallback ...string) string {
	if x := os.Getenv(env); x != "" {
		return filepath.Join(x, "japt")
	}
	return filepath.Join(append([]string{home()}, append(fallback, "japt")...)...)
}

func ConfigDir() string { return xdg("XDG_CONFIG_HOME", ".config") }
func DataDir() string   { return xdg("XDG_DATA_HOME", ".local", "share") }
func CacheDir() string  { return xdg("XDG_CACHE_HOME", ".cache") }
func Path() string      { return filepath.Join(ConfigDir(), "config.toml") }
func DBPath() string    { return filepath.Join(DataDir(), "japt.db") }

func expand(p string) string {
	if p == "~" {
		return home()
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home(), p[2:])
	}
	return p
}

// Expand resolves a leading "~" in a user-supplied path.
func Expand(p string) string { return expand(p) }

// Load never fails hard: on error it returns defaults plus the error.
func Load() (Config, error) {
	c := Default()
	if _, err := os.Stat(Path()); err == nil {
		if _, err := toml.DecodeFile(Path(), &c); err != nil {
			return Default(), fmt.Errorf("%s: %w", Path(), err)
		}
	}
	if c.Theme.File != "" {
		f := expand(c.Theme.File)
		if !filepath.IsAbs(f) {
			f = filepath.Join(ConfigDir(), f)
		}
		if _, err := os.Stat(f); err == nil {
			file := c.Theme.File
			if _, err := toml.DecodeFile(f, &c.Theme); err != nil {
				return c, fmt.Errorf("%s: %w", f, err)
			}
			c.Theme.File = file
		}
	}
	c.normalize()
	return c, nil
}

func (c *Config) normalize() {
	d := Default()
	atLeast := func(v *int, min, fallback int) {
		if *v < min {
			*v = fallback
		}
	}
	atLeast(&c.Defaults.Work, 1, d.Defaults.Work)
	atLeast(&c.Defaults.ShortBreak, 1, d.Defaults.ShortBreak)
	atLeast(&c.Defaults.LongBreak, 1, d.Defaults.LongBreak)
	atLeast(&c.Defaults.Intervals, 0, d.Defaults.Intervals)
	if c.UI.Clock != "plain" {
		c.UI.Clock = "big"
	}
	if c.UI.BarFilled == "" {
		c.UI.BarFilled = d.UI.BarFilled
	}
	if c.UI.BarEmpty == "" {
		c.UI.BarEmpty = d.UI.BarEmpty
	}
	c.Sound.Alarm = expand(c.Sound.Alarm)
	c.Sound.Music = expand(c.Sound.Music)
	c.Sound.Dir = expand(c.Sound.Dir)
	switch strings.ToLower(strings.TrimSpace(c.Sound.MusicMode)) {
	case "loop", "random":
		c.Sound.MusicMode = strings.ToLower(strings.TrimSpace(c.Sound.MusicMode))
	default:
		c.Sound.MusicMode = "next"
	}
	c.Obsidian.Vault = expand(c.Obsidian.Vault)

	c.Activity.Backend = strings.ToLower(strings.TrimSpace(c.Activity.Backend))
	switch c.Activity.Backend {
	case "niri", "hyprland", "sway", "i3":
	default:
		c.Activity.Backend = "auto"
	}
	atLeast(&c.Activity.MinSecs, 0, d.Activity.MinSecs)
	atLeast(&c.History.TopApps, 1, d.History.TopApps)
	c.History.Tab = strings.ToLower(strings.TrimSpace(c.History.Tab))
	if c.History.Tab != "tasks" {
		c.History.Tab = "all"
	}
	c.History.Range = strings.ToLower(strings.TrimSpace(c.History.Range))
	switch c.History.Range {
	case "7d", "month", "all":
	case "week", "7":
		c.History.Range = "7d"
	default:
		c.History.Range = "today"
	}
	c.History.TodoDisplay = strings.ToLower(strings.TrimSpace(c.History.TodoDisplay))
	if c.History.TodoDisplay != "ratio" {
		c.History.TodoDisplay = "unchecked"
	}
}

// InitFiles writes example config.toml and colors.toml if they don't exist.
func InitFiles() ([]string, error) {
	if err := os.MkdirAll(ConfigDir(), 0o755); err != nil {
		return nil, err
	}
	var written []string
	for name, body := range map[string]string{"config.toml": DefaultConfig, "colors.toml": DefaultColors} {
		p := filepath.Join(ConfigDir(), name)
		if _, err := os.Stat(p); err == nil {
			continue
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return written, err
		}
		written = append(written, p)
	}
	return written, nil
}

const DefaultConfig = `# JAPT configuration. Every key is optional; delete what you don't need.

[defaults]
work = 25          # minutes
short_break = 5
long_break = 15
intervals = 3      # short breaks before a long break
auto_start = false # start the next phase automatically

[sound]
enabled = true
dir = ""           # folder holding alarm.* and music.*  (or: japt sound-dir <dir>)
alarm = ""         # path to a sound file; empty = dir/alarm.* or built-in chime
music = ""         # focus music. A file loops; a folder is a playlist  (or: japt music <path>)
                   # empty = dir/music.* (file) or dir/music/ (playlist) or none
music_mode = "next" # playlist order: "next" (in order) | "loop" (repeat track) | "random"
loop_alarm = false # true = alarm rings until you start the next focus/break

[obsidian]
vault = ""         # your Obsidian vault folder  (or: japt obsidian --vault-dir <dir>)
export_prompt = true # prompt for filename on export (false = create <Task>.md directly)

[activity]
# Track which app has focus while a timer runs, and show it in the history.
# Needs a window manager with IPC: niri, Hyprland, sway or i3. Event driven, no polling.
enabled = false    # (or: japt activity on)
backend = "auto"   # "auto" picks whichever IPC is reachable | niri | hyprland | sway | i3
track_breaks = false # also record during short/long breaks
min_secs = 3       # ignore focus lasting less than this (alt-tab passing through); 0 = keep all
ignore = []        # app ids never recorded, e.g. ["foot", "org.keepassxc.KeePassXC"]

[activity.names]   # optional pretty names for the history (case-insensitive)
# "org.mozilla.firefox" = "Firefox"

[history]
tab = "all"        # tab shown first: "all" | "tasks"
range = "today"    # range of the "all" tab: "today" | "7d" | "month" | "all"
top_apps = 5       # apps listed per app list before "+N more"
todo_display = "unchecked" # tasks table todo column: "unchecked" | "ratio"

[notifications]
enabled = true     # desktop notification via notify-send

[ui]
clock = "big"      # "big" | "plain"
progress_bar = true
bar_filled = "█"
bar_empty = "░"
border = "rounded" # rounded | normal | thick | double | hidden
show_commands = true # show bottom keybinding hints (toggle in-app with c or /)

[ui.labels]
work = "FOCUS"
short_break = "SHORT BREAK"
long_break = "LONG BREAK"

[theme]
# Load colors from another file (relative to this directory, or absolute).
# Handy for matugen / pywal: generate colors.toml and JAPT picks it up.
# Colors set in that file override the ones below.
file = "colors.toml"
primary = "#89b4fa"
work = "#f38ba8"
short_break = "#a6e3a1"
long_break = "#89dceb"
text = "#cdd6f4"
muted = "#6c7086"
border = "#45475a"
accent = "#f9e2af"
danger = "#eba0ac"
`

const DefaultColors = `# Flat color file read by JAPT (see [theme] file = "colors.toml").
# Uncomment/replace to override the theme in config.toml.
# primary = "#89b4fa"
# work = "#f38ba8"
# short_break = "#a6e3a1"
# long_break = "#89dceb"
# text = "#cdd6f4"
# muted = "#6c7086"
# border = "#45475a"
# accent = "#f9e2af"
# danger = "#eba0ac"
`
