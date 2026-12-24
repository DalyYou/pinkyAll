package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DIYgod/pinky/ui"
)

// With a settings file that cannot be read, Pinky does not know whether the
// person keeps the history for good or shares statistics: it deletes and
// sends nothing. Without a file, nothing was ever chosen: the defaults hold.
func TestUnreadableSettingsDeleteAndSendNothing(t *testing.T) {
	load := func(t *testing.T, path string) (ui.Settings, string) {
		var log bytes.Buffer
		s := loadSettings(path, slog.New(slog.NewTextHandler(&log, nil)))
		return s, log.String()
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	def := ui.DefaultSettings()
	if def.KeepDays == 0 {
		t.Fatal("the default keeps the history for good: this test shows nothing")
	}
	if s, log := load(t, path); s.KeepDays != def.KeepDays || s.UsageStats != def.UsageStats || log != "" {
		t.Fatalf("no file: keep %d days, statistics %v, log %q; want the defaults and no warning", s.KeepDays, s.UsageStats, log)
	}

	chosen := def
	chosen.KeepDays, chosen.UsageStats, chosen.DeveloperMode = 365, true, true
	if err := saveSettings(path, chosen); err != nil {
		t.Fatal(err)
	}
	if s, log := load(t, path); s.KeepDays != 365 || !s.UsageStats || !s.DeveloperMode || log != "" {
		t.Fatalf("a good file: keep %d days, statistics %v, developer mode %v, log %q", s.KeepDays, s.UsageStats, s.DeveloperMode, log)
	}
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	unknown := func(t *testing.T, path string) {
		s, log := load(t, path)
		if s.KeepDays != 0 || s.UsageStats {
			t.Errorf("keep %d days, statistics %v; want everything kept and nothing sent", s.KeepDays, s.UsageStats)
		}
		if s.DeveloperMode || s.PilotMaxSteps != def.PilotMaxSteps {
			t.Errorf("the rest is not the defaults: %+v", s)
		}
		if !strings.Contains(log, "settings file unreadable") {
			t.Errorf("no warning in the log: %q", log)
		}
	}
	for name, data := range map[string]string{
		"empty":         "",
		"cut off":       string(good[:len(good)/2]),
		"comma missing": strings.Replace(string(good), ",", "", 1),
		"wrong type":    `{"DeveloperMode": true, "KeepDays": "forever"}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			unknown(t, path)
		})
	}
	// A folder in its place: a file that is there and cannot be read, on
	// every system and for root too.
	t.Run("not readable", func(t *testing.T) { unknown(t, t.TempDir()) })
}
