package ios

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/screen"
)

// Giving a field its focus back after the virtual keyboard took it (GitHub
// issues #310, #76, #65; pull request #241).
//
// Type attaches Pinky's virtual keyboard, and while a hardware keyboard is
// attached iOS hides the on-screen one. UIKit's own text fields keep their
// focus through that, but Flutter's and other apps' own editors give it up
// when the on-screen keyboard hides, so Type found nothing focused and the
// text went nowhere, call after call.
//
// So Type reads the focused editor first (focusSnap), attaches the keyboard
// (attachKeyboard), and watches the focus for a moment (keepFocus). If the
// editor lost it, Pinky gives it back with one tap, under strict rules:
//
//   - The screen is read again after the on-screen keyboard has hidden, and
//     only that read decides where to tap. No point remembered from an
//     earlier tap or read is ever tapped.
//   - The element tapped must be the same editor: the same process, type,
//     accessibility role, identifier and label, and a frame within
//     editorSlack points of the one it had before, and no other element of
//     that read may match too (sameEditor). A walk cut short cannot show
//     that no other matches, so it confirms nothing.
//   - A chat's input bar sits on the on-screen keyboard and drops when it
//     hides (issue #462). An editor that only moved down, by at most half
//     the screen, counts as the same when no other element of that read, on
//     the screen or off it, has its type, role, identifier and label
//     (movedEditor). One without an identifier and a label must be the very
//     same element (its ID). The very same element may change its left
//     edge and size too, as when a button appears beside it (Soul).
//   - Two reads in a row must find the editor at the same place, moved or
//     not: a bar about to drop would leave the tap to what lies under it.
//   - Nothing inside the keyboard is tapped: not its keys, and not where any
//     read of this attempt saw the keyboard, except an editor that dropped
//     there once the keyboard had gone.
//   - One tap at most. When focus is not back on that editor after it, or no
//     editor was confirmed, Type types nothing and says why (refocusError).
//   - The tap is told: in Type's note when typing went on, and in the error
//     when it did not.
//
// Pinky never pastes through the edit menu (pull request #241's second
// stage): finding the menu needs long presses at places no fresh read
// confirms.

// editorSlack is how far, in points, each of the editor's frame's edges may
// lie from where they were before the keyboard was attached.
const editorSlack = 3.0

// editorNarrowed is the share of its width that an editor built anew must
// keep where it moved to (movedEditor).
const editorNarrowed = 0.75

// refocusTiming bounds keepFocus's waits; tests shorten them.
type refocusTiming struct {
	watch    time.Duration // how long to watch the focus after attaching the keyboard
	poll     time.Duration // between reads
	lostWait time.Duration // how long nothing must have focus before it counts as lost
	hideWait time.Duration // for the on-screen keyboard to hide
	backWait time.Duration // for focus to come back after the tap
}

// The on-screen keyboard hides in about 0.25 s after the keyboard attaches,
// which ensureKeyboard's 300 ms wait mostly covers, and an editor gives up
// its focus when it has hidden: watching 0.4 s more covers that. A focused
// element may read as nothing for a moment while the keyboard goes (the app
// in front reads as the keyboard's process, see checkTyped), so focus counts
// as lost only after pasteConfirm without one.
var refocusTimes = refocusTiming{
	watch:    400 * time.Millisecond,
	poll:     100 * time.Millisecond,
	lostWait: pasteConfirm,
	hideWait: 2 * time.Second,
	backWait: time.Second,
}

// focusIO is what keepFocus reads and does on the phone; the device's is
// deviceFocusIO, tests fake it.
type focusIO interface {
	// focused returns the focused element of the app in front, read
	// fresh, or nil without an error when nothing has focus.
	focused(ctx context.Context) (*raxElement, error)
	// read walks the app in front, fresh: complete is false when the walk
	// was cut short.
	read(ctx context.Context) (els []raxElement, complete bool, err error)
	// display describes the screen the right way up.
	display(ctx context.Context) screenInfo
	// tap taps once at p, in screen pixels.
	tap(ctx context.Context, p screen.Point) error
}

// refocusResult is how keepFocus went.
type refocusResult struct {
	// Outcome is TypeStats.Refocus: "" when no editor had focus before or
	// the focus could not be read, "kept", "back" (it came back by
	// itself), "tapped" (Pinky tapped the editor and it took focus again),
	// "failed".
	Outcome string
	Tapped  bool         // Pinky tapped (or began to tap) the editor
	At      screen.Point // where, in screen pixels
}

