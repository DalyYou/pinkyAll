package ios

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/screen"
)

// fakeFocusIO plays a phone for keepFocus: what has focus before and after
// Pinky's tap, and the walks it reads, the last one repeating.
type fakeFocusIO struct {
	before   func(n int) *raxElement // the focus at the nth read before the tap
	after    *raxElement             // the focus after the tap
	reads    [][]raxElement
	complete bool
	focusN   int
	readN    int
	taps     []screen.Point
	tapErr   error
}

func (f *fakeFocusIO) focused(context.Context) (*raxElement, error) {
	if len(f.taps) > 0 {
		return f.after, nil
	}
	f.focusN++
	return f.before(f.focusN), nil
}

func (f *fakeFocusIO) read(context.Context) ([]raxElement, bool, error) {
	if len(f.reads) == 0 {
		return nil, false, errors.New("no read")
	}
	i := min(f.readN, len(f.reads)-1)
	f.readN++
	return f.reads[i], f.complete, nil
}

func (f *fakeFocusIO) display(context.Context) screenInfo {
	return screenInfo{Width: 1125, Height: 2436, Scale: 3}
}

func (f *fakeFocusIO) tap(_ context.Context, p screen.Point) error {
	f.taps = append(f.taps, p)
	return f.tapErr
}

var refocusTestTimes = refocusTiming{
	watch: 30 * time.Millisecond, poll: 5 * time.Millisecond, lostWait: 20 * time.Millisecond,
	hideWait: 40 * time.Millisecond, backWait: 30 * time.Millisecond,
}

const focusPID = 100

// focusApp is the app's own element, 375x812 points: 3 pixels a point on
// fakeFocusIO's screen.
func focusApp() raxElement {
	return raxElement{Object: &axpObject{PID: focusPID, ID: 1, IsApp: true}, Parent: -1, Frame: axpRect{W: 375, H: 812}, HasFrame: true, Visible: true}
}

// focusEditor is a Flutter-like text field at x, y points.
func focusEditor(id uint64, label string, x, y float64) raxElement {
	return raxElement{
		Object: &axpObject{PID: focusPID, ID: id}, Parent: 0, Label: label,
		Frame: axpRect{X: x, Y: y, W: 335, H: 40}, HasFrame: true,
		Type: xcTextField, IsElement: true, Visible: true, Enabled: true,
	}
}

// withKeyboard adds an on-screen keyboard over the bottom 312 points.
func withKeyboard(els []raxElement) []raxElement {
	kb := len(els)
	return append(els,
		raxElement{Object: &axpObject{PID: focusPID, ID: 50}, Parent: 0, Type: xcKeyboard, Frame: axpRect{Y: 500, W: 375, H: 312}, HasFrame: true, Visible: true},
		raxElement{Object: &axpObject{PID: focusPID, ID: 51}, Parent: kb, Type: xcKey, Label: "q", Frame: axpRect{Y: 510, W: 375, H: 300}, HasFrame: true, IsElement: true, Visible: true},
	)
}

func lostFocus(int) *raxElement { return nil }

func TestKeepFocusKept(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 100)
	io := &fakeFocusIO{before: func(int) *raxElement { e := snap; return &e }, complete: true}
	res, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
	if err != nil || res.Outcome != "kept" || res.Tapped {
		t.Fatalf("got %+v, %v; want kept without a tap", res, err)
	}
	if len(io.taps) != 0 || io.readN != 0 {
		t.Errorf("tapped %v and read the screen %d times; want neither", io.taps, io.readN)
	}
	if n := res.note(); n != "" {
		t.Errorf("note %q; want none", n)
	}
}

func TestKeepFocusBackByItself(t *testing.T) {
	// Nothing focused for a moment (the keyboard's process in front), then
	// the editor again: no tap.
	snap := focusEditor(7, "Message", 20, 100)
	io := &fakeFocusIO{before: func(n int) *raxElement {
		if n < 3 {
			return nil
		}
		e := snap
		return &e
	}}
	res, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
	if err != nil || res.Outcome != "back" || len(io.taps) != 0 {
		t.Fatalf("got %+v, %v, taps %v; want back without a tap", res, err, io.taps)
	}
}

