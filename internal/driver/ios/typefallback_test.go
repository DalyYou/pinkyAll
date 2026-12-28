package ios

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/DIYgod/pinky/internal/driver"
)

// fakeTypeSteps plays the phone for finishType: what each check returns,
// in turn, and what was done, in order.
type fakeTypeSteps struct {
	checks  []fakeCheck
	keysErr error
	noProbe bool
	did     []string
	strokes []keyStroke
}

type fakeCheck struct {
	checked string
	note    string
	err     error
}

func (f *fakeTypeSteps) steps(st *TypeStats) typeSteps {
	n := 0
	return typeSteps{
		check: func(method string, pbErr error) (string, error) {
			f.did = append(f.did, fmt.Sprintf("check %s %v", method, pbErr))
			c := f.checks[min(n, len(f.checks)-1)]
			n++
			st.Checked = c.checked
			return c.note, c.err
		},
		look:     func() { f.did = append(f.did, "look") },
		canProbe: func() bool { return !f.noProbe },
		keys: func(s []keyStroke) error {
			f.did = append(f.did, "keys")
			f.strokes = s
			return f.keysErr
		},
		submit: func() error { f.did = append(f.did, "return"); return nil },
	}
}

const unreadNote = "Pinky could not read the field back to check the text; look at the screen to be sure."

var (
	unread    = fakeCheck{checked: "unreadable", note: unreadNote}
	shownOK   = fakeCheck{checked: "shown"}
	sameOK    = fakeCheck{checked: "same"}
	notTaken  = fakeCheck{checked: "unchanged", err: notTakenError("paste", "SkinX")}
	unchanged = fakeCheck{checked: "unchanged", err: errUnchanged}
)

// asBefore is judgeTyped's own verdict on a field that reads its
// placeholder, as before the paste.
var asBefore = func() fakeCheck {
	before := "Search doctors"
	checked, _, err := judgeTyped(before, "doctor", false, &before, "paste", nil, "")
	return fakeCheck{checked: checked, err: err}
}()

func pasted() TypeStats { return TypeStats{Method: "paste", Confirmed: false} }

// The paste did not show in the field: the text goes again as keys,
// after a fresh look, and the second check decides.
func TestFinishTypeFallsBack(t *testing.T) {
	for _, tc := range []struct {
		name  string
		first fakeCheck
	}{
		{"unreadable and unconfirmed", unread},
		{"the app shows what it did", notTaken},
		{"the field reads empty", unchanged},
		{"the field reads as before", asBefore},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTypeSteps{checks: []fakeCheck{tc.first, shownOK}}
			st := pasted()
			note, err := finishType(context.Background(), "doctor", driver.TypeOptions{Submit: true}, nil, &st, f.steps(&st))
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"check paste <nil>", "look", "keys", "check keys " + errPasteIgnored.Error(), "return"}
			if strings.Join(f.did, "|") != strings.Join(want, "|") {
				t.Errorf("did %q, want %q", f.did, want)
			}
			if st.Fallback != "keys" || st.Checked != "shown" {
				t.Errorf("stats %+v", st)
			}
			if note != "Pasting did not show in the field, so Pinky typed the text as keys instead." {
				t.Errorf("note %q", note)
			}
			if len(f.strokes) != len("doctor") {
				t.Errorf("%d strokes", len(f.strokes))
			}
		})
	}
}

// The second check's note follows the fallback's.
func TestFinishTypeFallbackNote(t *testing.T) {
	f := &fakeTypeSteps{checks: []fakeCheck{unread, unread}}
	st := pasted()
	note, err := finishType(context.Background(), "doctor", driver.TypeOptions{}, nil, &st, f.steps(&st))
	if err != nil || note != "Pasting did not show in the field, so Pinky typed the text as keys instead. "+unreadNote {
		t.Errorf("note %q, err %v", note, err)
	}
}