// note is what Type's result says about Pinky's own tap, "" without one.
func (r refocusResult) note() string {
	if !r.Tapped {
		return ""
	}
	return fmt.Sprintf("The field lost focus when Pinky attached its keyboard (which hides the on-screen keyboard), so Pinky tapped the same field once, at %d,%d, to give it focus back before typing.", r.At.X, r.At.Y)
}

// tellRefocus adds Pinky's own tap of ref, if it made one, to what Type
// returns: to the note when Type returns no error, else to the error, as
// the gateway drops the note of a call that failed. A refocusError tells
// the tap itself.
func tellRefocus(ref refocusResult, note string, err error) (string, error) {
	n := ref.note()
	if n == "" {
		return note, err
	}
	var re *refocusError
	switch {
	case err == nil:
		note = strings.TrimSpace(n + " " + note)
	case !errors.As(err, &re):
		err = fmt.Errorf("%w. (%s)", err, n)
	}
	return note, err
}

// refocusError is Type's error when the focused editor lost its focus to
// the virtual keyboard and Pinky could not give it back. Nothing was typed.
type refocusError struct {
	tapped bool
	at     screen.Point
	why    string
}

func (e *refocusError) Error() string {
	var b strings.Builder
	b.WriteString("type: the field had focus before typing and lost it when Pinky attached its keyboard, which hides the on-screen keyboard (some apps' own fields give up focus then). ")
	if e.tapped {
		fmt.Fprintf(&b, "Pinky tapped the same field once, at %d,%d, to give it focus back, but %s, so it typed nothing and tapped no more. ", e.at.X, e.at.Y, e.why)
	} else {
		fmt.Fprintf(&b, "Pinky tapped nothing and typed nothing: %s. ", e.why)
	}
	b.WriteString("Look at the screen; typing again will most likely fail the same way, so tap the field to bring back the on-screen keyboard and enter the text by tapping its keys")
	return b.String()
}