func TestKeepFocusTapsSameEditor(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 100)
	// After the keyboard hid, the app rebuilt the field (a new element)
	// 2 points lower, within editorSlack. The first read still shows the
	// keyboard going.
	fresh := focusEditor(9, "Message", 20, 102)
	other := focusEditor(8, "Search", 20, 40)
	io := &fakeFocusIO{
		before:   lostFocus,
		after:    &fresh,
		complete: true,
		reads: [][]raxElement{
			withKeyboard([]raxElement{focusApp(), other, fresh}),
			{focusApp(), other, fresh},
		},
	}
	res, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
	if err != nil {
		t.Fatal(err)
	}
	// The middle of the field as the fresh read has it: x 20..355 and
	// y 102..142 points, 3 pixels a point.
	want := screen.Point{X: 562, Y: 366}
	if len(io.taps) != 1 || io.taps[0] != want {
		t.Fatalf("taps %v; want one at %v", io.taps, want)
	}
	if io.readN < 2 {
		t.Errorf("read the screen %d times; the tap must follow a read without the keyboard", io.readN)
	}
	if !res.Tapped || res.Outcome != "tapped" || res.At != want {
		t.Errorf("got %+v", res)
	}
	n := res.note()
	if !strings.Contains(n, "Pinky tapped the same field once, at 562,366") {
		t.Errorf("note %q does not tell the tap", n)
	}
}

func TestKeepFocusUnconfirmed(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 100)
	cases := []struct {
		name     string
		reads    []raxElement
		complete bool
		why      string
	}{
		{"another label", []raxElement{focusApp(), focusEditor(9, "Reply", 20, 100)}, true, "no element that is confirmed"},
		{"moved up", []raxElement{focusApp(), focusEditor(9, "Message", 20, 90)}, true, "no element that is confirmed"},
		{"moved sideways too", []raxElement{focusApp(), focusEditor(9, "Message", 30, 300)}, true, "no element that is confirmed"},
		{"moved too far", []raxElement{focusApp(), focusEditor(9, "Message", 20, 520)}, true, "no element that is confirmed"},
		{"moved and resized", []raxElement{focusApp(), func() raxElement {
			e := focusEditor(9, "Message", 20, 300)
			e.Frame.H = 80
			return e
		}()}, true, "no element that is confirmed"},
		{"moved, another off the screen", []raxElement{focusApp(), focusEditor(9, "Message", 20, 300), func() raxElement {
			e := focusEditor(10, "Message", 20, 900)
			e.Visible = false
			return e
		}()}, true, "no element that is confirmed"},
		{"moved, walk cut short", []raxElement{focusApp(), focusEditor(9, "Message", 20, 300)}, false, "whole screen"},
		{"another identifier", []raxElement{focusApp(), func() raxElement {
			e := focusEditor(9, "Message", 20, 100)
			e.Ident = "reply"
			return e
		}()}, true, "no element that is confirmed"},
		{"another type", []raxElement{focusApp(), func() raxElement {
			e := focusEditor(9, "Message", 20, 100)
			e.Type = xcButton
			return e
		}()}, true, "no element that is confirmed"},
		{"two alike", []raxElement{focusApp(), focusEditor(9, "Message", 20, 100), focusEditor(10, "Message", 21, 101)}, true, "more than one"},
		{"walk cut short", []raxElement{focusApp(), focusEditor(9, "Message", 20, 100)}, false, "whole screen"},
		{"another app", []raxElement{
			{Object: &axpObject{PID: 200, ID: 1, IsApp: true}, Parent: -1, Frame: axpRect{W: 375, H: 812}, HasFrame: true},
			focusEditor(9, "Message", 20, 100),
		}, true, "another app"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			io := &fakeFocusIO{before: lostFocus, complete: tc.complete, reads: [][]raxElement{tc.reads}}
			res, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
			var re *refocusError
			if !errors.As(err, &re) {
				t.Fatalf("err %v; want a refocusError", err)
			}
			if len(io.taps) != 0 || res.Tapped || re.tapped {
				t.Fatalf("tapped %v; want no tap", io.taps)
			}
			if !strings.Contains(err.Error(), tc.why) || !strings.Contains(err.Error(), "tapped nothing and typed nothing") {
				t.Errorf("error %q; want it to say %q and that nothing was tapped", err, tc.why)
			}
		})
	}
}