// No fallback: the paste showed, or went in otherwise, or cannot be told
// apart from text the keys would not fix.
func TestFinishTypeNoFallback(t *testing.T) {
	different := fakeCheck{checked: "different", err: errors.New("type: after pasting, the field reads otherwise than the text")}
	for _, tc := range []struct {
		name    string
		text    string
		opt     driver.TypeOptions
		st      TypeStats
		first   fakeCheck
		noProbe bool
		why     string // TypeStats.Fallback
	}{
		{"confirmed", "doctor", driver.TypeOptions{}, TypeStats{Method: "paste", Confirmed: true}, unread, false, "no:confirmed"},
		{"appended", "doctor", driver.TypeOptions{Append: true}, pasted(), unread, false, "no:append"},
		{"non-ASCII", "หมอ", driver.TypeOptions{}, pasted(), unread, false, "no:nonascii"},
		{"reads other text", "doctor", driver.TypeOptions{}, pasted(), different, false, "no:check"},
		{"unfocused", "doctor", driver.TypeOptions{}, pasted(), fakeCheck{checked: "unfocused", err: errUnfocused}, false, "no:check"},
		{"focus lost", "doctor", driver.TypeOptions{}, pasted(), fakeCheck{checked: "unfocused", err: errFocusLost}, false, "no:check"},
		{"shown", "doctor", driver.TypeOptions{}, pasted(), shownOK, false, "no:check"},
		{"hidden", "doctor", driver.TypeOptions{}, pasted(), fakeCheck{checked: "hidden", note: "The field hides its text, so Pinky could not check what was typed."}, false, "no:check"},
		{"typed by keys", "doctor", driver.TypeOptions{}, TypeStats{Method: "keys"}, unread, false, ""},
		{"no remoteAXService", "doctor", driver.TypeOptions{}, pasted(), unread, true, "no:rax"},
		{"offline", "doctor", driver.TypeOptions{}, pasted(), fakeCheck{checked: "unreadable", err: driver.ErrOffline}, false, "no:check"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTypeSteps{checks: []fakeCheck{tc.first, sameOK}, noProbe: tc.noProbe}
			st := tc.st
			note, err := finishType(context.Background(), tc.text, tc.opt, nil, &st, f.steps(&st))
			if len(f.did) != 1 || st.Fallback != tc.why {
				t.Fatalf("did %q, fallback %q; want one check and fallback %q", f.did, st.Fallback, tc.why)
			}
			if note != tc.first.note || !errors.Is(err, tc.first.err) {
				t.Errorf("note %q, err %v; want the check's own", note, err)
			}
		})
	}
	// A cancelled call does not go on.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeTypeSteps{checks: []fakeCheck{unread}}
	st := pasted()
	finishType(ctx, "doctor", driver.TypeOptions{}, nil, &st, f.steps(&st))
	if len(f.did) != 1 || st.Fallback != "no:canceled" {
		t.Errorf("cancelled: did %q, fallback %q", f.did, st.Fallback)
	}
}

