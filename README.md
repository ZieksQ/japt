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
- Alarm, looping focus music, desktop notifications
- TOML config with custom colors (matugen friendly)

See [docs/CONFIGURATION.md](docs/CONFIGURATION.md).
