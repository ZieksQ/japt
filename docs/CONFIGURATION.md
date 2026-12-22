# JAPT configuration

JAPT works with zero configuration. Everything below is optional.

| What | Where |
|---|---|
| Config | `~/.config/japt/config.toml` (respects `$XDG_CONFIG_HOME`) |
| Colors (optional) | `~/.config/japt/colors.toml` |
| Database (tasks, history, Obsidian links) | `~/.local/share/japt/japt.db` (respects `$XDG_DATA_HOME`) |
| Cache (built-in chime) | `~/.cache/japt/` |

Generate commented examples with:

```sh
japt init-config
```

Config is read at startup. Restart JAPT after editing. The `japt music`, `japt sound-dir` and `japt obsidian` commands edit `config.toml` in place (creating it from the commented example if it doesn't exist) and keep your comments. A broken config prints a warning and falls back to defaults.

## `[defaults]`

Pre-filled values for the new-task form. You can still override them per task.

| Key | Default | Meaning |
|---|---|---|
| `work` | 25 | focus minutes |
| `short_break` | 5 | short break minutes |
| `long_break` | 15 | long break minutes |
| `intervals` | 3 | short breaks before a long break |
| `auto_start` | false | start the next phase without pressing space |

Cycle with `intervals = 3`: Focus, Short, Focus, Short, Focus, Short, Focus, **Long**, then it loops back to Focus/Short again until you press `d` (done).

## `[sound]`

```toml
[sound]
enabled = true
dir = "~/Music/japt"        # folder with alarm.* (and music.*)
alarm = "~/Music/bell.ogg"  # plays when a phase ends
music = "~/Music/lofi"      # a FILE loops, a FOLDER is a playlist
music_mode = "next"         # playlist order: next | loop | random
loop_alarm = false          # true = alarm rings until you start the next phase
```

Priority for each sound: config path, then the **sound directory**, then the built-in chime (alarm only).

### Focus music: single file or playlist

`music` decides what plays during focus:

- **a file** loops forever, like before;
- **a folder** is a playlist: every audio file inside it (sub-folders too, hidden ones skipped, sorted by name; `wav, ogg, flac, mp3, opus, m4a, aac`).

Set it by hand or with `japt music ~/Music/lofi` (writes the key for you, comments in the file are kept). If `music` is empty JAPT falls back to `dir/music.<ext>` (loops) or a `dir/music/` folder (playlist).

Music plays only while a focus phase is **running**. Pausing the timer pauses the music at the same spot; breaks, skipping and leaving the timer stop it.

`music_mode` is the starting order, and you can cycle it in the timer with `l`:

| Mode | Behaviour |
|---|---|
| `next` | play in order, wrap around at the end |
| `loop` | repeat the current track (`[` / `]` still move on) |
| `random` | pick a random other track each time |

A single file always loops.

### Music display and keys (timer screen, focus only)

Just two dim text lines under the timer, so the clock stays the focus:

```
♪ Track title — Artist  3/12
[ prev · a pause · ] next · m mute · l mode:next
```

| Key | Action |
|---|---|
| `[` / `]` | previous / next track |
| `a` | pause / play the music (a timer pause also pauses it; this is separate) |
| `m` | mute / unmute (needs `mpv`) |
| `l` | cycle mode: loop → random → next |

Controls work before you start the timer too (pick a track, mute, ...), and apply when focus starts. The line shows the file name until the tags are read (mpv only). `⏸` replaces `♪` while paused. The playlist/mode keys are hidden for a single file.

### Looping alarm

`loop_alarm = true` makes the end-of-phase alarm repeat until you **start** the next focus / short / long break with `space`. It also stops when you skip (`s`), leave the timer (`esc`) or finish the task (`d`). Adding a minute (`+`) does not silence it. With `auto_start = true` the next phase starts immediately, so the alarm plays once.

### Sound directory

```sh
japt sound-dir ~/Music/japt     # writes dir = "..." into config.toml
japt sound-dir                  # show it
japt sound-dir --reset          # forget it
```

JAPT looks for `alarm.*` and `music.*` (or a `music/` folder) inside it. A directory saved by an older version in the database is still honoured until you set `dir`.

### Players

Install **`mpv`** for the full feature set: pause, mute, instant track switching, and title/artist tags. Without it JAPT uses the first of `pw-play`, `paplay`, `ffplay`, `afplay`, `aplay` it finds: next/previous/loop/random/pause still work (pause freezes the player process on Linux/macOS), but there is no mute and no tags. mp3/m4a/opus need `mpv` or `ffplay` (`sudo dnf install mpv`).

The built-in chime is original and dedicated to the public domain (CC0). Free CC0 sources for your own sounds: BigSoundBank, OpenGameArt, Freesound (filter by CC0).

## `[obsidian]`

```toml
[obsidian]
vault = "~/Documents/MyVault"
export_prompt = true # prompt for filename on export (false = create <Task>.md directly)
```

or `japt obsidian --vault-dir ~/Documents/MyVault` (shows how many open tasks it found). `japt obsidian` prints the current vault, `japt obsidian --reset` clears it.

With a vault set, the menu gets three Obsidian actions:

| Key | Action |
|---|---|
| `i` | **Import**: lists every open `- [ ]` task in the vault; type to filter (all words must match), `tab` marks several, `ctrl+a` marks all shown, `enter` imports |
| `o` | **Export** the selected task: pick a note, and it is appended to the end as a new `- [ ] task` line |
| `t` | edit the selected task (title and times), see below |

- Search uses `grep` when installed (fast on big vaults) and a built-in scanner otherwise. Hidden folders (`.obsidian`, `.trash`, `.git`) and checked tasks are skipped. `-`, `*`, `+` and `1.` lists, indented sub-tasks included.
- Imported tasks get your `[defaults]` times and a clean title (`[[links]]` flattened, `^block-ids` dropped). Importing **one** task opens its edit form right away so you can set the times before starting; importing several creates them all and you set each with `t`. Tasks that are already imported are not offered again.
- When a linked task is marked done (`d` twice in the timer, `x` twice in the menu), JAPT ticks `- [ ]` → `- [x]` in the note. It remembers the line but re-finds the task by its text if the note changed. If the text is gone it says so; the task is still marked done in JAPT.
- Exported tasks are linked the same way, so finishing them ticks the line JAPT added.
- JAPT only rewrites that single line (or appends one), keeps line endings and symlinks, and replaces the file atomically.

## `[activity]`: focused apps

Records which application has focus while the timer runs, so History can show where your time went. **Off by default.**

```toml
[activity]
enabled = false      # or: japt activity on | off
backend = "auto"     # auto | niri | hyprland | sway | i3
track_breaks = false # also record during short/long breaks
min_secs = 3         # ignore focus shorter than this; 0 = keep everything
ignore = ["foot"]    # apps that are never recorded (case-insensitive)

[activity.names]     # optional display names, applied in History
"org.mozilla.firefox" = "Firefox"
```

How it works:

```
Compositor -> WM IPC -> focus changed -> JAPT -> database
```

- When a focus phase **starts** (or resumes after a pause) JAPT looks at what IPC is available right then and uses it. `auto` tries niri, Hyprland, sway, then i3 and takes the first whose socket really answers, so a stale `$SWAYSOCK` is skipped. Set `backend` to force one.
- It is **event driven**: the compositor tells JAPT when the focus changes. Nothing is polled. Every change closes the previous app's interval and opens the next one, so each row in the database is an exact span of time.
- Recording runs only while the timer is **running**. Pausing, finishing a phase, leaving the timer or quitting closes the open interval. Breaks are skipped unless `track_breaks = true`.
- The timer screen shows a dim line such as `⌖ niri · firefox`. If no supported IPC is found it says so and the timer works as usual.
- `min_secs` drops flicks of focus (alt-tabbing past a window). Dropped time is not given to another app.
- Only the app id / class is stored, never window titles.
- An interval is saved every few seconds while the timer runs, so a crash loses almost nothing.

| Window manager | IPC used | Found through |
|---|---|---|
| niri | event stream | `$NIRI_SOCKET` |
| Hyprland | `.socket2.sock` events | `$HYPRLAND_INSTANCE_SIGNATURE` |
| sway | i3-compatible IPC | `$SWAYSOCK` |
| i3 | i3 IPC | `$I3SOCK`, else `i3 --get-socketpath` |

`japt activity` prints whether tracking is on and which IPC it would use right now.

## `[history]`

```toml
[history]
tab = "all"       # tab shown first: "all" | "tasks"
range = "today"   # range of the All tab: "today" | "7d" | "month" | "all"
top_apps = 5      # apps listed before "+N more"
todo_display = "unchecked" # tasks table todo column: "unchecked" | "ratio"
```

## `[notifications]`

```toml
[notifications]
enabled = true   # uses notify-send (libnotify)
```

## `[ui]`

| Key | Values | Default |
|---|---|---|
| `clock` | `"big"`, `"plain"` | `"big"` |
| `progress_bar` | true/false | true |
| `bar_filled`, `bar_empty` | any single character | `█`, `░` |
| `border` | `rounded`, `normal`, `thick`, `double`, `hidden` | `rounded` |

Rename phases:

```toml
[ui.labels]
work = "DEEP WORK"
short_break = "BREATHE"
long_break = "WALK"
```

## `[theme]` and custom colors

Colors are hex strings (`"#rrggbb"`) or ANSI numbers (`"5"`).

| Key | Used for |
|---|---|
| `primary` | titles, selection |
| `work`, `short_break`, `long_break` | the three phases |
| `text`, `muted` | normal and secondary text |
| `border` | box borders |
| `accent` | status line, highlights |
| `danger` | errors, strain graph |

You can set colors directly in `[theme]`, or point to a separate file:

```toml
[theme]
file = "colors.toml"   # relative to ~/.config/japt, or absolute
```

`colors.toml` is flat, and its values override `[theme]`:

```toml
primary = "#89b4fa"
work = "#f38ba8"
```

### matugen

Let matugen write the colors file. Template, e.g. `~/.config/matugen/templates/japt.toml`:

```toml
primary = "{{colors.primary.default.hex}}"
work = "{{colors.tertiary.default.hex}}"
short_break = "{{colors.secondary.default.hex}}"
long_break = "{{colors.primary_fixed_dim.default.hex}}"
text = "{{colors.on_surface.default.hex}}"
muted = "{{colors.outline.default.hex}}"
border = "{{colors.outline_variant.default.hex}}"
accent = "{{colors.tertiary.default.hex}}"
danger = "{{colors.error.default.hex}}"
```

In `~/.config/matugen/config.toml`:

```toml
[templates.japt]
input_path = "~/.config/matugen/templates/japt.toml"
output_path = "~/.config/japt/colors.toml"
```

Placeholder names differ slightly between matugen versions; check `matugen --help` and its docs if one fails. The same approach works for pywal or any tool that can write a flat TOML file.

## History

Press `h` in the menu. `tab` switches between two views.

**All** covers every task. `←` / `→` switch the range: today, 7 days, this month, all time. It shows focus, break and pomodoros, how many days you worked, and averages:

- *per day* is total focus divided by every calendar day in the range (idle days count);
- *per active day* only counts days with focus;
- *per week* appears for ranges of 7+ days and *per month* for 28+ days, as the rate over the range.

Below that is a focus-per-day sparkline and the **Focused apps** list for the range: time, share and a bar, top `top_apps` and a "+N more" line.

**Tasks** is the per-task table with the graphs below. The **Focused apps** list under it follows the selected task (all time).

### Graphs

Per task, JAPT shows sparklines for the last 40 focus sessions:

- **Focus min**: how long you actually focused
- **Pauses** and **+1m focus**: interruptions and needing extra time
- **+1m break**: extra rest you asked for after that session
- **Strain** = pauses + break extensions. A rising trend suggests burnout.

## Keys

| Screen | Keys |
|---|---|
| Menu | `↑/↓` select, `enter` resume, `n` new, `t` edit, `i` import from Obsidian, `o` export to Obsidian, `h` history, `x` x2 mark done, `q` quit |
| Form | `enter` next / start (or save, when editing), `tab` move, `esc` cancel |
| Obsidian picker | type to filter, `↑/↓` move, `tab` mark, `ctrl+a` mark all, `enter` confirm, `esc` cancel |
| Timer | `space` pause/resume, `+` add 1 min, `s` skip phase, `d` x2 finish task, `esc` back to menu (progress is saved) |
| Timer, music | `[` previous, `]` next, `a` pause/play music, `m` mute, `l` loop/random/next |
| History | `tab` All / Tasks, `←/→` range (All tab), `↑/→` select task (Tasks tab), `esc` back |
| Global | `/` show commands for current page, `c` toggle bottom command hints |