// A chat's input bar sits on the keyboard and drops to the bottom, where the
// keyboard was, when it hides (GitHub issue #462).
func TestKeepFocusTapsDroppedEditor(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 450)
	low := focusEditor(7, "Message", 20, 740)
	io := &fakeFocusIO{before: lostFocus, after: &low, complete: true, reads: [][]raxElement{
		withKeyboard([]raxElement{focusApp(), snap}),
		{focusApp(), low},
	}}
	res, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
	if err != nil {
		t.Fatal(err)
	}
	want := screen.Point{X: 562, Y: 2280} // the middle of 740..780 points
	if len(io.taps) != 1 || io.taps[0] != want || res.Outcome != "tapped" {
		t.Fatalf("taps %v, %+v; want one at %v", io.taps, res, want)
	}
	if io.readN != 3 {
		t.Errorf("read the screen %d times, want a second look without the keyboard", io.readN)
	}
}

// Soul's input bar drops and makes room for a button beside it, so its width
// changes too (GitHub issue #462). An element built anew may only narrow a
// little.
func TestKeepFocusTapsResizedEditor(t *testing.T) {
	snap := focusEditor(7, "Text field", 20, 450)
	for _, tc := range []struct {
		id     uint64
		cut, h float64 // off its width, and its height
		taps   int
	}{
		{7, 40, 40, 1}, {7, 200, 60, 1}, // the very same element
		{9, 40, 40, 1}, {9, 100, 40, 0}, {9, -20, 40, 0}, {9, 40, 60, 0},
	} {
		id, taps := tc.id, tc.taps
		low := focusEditor(id, "Text field", 20, 740)
		low.Frame.W -= tc.cut
		low.Frame.H = tc.h
		io := &fakeFocusIO{before: lostFocus, after: &low, complete: true, reads: [][]raxElement{
			withKeyboard([]raxElement{focusApp(), snap}),
			{focusApp(), low},
		}}
		_, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
		if len(io.taps) != taps || (err == nil) != (taps == 1) {
			t.Errorf("%+v: taps %v, err %v", tc, io.taps, err)
		}
		if tc.cut == 40 && taps == 1 && len(io.taps) == 1 && io.taps[0] != (screen.Point{X: 502, Y: 2280}) {
			t.Errorf("tapped %v, want the middle of the narrower field", io.taps[0])
		}
		if taps == 0 && (err == nil || !strings.Contains(err.Error(), "another size or place and is another element")) {
			t.Errorf("err %v does not say why", err)
		}
	}
}

// The very same element passes lower down, but not far from where it was, nor
// off the screen.
func TestKeepFocusSameElement(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 300)
	hidden := focusEditor(7, "Message", 20, 500)
	hidden.Visible = false
	for name, tc := range map[string]struct {
		field raxElement
		taps  int
	}{
		"lower":        {focusEditor(7, "Message", 20, 500), 1},
		"higher":       {focusEditor(7, "Message", 20, 200), 0},
		"too far":      {focusEditor(7, "Message", 20, 740), 0},
		"not visible":  {hidden, 0},
		"now a search": {focusEditor(7, "Search", 20, 500), 0},
	} {
		io := &fakeFocusIO{before: lostFocus, after: &tc.field, complete: true, reads: [][]raxElement{{focusApp(), tc.field}}}
		_, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
		if len(io.taps) != tc.taps || (err == nil) != (tc.taps == 1) {
			t.Errorf("%s: taps %v, err %v; want %d taps", name, io.taps, err, tc.taps)
		}
	}
}