// The keys check failing is Type's error, with the Allow Paste guidance
// kept when the app showed what it did after the paste; Return is not
// pressed.
func TestFinishTypeFallbackFails(t *testing.T) {
	keysNotTaken := fakeCheck{checked: "unchanged", err: notTakenError("keys", "SkinX")}
	f := &fakeTypeSteps{checks: []fakeCheck{notTaken, keysNotTaken}}
	st := pasted()
	note, err := finishType(context.Background(), "doctor", driver.TypeOptions{Submit: true}, nil, &st, f.steps(&st))
	if note != "" || !errors.Is(err, errNotTaken) {
		t.Fatalf("note %q, err %v", note, err)
	}
	msg := err.Error()
	for _, want := range []string{"tried typing the text as keys", "Allow Paste", "Return was not pressed"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
	if f.did[len(f.did)-1] == "return" || st.Fallback != "keys" {
		t.Errorf("did %q, fallback %q", f.did, st.Fallback)
	}

	// Without the Allow Paste case, no such guidance.
	f = &fakeTypeSteps{checks: []fakeCheck{unread, keysNotTaken}}
	st = pasted()
	_, err = finishType(context.Background(), "doctor", driver.TypeOptions{}, nil, &st, f.steps(&st))
	if err == nil || strings.Contains(err.Error(), "Allow Paste") {
		t.Errorf("err %v", err)
	}

	// The keys themselves failing: no second check.
	f = &fakeTypeSteps{checks: []fakeCheck{unread}, keysErr: layoutError(keyboardProbe{kind: kbLayout, key: ";", got: "o"}, errPasteIgnored)}
	st = pasted()
	_, err = finishType(context.Background(), "doctor", driver.TypeOptions{Submit: true}, nil, &st, f.steps(&st))
	if !errors.Is(err, driver.ErrUnsupported) || len(f.did) != 3 {
		t.Errorf("err %v, did %q", err, f.did)
	}
	if msg := err.Error(); !strings.Contains(msg, "pasting did not show in the field, so Pinky would type by keys") || strings.Contains(msg, "pasteboard may answer") {
		t.Errorf("layout error %q: want the paste named as why, not the pasteboard", msg)
	}
}

func TestFinishTypeOtherAppAfterKeys(t *testing.T) {
	f := &fakeTypeSteps{checks: []fakeCheck{notTaken, {checked: "unreadable", err: errOtherApp}}}
	st := pasted()
	_, err := finishType(context.Background(), "doctor", driver.TypeOptions{Submit: true}, nil, &st, f.steps(&st))
	if !errors.Is(err, errOtherApp) || typeErrKind(err) != "another app in front" {
		t.Fatalf("wrong error after keys: %v", err)
	}
	if len(f.did) != 4 || f.did[2] != "keys" || !strings.HasPrefix(f.did[3], "check keys") {
		t.Fatalf("expected one keys attempt and no Return, got %q", f.did)
	}
	msg := err.Error()
	for _, want := range []string{"check the field", "Don't Allow", "clipboard", "Return was not pressed"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "then type again") {
		t.Errorf("paste advice still tells the caller to retry after keys: %s", msg)
	}
}

// Return goes only after a check that passed, and the first check's pbErr
// is the caller's.
func TestFinishTypeSubmit(t *testing.T) {
	f := &fakeTypeSteps{checks: []fakeCheck{sameOK}}
	st := TypeStats{Method: "keys"}
	pbErr := errors.New("pasteboard: timeout")
	if _, err := finishType(context.Background(), "doctor", driver.TypeOptions{Submit: true}, pbErr, &st, f.steps(&st)); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.did, "|") != "check keys pasteboard: timeout|return" {
		t.Errorf("did %q", f.did)
	}
	f = &fakeTypeSteps{checks: []fakeCheck{unchanged}}
	st = TypeStats{Method: "keys"}
	if _, err := finishType(context.Background(), "doctor", driver.TypeOptions{Submit: true}, nil, &st, f.steps(&st)); err == nil || !strings.HasSuffix(err.Error(), "Return was not pressed") {
		t.Errorf("err %v", err)
	}
	if f.did[len(f.did)-1] == "return" {
		t.Errorf("did %q", f.did)
	}
}

// Replaced text that leaves the field as before is errAsBefore, with the
// "reads otherwise" message as ever; other text, or appended text, is not.
func TestJudgeTypedAsBefore(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, tc := range []struct {
		name     string
		v        string
		appended bool
		prior    *string
		method   string
		want     bool
	}{
		{"pasted, as before", "abc", false, str("abc"), "paste", true},
		{"keys, as before", "abc", false, str("abc"), "keys", true},
		{"pasted, other text", "abd", false, str("abc"), "paste", false},
		{"prior unknown", "abc", false, nil, "paste", false},
	} {
		checked, _, err := judgeTyped(tc.v, "def", tc.appended, tc.prior, tc.method, nil, "")
		if checked != "different" || !strings.Contains(err.Error(), "reads otherwise") {
			t.Errorf("%s: %s, %v", tc.name, checked, err)
		}
		if errors.Is(err, errAsBefore) != tc.want {
			t.Errorf("%s: errAsBefore %v, want %v", tc.name, !tc.want, tc.want)
		}
	}
}

func TestKeysWhyPasteIgnored(t *testing.T) {
	if got := keysWhy(errPasteIgnored); got != "pasting did not show in the field" {
		t.Errorf("keysWhy = %q", got)
	}
	_, _, err := judgeTyped("Doctor", "doctor", false, nil, "keys", errPasteIgnored, "")
	if err == nil || !strings.Contains(err.Error(), "because pasting did not show in the field") {
		t.Errorf("judgeTyped: %v", err)
	}
}

func TestLogTypeFallback(t *testing.T) {
	var buf bytes.Buffer
	d := &Device{log: slog.New(slog.NewTextHandler(&buf, nil)), info: driver.Info{ID: "phone"}}
	d.logType(TypeStats{Method: "paste", Fallback: "keys", Checked: "shown"}, nil)
	if line := buf.String(); !strings.Contains(line, "fallback=keys") {
		t.Errorf("log %q lacks fallback=keys", line)
	}
}
