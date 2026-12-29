package policy

import (
	"testing"

	"github.com/DIYgod/pinky/internal/screen"
)

// TestWinAppPolicy: winapp is a known action for rules, presets ask about
// it where they ask about other actions, and read-only refuses the
// subcommands that change the PC while letting reads through.
func TestWinAppPolicy(t *testing.T) {
	if !knownAction(string(OpWinApp)) {
		t.Fatal("winapp is not a known action")
	}
	f, err := ParseFile([]byte("preset: 0\nrules:\n  - name: Ask winapp\n    match:\n      action: [winapp]\n    decision: ask\n"))
	if err != nil {
		t.Fatalf("rules with action winapp: %v", err)
	}

	win := screen.App{Name: "Smart Connect", ID: "SmartConnect.exe"}
	read := Input{Op: OpWinApp, App: win, WinApp: []string{"list-windows", "--json"}, WinAppRead: true}
	write := Input{Op: OpWinApp, App: win, WinApp: []string{"click", "Name", "-a", "Smart Connect"}}

	e := New(f, nil)
	if v := e.Evaluate(read); v.Decision != Ask || v.Rule != "Ask winapp" {
		t.Errorf("rule action winapp on a read: got %v %q", v.Decision, v.Rule)
	}

	// The default preset (payments only) lets winapp commands through like
	// other actions on a Windows PC.
	e = Default()
	for _, in := range []Input{read, write} {
		if v := e.Evaluate(in); v.Decision != Allow || v.Rule != "" {
			t.Errorf("default policy: got %v %q, want allow", v.Decision, v.Rule)
		}
	}

	// PresetEvery asks about every winapp command.
	every := Default()
	if err := every.SetPreset(PresetEvery); err != nil {
		t.Fatal(err)
	}
	for _, in := range []Input{read, write} {
		if v := every.Evaluate(in); v.Decision != Ask || v.Rule != RuleEvery {
			t.Errorf("PresetEvery: got %v %q, want ask %q", v.Decision, v.Rule, RuleEvery)
		}
	}

	// Read-only mode: read subcommands run, write subcommands are refused.
	ro := Default()
	if err := ro.SetReadOnly("win-win", true); err != nil {
		t.Fatal(err)
	}
	read.Device, write.Device = "win-win", "win-win"
	if v := ro.Evaluate(read); v.Decision != Allow {
		t.Errorf("read-only, read command: got %v %q (%s), want allow", v.Decision, v.Rule, v.Reason)
	}
	if v := ro.Evaluate(write); v.Decision != Deny || v.Rule != RuleReadOnly {
		t.Errorf("read-only, write command: got %v %q, want deny %q", v.Decision, v.Rule, RuleReadOnly)
	}

	// Even with "every action asks", read-only refuses a write command;
	// a read command keeps asking, as other reads do in read-only mode.
	if err := every.SetReadOnly("win-win", true); err != nil {
		t.Fatal(err)
	}
	read.Device, write.Device = "win-win", "win-win"
	if v := every.Evaluate(write); v.Decision != Deny || v.Rule != RuleReadOnly {
		t.Errorf("read-only with PresetEvery, write command: got %v %q, want deny %q", v.Decision, v.Rule, RuleReadOnly)
	}
	if v := every.Evaluate(read); v.Decision != Ask || v.Rule != RuleEvery {
		t.Errorf("read-only with PresetEvery, read command: got %v %q, want ask %q", v.Decision, v.Rule, RuleEvery)
	}
}
