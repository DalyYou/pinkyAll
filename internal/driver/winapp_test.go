package driver

import (
	"strings"
	"testing"
)

// TestWinAppCommands: every command of winapp ui --help is accepted and
// classified read or write as the gateway and policy expect.
func TestWinAppCommands(t *testing.T) {
	read := []string{"inspect", "search", "list-windows", "get-focused", "status", "get-value", "get-property", "wait-for", "screenshot"}
	write := []string{"invoke", "set-value", "send-keys", "click", "focus", "scroll", "scroll-into-view", "record", "hover", "drag", "touch", "pen", "yield"}
	for _, c := range read {
		if err := ValidateWinApp([]string{c}); err != nil {
			t.Errorf("read command %q: %v", c, err)
		}
		if !WinAppReadOnly([]string{c}) {
			t.Errorf("%q should be read-only", c)
		}
	}
	for _, c := range write {
		if err := ValidateWinApp([]string{c}); err != nil {
			t.Errorf("write command %q: %v", c, err)
		}
		if WinAppReadOnly([]string{c}) {
			t.Errorf("%q should not be read-only", c)
		}
	}
	if len(read)+len(write) != len(winAppCommands) {
		t.Errorf("command table has %d commands, the lists cover %d", len(winAppCommands), len(read)+len(write))
	}
	if WinAppReadOnly(nil) {
		t.Error("no args should not be read-only")
	}
}

// TestValidateWinApp checks the arguments that pass (options are passed
// through as winapp ui defines them) and those refused.
func TestValidateWinApp(t *testing.T) {
	for _, args := range [][]string{
		{"list-windows", "--json"},
		{"click", "Name", "-a", "Smart Connect"},
		{"click", "Name", "-w", "0x1A2B"},
		{"click", "--at", "1520,780", "-a", "Smart Connect"},
		{"scroll-into-view", "Settings", "--type", "ListItem", "-a", "Smart Connect"},
		{"send-keys", "ctrl+s", "-a", "App", "--via", "send-input"},
		{"set-value", "Search", "hello world", "-a", "Smart Connect"},
		{"wait-for", "Saved", "-a", "Smart Connect", "--gone", "-t", "5000"},
		{"screenshot", "-a", "App", "-o", `C:\Temp\shot.png`},
	} {
		if err := ValidateWinApp(args); err != nil {
			t.Errorf("ValidateWinApp(%q) = %v", args, err)
		}
	}
	for _, args := range [][]string{
		nil,
		{},
		{"winapp", "ui", "list-windows"},
		{"--help"},
		{"unknown"},
		{"click", `"Name"`, "-a", "App"},
		{"click", "100%", "-a", "App"},
		{"click", "Name\x00", "-a", "App"},
		{"click", "Name\r", "-a", "App"},
		{"click", "Name\n", "-a", "App"},
		{"send-keys", "win+r", "-a", "App", "--allow-system-keys"},
		{"send-keys", "win+r", "-a", "App", "--ALLOW-SYSTEM-KEYS=1"},
		{"click", strings.Repeat("a", winAppMaxArgLen+1)},
		{"click", strings.Repeat("a", winAppMaxArgLen-10), strings.Repeat("b", winAppMaxArgLen-10)},
	} {
		if err := ValidateWinApp(args); err == nil {
			t.Errorf("ValidateWinApp(%q) accepted", args)
		}
	}
}

func TestWinAppCommandLine(t *testing.T) {
	got := WinAppCommandLine([]string{"click", "Name", "-a", "Smart Connect"})
	want := `winapp ui click Name -a "Smart Connect"`
	if got != want {
		t.Errorf("WinAppCommandLine = %q, want %q", got, want)
	}
	if got := WinAppCommandLine([]string{"list-windows", "--json"}); got != "winapp ui list-windows --json" {
		t.Errorf("WinAppCommandLine = %q", got)
	}
}
