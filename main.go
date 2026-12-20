package main

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"japt/internal/config"
	"japt/internal/sound"
	"japt/internal/store"
	"japt/internal/ui"
)

const version = "0.1.0"

const usage = `JAPT - just another pomodoro timer

Usage:
  japt                   start the TUI
  japt init-config       write example ~/.config/japt/config.toml and colors.toml
  japt sound-dir [dir]   show or set the sound directory (alarm.* and music.* inside)
  japt sound-dir --reset forget the sound directory
  japt version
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
		}
	}

	db, err := store.Open(config.DBPath())
	exitOn(err)
	defer db.Close()

	if len(os.Args) > 1 && os.Args[1] == "sound-dir" {
		exitOn(soundDir(db, os.Args[2:]))
		return
	}
	if len(os.Args) > 1 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	dir, _ := db.GetSetting("sound_dir")
	alarm, music := cfg.Sound.Alarm, cfg.Sound.Music
	if alarm == "" {
		alarm = sound.Find(dir, "alarm")
	}
	if music == "" {
		music = sound.Find(dir, "music")
	}
	snd := sound.New(config.CacheDir(), cfg.Sound.Enabled)

	p := tea.NewProgram(ui.New(cfg, db, snd, alarm, music), tea.WithAltScreen())
	_, err = p.Run()
	snd.StopMusic()
	exitOn(err)
}

func soundDir(db *store.Store, args []string) error {
	if len(args) == 0 {
		d, err := db.GetSetting("sound_dir")
		if err != nil {
			return err
		}
		if d == "" {
			fmt.Println("no sound dir set (using built-in chime)")
		} else {
			fmt.Println(d)
		}
		return nil
	}
	if args[0] == "--reset" {
		return db.SetSetting("sound_dir", "")
	}
	abs, err := filepath.Abs(args[0])
	if err != nil {
		return err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return fmt.Errorf("%s is not a directory", abs)
	}
	if err := db.SetSetting("sound_dir", abs); err != nil {
		return err
	}
	fmt.Println("sound dir set to", abs)
	fmt.Println("  alarm:", orNone(sound.Find(abs, "alarm")))
	fmt.Println("  music:", orNone(sound.Find(abs, "music")))
	return nil
}

func orNone(s string) string {
	if s == "" {
		return "(none found - built-in chime / no music)"
	}
	return s
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "japt:", err)
		os.Exit(1)
	}
}
