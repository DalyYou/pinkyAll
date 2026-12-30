package ios

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
)

// TestLogType: every Type call logs one line that says how it went, and
// of an error only its kind, never the text or the app's name (#310).
func TestLogType(t *testing.T) {
	var buf bytes.Buffer
	// Without the time, which ends in "Z" in UTC and would match the
	// character the last case looks for.
	noTime := &slog.HandlerOptions{ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 && a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}
	d := &Device{log: slog.New(slog.NewTextHandler(&buf, noTime)), info: driver.Info{ID: "phone", Connection: "wifi"}}
	st := TypeStats{Method: "paste", RAX: "ready", Before: "none", Checked: "unreadable", Total: 1234 * time.Millisecond}
	d.logType(st, nil)
	line := buf.String()
	for _, want := range []string{"iphone: type", "connection=wifi", "method=paste", "rax=ready", "before=none", "checked=unreadable", "total=1.234s", "confirmed=false"} {
		if !strings.Contains(line, want) {
			t.Errorf("log %q lacks %q", line, want)
		}
	}
	if strings.Contains(line, "err=") {
		t.Errorf("log %q has an error without one", line)
	}

	// "cleared" alone does not say whether the clipboard was empty before or
	// could not be read, and so was lost.
	buf.Reset()
	d.logType(TypeStats{Method: "paste", Saved: "unreadable", Restore: "cleared"}, nil)
	if line := buf.String(); !strings.Contains(line, "saved=unreadable") || !strings.Contains(line, "restore=cleared") {
		t.Errorf("log %q lacks what was saved of the clipboard", line)
	}

	buf.Reset()
	d.logType(TypeStats{Method: "paste"}, notTakenError("paste", "SecretApp"))
	if line := buf.String(); !strings.Contains(line, `err="not taken"`) || strings.Contains(line, "SecretApp") {
		t.Errorf("log %q: want the error's kind without the app's name", line)
	}
	buf.Reset()
	d.logType(TypeStats{Method: "keys"}, fmt.Errorf("character %q: %w", 'Z', driver.ErrUnsupported))
	if line := buf.String(); !strings.Contains(line, "err=unsupported") || strings.Contains(line, "Z") {
		t.Errorf("log %q: want the error's kind without the character", line)
	}
}

func TestTypeErrKind(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{&refocusError{why: "the field lies where the keyboard was"}, "refocus failed: the field lies where the keyboard was"},
		{fmt.Errorf("%w. (note)", &refocusError{tapped: true, why: "the field still has no focus"}), "refocus failed after a tap: the field still has no focus"},
		{errFocusLost, "focus lost"},
		{fmt.Errorf("%w; Return was not pressed", errUnfocused), "unfocused"},
		{fmt.Errorf("%w; Return was not pressed", errUnfocusedShown), "unfocused, text shown"},
		{errUnfocusedKeyboard, "unfocused, keyboard was showing"},
		{fmt.Errorf("x: %w", driver.ErrConnDropped), "connection dropped"},
		{fmt.Errorf("%w; Return was not pressed", errOtherApp), "another app in front"},
		{errors.New("something else"), "other"},
	} {
		if got := typeErrKind(c.err); got != c.want {
			t.Errorf("typeErrKind(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}
