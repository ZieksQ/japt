# JAPT: just another pomodoro timer

A lightweight pomodoro TUI in Go (Bubble Tea + SQLite, no CGO).

## Build

```sh
go mod tidy
go build -ldflags="-s -w" -o japt .
./japt
```

Install: `install -Dm755 japt ~/.local/bin/japt`

## Features

- Multiple active tasks; pause, quit, resume later
- Per-task focus / short / long / interval settings with defaults
- `+1 min` on focus or break, pause, skip, done
- History table with focus, break and total time, plus burnout trend graphs
- Alarm (optionally looping until you start the next phase), desktop notifications
- Focus music: one looping file or a whole folder as a playlist, with prev / next / pause / mute / loop-random-next as keyboard-only text controls
- Obsidian: import open `- [ ]` tasks from your vault, export tasks to a note, and have JAPT tick the checkbox when the task is done
- TOML config with custom colors (matugen friendly)

Quick start for the new bits:

```sh
japt music ~/Music/lofi                  # a folder = playlist (a file = loop it)
japt obsidian --vault-dir ~/Notes/Vault  # then press i / o in the menu
```

For pause/mute/tags in the music controls install `mpv`.

See [docs/CONFIGURATION.md](docs/CONFIGURATION.md).