// keepFocus makes sure the editor snap described (read before the virtual
// keyboard was attached; nil when nothing had focus) still has focus now
// that the keyboard is attached, tapping it once if it lost it, under the
// rules at the top of this file. Callers hold inputMu.
func keepFocus(ctx context.Context, io focusIO, snap *raxElement, tm refocusTiming) (refocusResult, error) {
	if snap == nil {
		return refocusResult{}, nil
	}
	c := context.WithoutCancel(ctx) // reads cut short break the session (focusedField)
	// Watch the focus while the on-screen keyboard hides.
	lost := false
	for deadline := time.Now().Add(tm.watch); ; {
		el, err := io.focused(c)
		if err != nil {
			return refocusResult{}, nil // cannot tell: checkTyped reads the field afterwards
		}
		if el == nil {
			lost = true
			break
		}
		if !time.Now().Before(deadline) {
			return refocusResult{Outcome: "kept"}, nil
		}
		if err := sleepCtx(ctx, tm.poll); err != nil {
			return refocusResult{}, err
		}
	}
	// Nothing has focus. Read again for a while before concluding.
	for deadline := time.Now().Add(tm.lostWait); lost && time.Now().Before(deadline); {
		if err := sleepCtx(ctx, tm.poll); err != nil {
			return refocusResult{}, err
		}
		el, err := io.focused(c)
		if err != nil {
			return refocusResult{Outcome: "failed"}, &refocusError{why: "Pinky could not read the screen after that"}
		}
		lost = el == nil
	}
	if !lost {
		return refocusResult{Outcome: "back"}, nil
	}
	// Read the screen once the on-screen keyboard has hidden: only that
	// read decides what to tap. Where any read saw the keyboard stays out.
	var (
		els      []raxElement
		complete bool
		si       screenInfo
		kbSeen   []screen.Rect
	)
	for deadline := time.Now().Add(tm.hideWait); ; {
		si = io.display(c)
		var err error
		if els, complete, err = io.read(c); err != nil {
			return refocusResult{Outcome: "failed"}, &refocusError{why: fmt.Sprintf("Pinky could not read the screen after that (%v)", err)}
		}
		shown, kb := keyboardShown(els, si)
		if !kb.Empty() {
			kbSeen = append(kbSeen, kb)
		}
		if !shown {
			break
		}
		if !time.Now().Before(deadline) {
			return refocusResult{Outcome: "failed"}, &refocusError{why: "the on-screen keyboard was still showing, so Pinky could not read the screen without it"}
		}
		if err := sleepCtx(ctx, tm.poll); err != nil {
			return refocusResult{}, err
		}
	}
	// Focus may have come back while the screen was read.
	if el, err := io.focused(c); err == nil && el != nil {
		return refocusResult{Outcome: "back"}, nil
	}
	cand, at, why := sameEditor(els, complete, *snap, si, kbSeen)
	if why != "" {
		return refocusResult{Outcome: "failed"}, &refocusError{why: why}
	}
	// A bar may be about to drop, or still be dropping: tap the editor only
	// where the next read finds it again.
	for deadline := time.Now().Add(tm.hideWait); ; {
		if err := sleepCtx(ctx, tm.poll); err != nil {
			return refocusResult{}, err
		}
		si = io.display(c)
		els, complete, err := io.read(c)
		if err != nil {
			return refocusResult{Outcome: "failed"}, &refocusError{why: fmt.Sprintf("Pinky could not read the screen after that (%v)", err)}
		}
		if shown, _ := keyboardShown(els, si); shown {
			return refocusResult{Outcome: "failed"}, &refocusError{why: "the on-screen keyboard came back"}
		}
		last := cand
		if cand, at, why = sameEditor(els, complete, *snap, si, kbSeen); why != "" {
			return refocusResult{Outcome: "failed"}, &refocusError{why: why}
		}
		if sameEditorElement(cand, last) {
			break
		}
		if !time.Now().Before(deadline) {
			return refocusResult{Outcome: "failed"}, &refocusError{why: "the field was still moving"}
		}
	}
	if el, err := io.focused(c); err == nil && el != nil {
		return refocusResult{Outcome: "back"}, nil
	}
	res := refocusResult{Outcome: "failed", Tapped: true, At: at}
	if err := io.tap(ctx, at); err != nil {
		return res, &refocusError{tapped: true, at: at, why: fmt.Sprintf("the tap failed (%v)", err)}
	}
	// Wait for the focus, on that editor and no other.
	for deadline := time.Now().Add(tm.backWait); ; {
		if err := sleepCtx(ctx, tm.poll); err != nil {
			return res, err
		}
		el, err := io.focused(c)
		if err == nil && el != nil {
			// The bar may move again as it takes focus: the very element
			// tapped counts wherever it is.
			if !sameEditorElement(*el, cand) && !(sameEditorKind(*el, cand) && el.Object.ID == cand.Object.ID) {
				return res, &refocusError{tapped: true, at: at, why: "focus went to another element"}
			}
			res.Outcome = "tapped"
			return res, nil
		}
		if !time.Now().Before(deadline) {
			if err != nil {
				return res, &refocusError{tapped: true, at: at, why: fmt.Sprintf("Pinky could not read the focus afterwards (%v)", err)}
			}
			return res, &refocusError{tapped: true, at: at, why: "the field still has no focus"}
		}
	}
}

// keyboardShown reports whether a walk shows an on-screen keyboard, and
// the box of its keys in screen pixels (empty when none could be placed),
// as an observation tells them (raxScreenElements).
func keyboardShown(els []raxElement, si screenInfo) (bool, screen.Rect) {
	if len(els) == 0 || els[0].Object == nil {
		return false, screen.Rect{}
	}
	scale := raxScale(els[0], si)
	_, shown, kb := raxScreenElements(turnRaxFrames(els, si, scale), scale, si.Width, si.Height, "")
	return shown, kb
}