// A form's list may reload when the field loses its focus, and show another
// field in the view that had it: its ID does not make it the same field.
func TestKeepFocusReusedView(t *testing.T) {
	for _, label := range []string{"", "Text field"} {
		snap := focusEditor(7, label, 20, 300)
		b := focusEditor(7, label, 20, 420)
		io := &fakeFocusIO{before: lostFocus, after: &b, complete: true, reads: [][]raxElement{{focusApp(), focusEditor(8, label, 20, 360), b}}}
		_, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
		if len(io.taps) != 0 || err == nil || !strings.Contains(err.Error(), "more than one is like it") {
			t.Errorf("label %q: taps %v, err %v; want no tap", label, io.taps, err)
		}
	}
}

// A bar still dropping, or not dropped yet, is tapped once it stands still;
// one that never does is not.
func TestKeepFocusWaitsForTheBar(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 450)
	at := func(y float64) []raxElement { return []raxElement{focusApp(), focusEditor(7, "Message", 20, y)} }
	low := focusEditor(7, "Message", 20, 740)
	io := &fakeFocusIO{before: lostFocus, after: &low, complete: true, reads: [][]raxElement{at(450), at(600), at(740)}}
	if _, err := keepFocus(context.Background(), io, &snap, refocusTestTimes); err != nil || len(io.taps) != 1 || io.taps[0].Y != 2280 {
		t.Errorf("taps %v, err %v; want one where the bar stopped", io.taps, err)
	}
	var reads [][]raxElement
	for i := range 100 {
		reads = append(reads, at(500+float64(i%2)*50))
	}
	io = &fakeFocusIO{before: lostFocus, after: &low, complete: true, reads: reads}
	if _, err := keepFocus(context.Background(), io, &snap, refocusTestTimes); len(io.taps) != 0 || err == nil || !strings.Contains(err.Error(), "still moving") {
		t.Errorf("taps %v, err %v; want none for a bar that keeps moving", io.taps, err)
	}
}

// Without an identifier and a label, a moved field must be the same element.
func TestKeepFocusDroppedUnlabeled(t *testing.T) {
	snap := focusEditor(7, "", 20, 450)
	for id, taps := range map[uint64]int{7: 1, 9: 0} {
		low := focusEditor(id, "", 20, 740)
		io := &fakeFocusIO{before: lostFocus, after: &low, complete: true, reads: [][]raxElement{{focusApp(), low}}}
		_, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
		if len(io.taps) != taps || (err == nil) != (taps == 1) {
			t.Errorf("element %d: taps %v, err %v; want %d taps", id, io.taps, err, taps)
		}
	}
}

// The bar may move again as it takes focus: the element Pinky tapped still
// counts, another one like it does not.
func TestKeepFocusMovesAfterTap(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 450)
	for id, ok := range map[uint64]bool{7: true, 9: false} {
		after := focusEditor(id, "Message", 20, 690)
		io := &fakeFocusIO{before: lostFocus, after: &after, complete: true,
			reads: [][]raxElement{{focusApp(), focusEditor(7, "Message", 20, 740)}}}
		res, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
		if len(io.taps) != 1 || (err == nil) != ok || (res.Outcome == "tapped") != ok {
			t.Errorf("focus on element %d: taps %v, %+v, err %v", id, io.taps, res, err)
		}
	}
}

// A keyboard that comes back gets no tap.
func TestKeepFocusDroppedEditorUnsteady(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 450)
	mid, low := focusEditor(7, "Message", 20, 600), focusEditor(7, "Message", 20, 740)
	for _, tc := range []struct {
		first, second []raxElement
		why           string
	}{
		{[]raxElement{focusApp(), mid}, withKeyboard([]raxElement{focusApp(), mid}), "came back"},
	} {
		why := tc.why
		io := &fakeFocusIO{before: lostFocus, after: &low, complete: true, reads: [][]raxElement{tc.first, tc.second}}
		_, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
		if len(io.taps) != 0 || err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: taps %v, err %v", why, io.taps, err)
		}
	}
}

