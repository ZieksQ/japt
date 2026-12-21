package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"japt/internal/config"
	"japt/internal/obsidian"
	"japt/internal/sound"
	"japt/internal/store"
	"japt/internal/ui"
	"japt/internal/wm"
)

const version = "dev"

const usage = `JAPT - just another pomodoro timer

Usage:
  japt                           start the TUI
  japt init-config               write example ~/.config/japt/config.toml and colors.toml
  japt music [file|dir]          show or set the focus music (a file loops, a folder is a playlist)
  japt music --reset             forget the music setting
  japt sound-dir [dir]           show or set the sound directory (alarm.* and music.* inside)
  japt sound-dir --reset         forget the sound directory
  japt activity                  show app tracking: on/off and the window manager IPC found
  japt activity on|off           turn tracking of the focused app on or off
  japt obsidian                  show the Obsidian vault
  japt obsidian --vault-dir <dir>  set the Obsidian vault
  japt obsidian --reset          forget the vault
  japt version

All of these just edit ~/.config/japt/config.toml, so you can also change them by hand.
`

func main() {
	cfg, cfgErr := config.Load()
	if cfgErr != nil {
		fmt.Fprintln(os.Stderr, "config warning (using defaults):", cfgErr)
	}

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version", "-v", "--version":
			fmt.Println("japt", version)
			return
		case "help", "-h", "--help":
			fmt.Print(usage)
			return
		case "init-config":
			files, err := config.InitFiles()
			exitOn(err)
			if len(files) == 0 {
				fmt.Println("config already exists in", config.ConfigDir())
			}
			for _, f := range files {
				fmt.Println("wrote", f)
			}
			return
		case "music":
			exitOn(musicCmd(cfg, os.Args[2:]))
			return
		case "activity":
			exitOn(activityCmd(cfg, os.Args[2:]))
			return 
		case "obsidian":
			exitOn(obsidianCmd(cfg, os.Args[2:]))
			return
		case "sound-dir":
			db, err := store.Open(config.DBPath())
			exitOn(err)
			defer db.Close()
			exitOn(soundDir(cfg, db, os.Args[2:]))
			return
		default:
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
	}

	db, err := store.Open(config.DBPath())
	exitOn(err)
	defer db.Close()

	dir := effectiveSoundDir(cfg, db)
	alarm := cfg.Sound.Alarm
	if alarm == "" {
		alarm = sound.Find(dir, "alarm")
	}
	snd := sound.New(config.CacheDir(), cfg.Sound.Enabled)
	snd.Music.Set(sound.ResolveMusic(cfg.Sound.Music, dir), sound.ParseMode(cfg.Sound.MusicMode))

	model := ui.New(cfg, db, snd, alarm)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err = p.Run()
	model.Close()
	snd.Music.Stop()
	snd.StopAlarm()
	exitOn(err)
}

// effectiveSoundDir: config.toml wins; the old database setting is still honoured.
func effectiveSoundDir(cfg config.Config, db *store.Store) string {
	if cfg.Sound.Dir != "" {
		return cfg.Sound.Dir
	}
	d, _ := db.GetSetting("sound_dir")
	return d
}

func describeMusic(tracks []string) string {
	switch len(tracks) {
	case 0:
		return "(nothing playable found)"
	case 1:
		return "1 file, loops: " + tracks[0]
	}
	return fmt.Sprintf("playlist of %d tracks", len(tracks))
}

func musicCmd(cfg config.Config, args []string) error {
	if len(args) == 0 {
		if cfg.Sound.Music == "" {
			fmt.Println("music is not set (using sound dir, if any)")
			return nil
		}
		fmt.Println(cfg.Sound.Music)
		fmt.Println(" ", describeMusic(sound.ResolveMusic(cfg.Sound.Music, "")))
		return nil
	}
	if args[0] == "--reset" {
		return config.SetKey("sound", "music", "")
	}
	path, err := filepath.Abs(config.Expand(args[0]))
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("%s does not exist", path)
	}
	if err := config.SetKey("sound", "music", path); err != nil {
		return err
	}
	fmt.Println("music set to", path)
	fmt.Println(" ", describeMusic(sound.ResolveMusic(path, "")))
	return nil
}

func soundDir(cfg config.Config, db *store.Store, args []string) error {
	if len(args) == 0 {
		d := effectiveSoundDir(cfg, db)
		if d == "" {
			fmt.Println("no sound dir set (using built-in chime)")
		} else {
			fmt.Println(d)
		}
		return nil
	}
	if args[0] == "--reset" {
		if err := config.SetKey("sound", "dir", ""); err != nil {
			return err
		}
		return db.SetSetting("sound_dir", "")
	}
	abs, err := filepath.Abs(config.Expand(args[0]))
	if err != nil {
		return err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a directory", abs)
	}
	if err := config.SetKey("sound", "dir", abs); err != nil {
		return err
	}
	_ = db.SetSetting("sound_dir", "") // config.toml is the source of truth now
	fmt.Println("sound dir set to", abs)
	fmt.Println("  alarm:", orNone(sound.Find(abs, "alarm")))
	if t := sound.ResolveMusic("", abs); len(t) > 0 {
		fmt.Println("  music:", describeMusic(t))
	} else {
		fmt.Println("  music: (none - add music.<ext> or a music/ folder for a playlist)")
	}
	return nil
}

func obsidianCmd(cfg config.Config, args []string) error {
	var dir string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--reset":
			return config.SetKey("obsidian", "vault", "")
		case a == "--vault-dir" || a == "-d":
			if i+1 >= len(args) {
				return fmt.Errorf("--vault-dir needs a directory")
			}
			i++
			dir = args[i]
		case strings.HasPrefix(a, "--vault-dir="):
			dir = strings.TrimPrefix(a, "--vault-dir=")
		default:
			return fmt.Errorf("unknown option %q (try: japt obsidian --vault-dir <dir>)", a)
		}
	}
	if dir == "" {
		if cfg.Obsidian.Vault == "" {
			fmt.Println("no Obsidian vault set (japt obsidian --vault-dir <dir>)")
		} else {
			fmt.Println(cfg.Obsidian.Vault)
		}
		return nil
	}
	abs, err := filepath.Abs(config.Expand(dir))
	if err != nil {
		return err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a directory", abs)
	}
	if err := config.SetKey("obsidian", "vault", abs); err != nil {
		return err
	}
	fmt.Println("Obsidian vault set to", abs)
	if items, err := obsidian.Scan(abs); err == nil {
		fmt.Printf("  %d open tasks (- [ ]) found\n", len(items))
	}
	return nil
}

func orNone(s string) string {
	if s == "" {
		return "(none found - built-in chime)"
	}
	return s
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "japt:", err)
		os.Exit(1)
	}
}

func activityCmd(cfg config.Config, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "on", "off":
			if err := config.SetBool("activity", "enabled", args[0] == "on"); err != nil {
				return err
			}
			fmt.Println("app tracking turned", args[0])
			cfg.Activity.Enabled = args[0] == "on"
		default:
			return fmt.Errorf("unknown option %q (try: japt activity on|off)", args[0])
		}
	}
	if cfg.Activity.Enabled {
		fmt.Println("app tracking: on (backend =", cfg.Activity.Backend+")")
	} else {
		fmt.Println("app tracking: off (japt activity on)")
	}
	if b, err := wm.Detect(cfg.Activity.Backend); err != nil {
		fmt.Println("window manager IPC:", err)
	} else {
		fmt.Println("window manager IPC:", b.Name())
	}
	return nil
}