// sameEditor finds, in a walk read after the on-screen keyboard hid, the
// one element that is the editor snap described: it returns the element
// and the middle of its frame in screen pixels, or why none is confirmed.
// complete says the walk was not cut short; kbSeen are where the keyboard
// was seen, in screen pixels.
func sameEditor(els []raxElement, complete bool, snap raxElement, si screenInfo, kbSeen []screen.Rect) (raxElement, screen.Point, string) {
	switch {
	case len(els) == 0 || els[0].Object == nil:
		return raxElement{}, screen.Point{}, "Pinky could not read the screen after that"
	case !complete:
		return raxElement{}, screen.Point{}, "Pinky could not read the whole screen, so it could not confirm the field"
	case snap.Object == nil || els[0].Object.PID != snap.Object.PID:
		return raxElement{}, screen.Point{}, "another app is in front now"
	case !snap.HasFrame || snap.Frame.W <= 0 || snap.Frame.H <= 0:
		return raxElement{}, screen.Point{}, "the field had no frame to confirm it by"
	}
	scale := raxScale(els[0], si)
	turned := turnRaxFrames(els, si, scale)
	sysKeys := systemKeys(els)
	inKeyboard := make([]bool, len(els))
	found := -1
	for i, e := range els {
		if p := e.Parent; p > 0 && p < i {
			inKeyboard[i] = inKeyboard[p]
		}
		if e.Type == xcKeyboard {
			inKeyboard[i] = true
		}
		if i == 0 || inKeyboard[i] || sysKeys[i] || e.Type == xcKey || e.Traits&traitKeyboardKey != 0 {
			continue
		}
		if !e.Visible || !sameEditorElement(e, snap) {
			continue
		}
		if found >= 0 {
			return raxElement{}, screen.Point{}, "more than one element on the screen looks like the field"
		}
		found = i
	}
	moved, hint := false, ""
	if found < 0 {
		found, hint = movedEditor(els, snap)
		moved = found >= 0 && !inKeyboard[found]
	}
	if found < 0 || inKeyboard[found] {
		return raxElement{}, screen.Point{}, "the screen shows no element that is confirmed to be the same field (the same kind, identifier and label, where it was)" + hint
	}
	r := pixelRect(turned[found].Frame, scale, si.Width, si.Height)
	if r.Empty() {
		return raxElement{}, screen.Point{}, "the field is not on the screen"
	}
	for _, kb := range kbSeen {
		// One that moved dropped to where the keyboard was; this read shows
		// no keyboard.
		if !moved && !intersect(r, kb).Empty() {
			return raxElement{}, screen.Point{}, "the field lies where the keyboard was"
		}
	}
	return els[found], r.Center(), ""
}

// movedEditor finds the editor snap described where it moved down to when
// the on-screen keyboard hid, lower by at most half the app's height. It
// returns -1 when there is none, and what to add to the error when there
// was one like it.
//
// It must be the only one of its kind, on the screen or not: position no
// longer tells them apart, nor does the ID, as a list that reloads when
// editing ends may show another field in the same view.
//
// The very same element (its ID) may have another left edge and size too:
// Soul's input bar makes room for a button once the keyboard is gone.
// Another element, as when the app built the field anew, must have the same
// height, lie between the old left and right edges with at least
// editorNarrowed of the old width, and have an identifier or a label.
func movedEditor(els []raxElement, snap raxElement) (int, string) {
	found, alike := -1, 0
	for i, e := range els {
		if i == 0 || !sameEditorKind(e, snap) {
			continue
		}
		alike++
		found = i
	}
	if found < 0 {
		return -1, ""
	}
	e := els[found]
	same := e.Object.ID == snap.Object.ID
	switch {
	case alike > 1:
		return -1, "; more than one is like it"
	case !e.Visible || !e.HasFrame || e.Frame.W <= 0 || e.Frame.H <= 0 || !els[0].HasFrame:
		return -1, "; one like it is not on the screen"
	case !same && snap.Ident == "" && strings.TrimSpace(snap.Label) == "":
		return -1, "; one like it has no name and is another element"
	}
	within := func(a, b float64) bool { return math.Abs(a-b) <= editorSlack }
	f, g := e.Frame, snap.Frame
	down := f.Y - g.Y
	switch {
	case down < -editorSlack || down > els[0].Frame.H/2:
		return -1, "; one like it is too far from there"
	case !same && (down <= 0 || !within(f.H, g.H) || f.X < g.X-editorSlack || f.X+f.W > g.X+g.W+editorSlack || f.W < g.W*editorNarrowed-editorSlack):
		return -1, "; one like it has another size or place and is another element"
	}
	return found, ""
}

// sameEditorElement reports whether e is the element want describes, read
// again: the same kind (sameEditorKind), and a frame whose edges lie within
// editorSlack points of want's.
func sameEditorElement(e, want raxElement) bool {
	if !sameEditorKind(e, want) || !e.HasFrame || !want.HasFrame {
		return false
	}
	within := func(a, b float64) bool { return math.Abs(a-b) <= editorSlack }
	f, g := e.Frame, want.Frame
	return within(f.X, g.X) && within(f.Y, g.Y) && within(f.X+f.W, g.X+g.W) && within(f.Y+f.H, g.Y+g.H)
}

