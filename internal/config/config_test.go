package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActivityDefaultsOff(t *testing.T) {
	c := Default()
	c.normalize()
	if c.Activity.Enabled {
		t.Fatal("activity tracking must default to false")
	}
	if c.Activity.Backend != "auto" || c.Activity.MinSecs != 3 {
		t.Fatalf("activity = %+v", c.Activity)
	}
	if c.History.Tab != "all" || c.History.Range != "today" || c.History.TopApps != 5 {
		t.Fatalf("history = %+v", c.History)
	}
}

func TestExampleConfigParses(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	if _, err := InitFiles(); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Activity.Enabled || c.Activity.Backend != "auto" {
		t.Fatalf("example config changed the defaults: %+v", c.Activity)
	}
}

func TestActivityLoadAndNormalize(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	os.MkdirAll(filepath.Join(dir, "japt"), 0o755)
	body := `[activity]
enabled = true
backend = " Sway "
min_secs = -4
ignore = ["foot"]
[activity.names]
"org.mozilla.firefox" = "Firefox"
[history]
tab = "TASKS"
range = "week"
top_apps = 0
`
	os.WriteFile(filepath.Join(dir, "japt", "config.toml"), []byte(body), 0o644)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	a := c.Activity
	if !a.Enabled || a.Backend != "sway" || a.MinSecs != 3 || len(a.Ignore) != 1 || a.Names["org.mozilla.firefox"] != "Firefox" {
		t.Fatalf("activity = %+v", a)
	}
	if c.History.Tab != "tasks" || c.History.Range != "7d" || c.History.TopApps != 5 {
		t.Fatalf("history = %+v", c.History)
	}
}

func TestBadBackendFallsBackToAuto(t *testing.T) {
	c := Default()
	c.Activity.Backend = "kde"
	c.normalize()
	if c.Activity.Backend != "auto" {
		t.Fatal(c.Activity.Backend)
	}
}

func TestSetBoolKeepsComments(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := SetBool("activity", "enabled", true); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(Path())
	s := string(data)
	if !strings.Contains(s, "enabled = true    # (or: japt activity on)") {
		t.Fatalf("enabled line not updated in place:\n%s", s)
	}
	c, err := Load()
	if err != nil || !c.Activity.Enabled {
		t.Fatalf("load = %+v, %v", c.Activity, err)
	}
	if err := SetBool("activity", "enabled", false); err != nil {
		t.Fatal(err)
	}
	if c, _ = Load(); c.Activity.Enabled {
		t.Fatal("not switched off")
	}
}
