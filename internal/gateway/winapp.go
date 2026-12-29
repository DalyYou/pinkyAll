package gateway

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/DIYgod/pinky/internal/driver"
)

// maxWinAppOutput is how much of a winapp ui command's stdout a
// phone_winapp result carries; the rest is clipped and noted.
const maxWinAppOutput = 64 << 10

// maxWinAppStderr is how much of a winapp ui command's stderr its Message
// quotes, in characters.
const maxWinAppStderr = 2048

// trimWinAppOutput clips s to maxWinAppOutput bytes without splitting a
// UTF-8 character, and says it was clipped.
func trimWinAppOutput(s string) string {
	if len(s) <= maxWinAppOutput {
		return s
	}
	cut := maxWinAppOutput
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n… (truncated)"
}

// winappNote describes how a winapp ui command ended for a result's
// Message: a timeout, a non-zero exit code, or what it wrote to stderr.
func winappNote(r *driver.WinAppResult) string {
	if r == nil {
		return ""
	}
	var parts []string
	switch {
	case r.TimedOut:
		parts = append(parts, "The winapp ui command timed out on the Windows PC and was stopped by the remote command server (usually a 30 s limit). For wait-for keep --timeout under it; give record --duration-sec.")
	case r.ExitCode != 0:
		parts = append(parts, fmt.Sprintf("winapp ui exited with code %d.", r.ExitCode))
	}
	if e := strings.TrimSpace(r.Stderr); e != "" {
		if runes := []rune(e); len(runes) > maxWinAppStderr {
			e = string(runes[:maxWinAppStderr-1]) + "…"
		}
		parts = append(parts, "stderr: "+e)
	}
	return strings.Join(parts, " ")
}

// setWinAppOutput puts a completed winapp ui command's stdout and its
// ending note on res.
func setWinAppOutput(res *Result, r *driver.WinAppResult) {
	if res == nil || r == nil {
		return
	}
	res.Output = trimWinAppOutput(r.Stdout)
	if note := winappNote(r); note != "" {
		res.Message = strings.TrimSpace(res.Message + " " + note)
	}
}
