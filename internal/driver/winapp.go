package driver

import (
	"fmt"
	"strings"
)

// winAppCommands are the `winapp ui` subcommands Pinky runs on a remote
// Windows PC, mapped to whether they only read the PC (true) or act on it
// (false). The list follows `winapp ui --help`.
var winAppCommands = map[string]bool{
	// Discover, read and wait.
	"inspect":      true,
	"search":       true,
	"list-windows": true,
	"get-focused":  true,
	"status":       true,
	"get-value":    true,
	"get-property": true,
	"wait-for":     true,
	"screenshot":   true,
	// Act, capture and gestures.
	"invoke":           false,
	"set-value":        false,
	"send-keys":        false,
	"click":            false,
	"focus":            false,
	"scroll":           false,
	"scroll-into-view": false,
	"record":           false,
	"hover":            false,
	"drag":             false,
	"touch":            false,
	"pen":              false,
	"yield":            false,
}

// winAppCommandNames lists the accepted subcommands in help order, for
// error messages.
var winAppCommandNames = []string{
	"inspect", "search", "list-windows", "get-focused", "status",
	"invoke", "set-value", "send-keys", "click", "focus", "scroll", "scroll-into-view",
	"get-value", "get-property", "wait-for", "screenshot", "record",
	"hover", "drag", "touch", "pen", "yield",
}

// Limits of one `winapp ui` command. The remote command server accepts at
// most 2048 characters by default; the total keeps room for the fixed
// prefix and quoting.
const (
	winAppMaxArgLen     = 1024
	winAppMaxCommandLen = 1800
)

// WinAppReadOnly reports whether args name a `winapp ui` command that only
// reads the PC, such as list-windows or inspect, and changes nothing.
func WinAppReadOnly(args []string) bool {
	return len(args) > 0 && winAppCommands[args[0]]
}

// ValidateWinApp checks args for a `winapp ui` command run on a remote
// Windows PC: a known subcommand first, then safe characters and lengths.
// The flags after the subcommand pass through as winapp ui defines them.
func ValidateWinApp(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("args is required: the winapp ui command and its options, such as [\"list-windows\", \"--json\"]")
	}
	if _, ok := winAppCommands[args[0]]; !ok {
		return fmt.Errorf("unknown winapp ui command %q; use one of %s", args[0], strings.Join(winAppCommandNames, ", "))
	}
	total := len("winapp ui")
	for i, a := range args {
		if len(a) > winAppMaxArgLen {
			return fmt.Errorf("args[%d] is %d characters; each arg is at most %d", i, len(a), winAppMaxArgLen)
		}
		if strings.ContainsAny(a, "\x00\r\n\"%") {
			return fmt.Errorf("args[%d] contains a double quote, percent sign or line break; pass a value with spaces as one arg without quote characters", i)
		}
		if isWinAppSystemKeysFlag(a) {
			return fmt.Errorf("--allow-system-keys is not allowed: system and shell shortcuts such as win+r or alt+f4 can leave the app boundary")
		}
		total += 1 + len(a)
		if a == "" || strings.ContainsAny(a, " \t&|^<>") {
			total += 2 // the quotes quoteCmd adds around this arg
		}
	}
	if total > winAppMaxCommandLen {
		return fmt.Errorf("the winapp ui command is %d characters; keep it within %d", total, winAppMaxCommandLen)
	}
	return nil
}

// isWinAppSystemKeysFlag matches --allow-system-keys, also with =value or
// upper-case letters, which winapp ui may accept as the same flag.
func isWinAppSystemKeysFlag(arg string) bool {
	lower := strings.ToLower(arg)
	return lower == "--allow-system-keys" || strings.HasPrefix(lower, "--allow-system-keys=")
}

// WinAppCommandLine formats args as the command line that runs on the
// remote PC, such as `winapp ui click Name -a "Smart Connect"`, quoting
// args with spaces for reading in history and approvals.
func WinAppCommandLine(args []string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\"") {
			parts[i] = `"` + a + `"`
		} else {
			parts[i] = a
		}
	}
	return "winapp ui " + strings.Join(parts, " ")
}