// sameEditorKind reports whether e has want's process, element type,
// accessibility role, identifier and label. Values and traits are not
// compared: they change with the text and the focus.
func sameEditorKind(e, want raxElement) bool {
	if e.Object == nil || want.Object == nil || e.Object.PID != want.Object.PID {
		return false
	}
	if e.Type != want.Type || e.AXRole != want.AXRole || e.Ident != want.Ident {
		return false
	}
	return strings.TrimSpace(e.Label) == strings.TrimSpace(want.Label)
}

// deviceFocusIO is focusIO on the phone, through remoteAXService. Callers
// hold inputMu.
type deviceFocusIO struct {
	d   *Device
	rax *raxSession
}

func (f deviceFocusIO) focused(ctx context.Context) (*raxElement, error) {
	o, err := f.rax.focusedElement(ctx)
	if err != nil || o == nil {
		return nil, err
	}
	e, err := f.rax.element(ctx, o)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// errRefocusSpringBoard: SpringBoard's frames may be in another frame than
// an app's (axframes.go), so its fields are not tapped this way. Its own
// fields keep their focus anyway.
var errRefocusSpringBoard = errors.New("the home screen is in front")

// errRefocusWindow: only a picture tells where a window is (axwindow.go),
// and this read takes none.
var errRefocusWindow = errors.New("the app is in a window, and Pinky could not tell where on the screen it is")

func (f deviceFocusIO) read(ctx context.Context) ([]raxElement, bool, error) {
	lim := f.d.walkLimits()
	wctx, cancel := context.WithTimeout(ctx, lim.Budget+raxRequestTimeout)
	defer cancel()
	els, complete, err := f.rax.walk(wctx, lim)
	if err != nil {
		return nil, false, err
	}
	if len(els) > 0 && els[0].Object != nil {
		if app, ok := f.d.appForPID(ctx, uint64(els[0].Object.PID)); ok && app.ID == springBoard {
			return nil, false, errRefocusSpringBoard
		}
		f.d.mu.Lock()
		windowed := f.d.windowPID == els[0].Object.PID && f.d.window != windowNone
		f.d.mu.Unlock()
		if windowed {
			return nil, false, errRefocusWindow
		}
	}
	return els, complete, nil
}

func (f deviceFocusIO) display(ctx context.Context) screenInfo {
	return f.d.freshDisplay(ctx).upright()
}

func (f deviceFocusIO) tap(ctx context.Context, p screen.Point) error {
	return f.d.strokesLocked(ctx, tapStrokes(p, 1), 0, nil)
}

// element reads o's attributes as a walk does.
func (s *raxSession) element(ctx context.Context, o *axpObject) (raxElement, error) {
	r, err := s.request(ctx, axpRequest{
		Type: axpReqAttributes, Client: raxClientType, Object: o,
		Params: map[string]any{"attributes": raxWalkAttrs},
	})
	if err != nil {
		return raxElement{}, err
	}
	ad, _ := r.Result.(axpDict)
	e, _ := raxElementFrom(o, ad, -1, 0)
	return e, nil
}

// attachKeyboard reads the focused editor, attaches the virtual keyboard
// and makes sure the editor kept its focus (keepFocus), before Type presses
// any key. Without remoteAXService it only attaches the keyboard: typing
// then goes on as before, and checkTyped judges it. st.Before says what the
// first read found. Callers hold inputMu.
func (d *Device) attachKeyboard(ctx context.Context, st *TypeStats) (refocusResult, error) {
	var snap *raxElement
	var io focusIO
	if rax, err := d.raxNow(); err == nil {
		dio := deviceFocusIO{d: d, rax: rax}
		io = dio
		switch e, err := dio.focused(context.WithoutCancel(ctx)); {
		case err != nil:
			st.Before = "unreadable"
		case e == nil:
			st.Before = "none"
			if d.typing != nil && d.typing.keyboard {
				st.Before = "none, keyboard showing"
			}
		default:
			st.Before = "field"
			snap = e
		}
	}
	h, err := d.waitInput(ctx)
	if err != nil {
		return refocusResult{}, err
	}
	if _, err := h.ensureKeyboard(ctx); err != nil {
		return refocusResult{}, err
	}
	if snap == nil {
		return refocusResult{}, nil
	}
	res, err := keepFocus(ctx, io, snap, refocusTimes)
	if res.Tapped || err != nil {
		d.log.Info("iphone: field lost focus to the virtual keyboard", "device", d.info.ID,
			"outcome", res.Outcome, "tapped", res.Tapped, "err", err)
	}
	return res, err
}
