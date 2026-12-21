# JAPT: just another pomodoro timer

A lightweight pomodoro TUI in Go (Bubble Tea + SQLite, no CGO).

## Build

```sh
go mod tidy
go build -ldflags="-s -w" -o japt .
./japt
```

Install: `install -Dm755 japt ~/.local/bin/japt`

## Installation

### Debian / Ubuntu

```sh
curl -LO https://github.com/ZieksQ/japt/releases/download/v0.2.0/japt_0.2.0_linux_amd64.deb
sudo apt install ./japt_0.2.0_linux_amd64.deb
```

Remove with sudo apt remove japt.

### Fedora / RHEL / openSUSE

```sh
curl -LO https://github.com/ZieksQ/japt/releases/download/v0.2.0/japt_0.2.0_linux_amd64.rpm
sudo dnf install ./japt_0.2.0_linux_amd64.rpm      # openSUSE: sudo zypper install ./japt_0.2.0_linux_amd64.rpm
```

Remove with sudo dnf remove japt.

### Arch / Manjaro

```sh
curl -LO https://github.com/ZieksQ/japt/releases/download/v0.2.0/japt_0.2.0_linux_amd64.pkg.tar.zst
sudo pacman -U japt_0.2.0_linux_amd64.pkg.tar.zst
```

Remove with sudo pacman -R japt.

### Any Linux or macOS (tar.gz)

This picks the right file for your system and puts japt in `~/.local/bin`:

```sh
VER=0.2.0
OS=$(uname -s | tr '[:upper:]' '[:lower:]')                      # linux or darwin
ARCH=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')       # amd64 or arm64

curl -LO https://github.com/ZieksQ/japt/releases/download/v$VER/japt_${VER}_${OS}_${ARCH}.tar.gz
tar -xzf japt_${VER}_${OS}_${ARCH}.tar.gz
install -Dm755 japt ~/.local/bin/japt
```

Make sure `~/.local/bin` is in your PATH. Remove with `rm ~/.local/bin/japt`.

**macOS**: if a file downloaded in your browser is blocked as "unidentified developer", run xattr -d com.apple.quarantine ~/.local/bin/japt. Downloads made with curl are not affected.

Verify the download (optional)

Each release has a `SHA256SUMS` file:

```sh
curl -LO https://github.com/ZieksQ/japt/releases/download/v0.2.0/SHA256SUMS
sha256sum --ignore-missing -c SHA256SUMS        # macOS: shasum -a 256 --ignore-missing -c SHA256SUMS
```

You should see OK next to the file you downloaded.

### Windows and other systems

There is no prebuilt download. Build from source with Go 1.22 or newer:

```sh
git clone https://github.com/ZieksQ/japt
cd japt
go mod tidy
go build -ldflags="-s -w" -o japt .
```

### Optional

JAPT will run on its own. These packages add enables other features:

- `mpv`: or any audio player. this adds pause, mute, and add track info
- `notify-send` (Linux only): Desktop notification
- `niri, hyprland, sway, or i3 IPC`: for focused-app tracking.
  if anyone wanted to add support for different window manager or os, you can contribute in this repo [[CONTRIBUTING.md]].

## Features

- Multiple active tasks; pause, quit, resume later
- Per-task focus / short / long / interval settings with defaults
- `+1 min` on focus or break, pause, skip, done
- History with two tabs: **All** (today / 7 days / this month / all time, with daily, weekly and monthly averages) and **Tasks** (per-task table plus burnout trend graphs)
- Optional focused-app tracking on niri, Hyprland, sway and i3: see which apps you used, and for how long, per task and per period (off by default, event driven)
- Alarm (optionally looping until you start the next phase), desktop notifications
- Focus music: one looping file or a whole folder as a playlist, with prev / next / pause / mute / loop-random-next as keyboard-only text controls
- Obsidian: import open `- [ ]` tasks from your vault, export tasks to a note, and have JAPT tick the checkbox when the task is done
- TOML config with custom colors (matugen friendly)

Quick start for the new bits:

```sh
japt music ~/Music/lofi                  # a folder = playlist (a file = loop it)
japt obsidian --vault-dir ~/Notes/Vault  # then press i / o in the menu
```

```sh
japt activity on                         # track the focused app while a timer runs
japt activity                            # shows which window manager IPC was found
```

For pause/mute/tags in the music controls install `mpv`.

See [docs/CONFIGURATION.md](docs/CONFIGURATION.md).
