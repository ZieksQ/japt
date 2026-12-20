# JAPT configuration

JAPT works with zero configuration. Everything below is optional.

| What | Where |
|---|---|
| Config | `~/.config/japt/config.toml` (respects `$XDG_CONFIG_HOME`) |
| Colors (optional) | `~/.config/japt/colors.toml` |
| Database | `~/.local/share/japt/japt.db` (respects `$XDG_DATA_HOME`) |
| Cache (built-in chime) | `~/.cache/japt/` |

Generate commented examples with:

```sh
japt init-config
```

Config is read at startup. Restart JAPT after editing. A broken config prints a warning and falls back to defaults.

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
alarm = "~/Music/bell.ogg"   # plays when a phase ends
music = "~/Music/lofi.mp3"   # loops during focus, stops on pause/break
```

Priority for each sound: config path, then the **sound directory**, then the built-in chime (alarm only).

### Sound directory (stored in the database)

```sh
japt sound-dir ~/Music/japt     # save it
japt sound-dir                  # show it
japt sound-dir --reset          # forget it
```

JAPT looks for `alarm.*` and `music.*` inside it (`wav, ogg, flac, mp3, opus, m4a`).

### Players

JAPT shells out to the first player it finds: `pw-play`, `paplay`, `mpv`, `ffplay`, `afplay`, `aplay`. On Fedora, `pw-play` is usually already there. For mp3/m4a/opus you need `mpv` or `ffplay` (`sudo dnf install mpv`).

The built-in chime is original and dedicated to the public domain (CC0). Free CC0 sources for your own sounds: BigSoundBank, OpenGameArt, Freesound (filter by CC0).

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

## History graphs

Per task, JAPT shows sparklines for the last 40 focus sessions:

- **Focus min**: how long you actually focused
- **Pauses** and **+1m focus**: interruptions and needing extra time
- **+1m break**: extra rest you asked for after that session
- **Strain** = pauses + break extensions. A rising trend suggests burnout.

## Keys

| Screen | Keys |
|---|---|
| Menu | `↑/↓` select, `enter` resume, `n` new, `h` history, `x` x2 mark done, `q` quit |
| Form | `enter` next / start, `tab` move, `esc` cancel |
| Timer | `space` pause/resume, `+` add 1 min, `s` skip phase, `d` x2 finish task, `esc` back to menu (progress is saved) |
| History | `↑/↓` select task, `esc` back |