func TestKeepFocusOneTapOnly(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 100)
	for _, tc := range []struct {
		name  string
		after *raxElement
		why   string
	}{
		{"no focus", nil, "still has no focus"},
		{"another field", func() *raxElement { e := focusEditor(8, "Search", 20, 40); return &e }(), "another element"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			io := &fakeFocusIO{before: lostFocus, after: tc.after, complete: true,
				reads: [][]raxElement{{focusApp(), focusEditor(9, "Message", 20, 100)}}}
			res, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
			var re *refocusError
			if !errors.As(err, &re) || !re.tapped {
				t.Fatalf("err %v; want a refocusError after the tap", err)
			}
			if len(io.taps) != 1 {
				t.Fatalf("taps %v; want exactly one", io.taps)
			}
			if !res.Tapped || res.Outcome != "failed" {
				t.Errorf("got %+v", res)
			}
			msg := err.Error()
			if !strings.Contains(msg, "tapped the same field once, at 562,360") || !strings.Contains(msg, tc.why) || !strings.Contains(msg, "typed nothing") {
				t.Errorf("error %q does not tell the tap and why", msg)
			}
		})
	}
}

func TestKeepFocusNotInKeyboard(t *testing.T) {
	// The field sits low on the screen, where the keyboard was while it
	// hid: the read without the keyboard has it in the same place, but
	// Pinky taps nothing there.
	snap := focusEditor(7, "Message", 20, 600)
	io := &fakeFocusIO{before: lostFocus, complete: true, reads: [][]raxElement{
		withKeyboard([]raxElement{focusApp(), focusEditor(9, "Message", 20, 600)}),
		{focusApp(), focusEditor(9, "Message", 20, 600)},
	}}
	_, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
	if len(io.taps) != 0 {
		t.Fatalf("taps %v; want none inside the keyboard's area", io.taps)
	}
	if err == nil || !strings.Contains(err.Error(), "where the keyboard was") {
		t.Errorf("err %v; want one that says the field lies where the keyboard was", err)
	}
}

func TestKeepFocusKeyboardStays(t *testing.T) {
	snap := focusEditor(7, "Message", 20, 100)
	io := &fakeFocusIO{before: lostFocus, complete: true, reads: [][]raxElement{
		withKeyboard([]raxElement{focusApp(), focusEditor(9, "Message", 20, 100)}),
	}}
	_, err := keepFocus(context.Background(), io, &snap, refocusTestTimes)
	if len(io.taps) != 0 || err == nil || !strings.Contains(err.Error(), "still showing") {
		t.Fatalf("taps %v, err %v; want no tap and an error", io.taps, err)
	}
}

func TestKeepFocusNoEditor(t *testing.T) {
	io := &fakeFocusIO{before: lostFocus}
	res, err := keepFocus(context.Background(), io, nil, refocusTestTimes)
	if err != nil || res != (refocusResult{}) || len(io.taps) != 0 || io.focusN != 0 {
		t.Fatalf("got %+v, %v; want nothing done", res, err)
	}
}

func TestTellRefocus(t *testing.T) {
	tapped := refocusResult{Outcome: "tapped", Tapped: true, At: screen.Point{X: 562, Y: 360}}
	const told = "Pinky tapped the same field once, at 562,360"

	note, err := tellRefocus(tapped, "The field hides its text, so Pinky could not check what was typed.", nil)
	if err != nil || !strings.HasPrefix(note, "The field lost focus") || !strings.Contains(note, told) || !strings.HasSuffix(note, "what was typed.") {
		t.Errorf("note %q, err %v; want the tap told before the note", note, err)
	}
	note, err = tellRefocus(tapped, "", errors.New("type: the field reads otherwise"))
	if err == nil || !strings.Contains(err.Error(), told) || !strings.HasPrefix(err.Error(), "type: the field reads otherwise") {
		t.Errorf("err %v; want the tap told in it", err)
	}
	re := &refocusError{tapped: true, at: tapped.At, why: "the field still has no focus"}
	if _, err = tellRefocus(tapped, "", re); err != re {
		t.Errorf("err %v; a refocusError tells the tap itself", err)
	}
	if note, err = tellRefocus(refocusResult{Outcome: "kept"}, "n", nil); note != "n" || err != nil {
		t.Errorf("without a tap: %q, %v", note, err)
	}
}
