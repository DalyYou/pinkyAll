package ios

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// XCUIElementType values (XCTest), as the AutomationType attribute gives them.
const (
	xcOther           = 1
	xcButton          = 9
	xcRadioButton     = 10
	xcCheckBox        = 12
	xcPopUpButton     = 14
	xcMenuButton      = 16
	xcToolbarButton   = 17
	xcKeyboard        = 19
	xcKey             = 20
	xcTabBar          = 22
	xcTable           = 26
	xcCollectionView  = 32
	xcSwitch          = 40
	xcToggle          = 41
	xcLink            = 42
	xcImage           = 43
	xcIcon            = 44
	xcSearchField     = 45
	xcScrollView      = 46
	xcStaticText      = 48
	xcTextField       = 49
	xcSecureTextField = 50
	xcTextView        = 52
	xcMenuItem        = 54
	xcIncrementArrow  = 59
	xcDecrementArrow  = 60
	xcCell            = 75
	xcTab             = 80
)

// raxRecheckFailures is how long a phone whose remoteAXService failed is
// left on the inspector path before Observe tries the service again. On the
// phone itself (tunnelOnly) there is no inspector to be left on: every read
// tries again.
const raxRecheckFailures = 30 * time.Second

// After a web page, the inspector may answer but have no way to name
// the app (observeInspector). Give the first silent handshake one earlier
// retry in that case. With the 5 s handshake that spaces attempts by
// 15 s. A second timeout goes back to the usual 30 s hold.
const raxWebRetry = 10 * time.Second

// Each failed handshake has its own record. An overlapping read can
// shorten the hold only for the timeout it saw. axMu guards hold.
type raxDialTimeout struct {
	error
	first bool
	hold  time.Duration
}

func (e *raxDialTimeout) Unwrap() error { return e.error }

// raxRetryError tells the recorder when another read can actually ask
// remoteAXService again, preserving the original read error.
type raxRetryError struct {
	cause error
	wait  time.Duration
}

func (e *raxRetryError) Error() string {
	return fmt.Sprintf("%v. Pinky will try the connection again on a later read (next in %d seconds).",
		e.cause, (e.wait+time.Second-1)/time.Second)
}

func (e *raxRetryError) Unwrap() error             { return e.cause }
func (e *raxRetryError) RetryAfter() time.Duration { return e.wait }

// retryDial gives the first timed-out handshake one earlier retry when
// the inspector could not name the app after a web page, or when it got
// no answer to the first requests of a walk either. In the latter case
// give the daemon a full stuckRetry after the walk. Never postpone a
// retry another read already arranged.
func (d *Device) retryDial(dial, cause error) error {
	timeout, ok := dial.(*raxDialTimeout)
	if !ok {
		return cause
	}
	d.axMu.Lock()
	defer d.axMu.Unlock()
	if d.raxErr != timeout {
		return cause
	}
	if timeout.first {
		hold := raxWebRetry
		if errors.Is(cause, errAXWalk) {
			hold = time.Since(d.raxFailedAt) + stuckRetry
		}
		timeout.hold = min(timeout.hold, hold)
	}
	wait := time.Until(d.raxFailedAt.Add(timeout.hold))
	if wait <= 0 {
		return cause
	}
	return &raxRetryError{cause: cause, wait: wait}
}

// tunnelOnly reports whether the device was opened over the tunnel alone
// (OpenOverTunnel): Pinky runs on the phone itself, with no usbmuxd and so
// no inspector.
func (d *Device) tunnelOnly() bool {
	l := d.cur()
	return l != nil && l.tunnelOnly
}

// raxLimits bound one walk over remoteAXService.
var raxLimits = walkLimits{MaxElements: 400, Budget: 6 * time.Second}

// raxLimitsWiFi bound one walk over Wi-Fi, where each of its requests (one
// per node, one after the other) takes tens of milliseconds instead of a
// few, and more in a session that just started, while the app builds its
// accessibility tree: on an iPad Pro 11-inch the first read of a new
// session over Wi-Fi gave 5 to 17 of the 19 elements Settings showed, cut
// at 4 s, and later reads of the same session all 19 in about 2 s
// (2026-11-08).
var raxLimitsWiFi = walkLimits{MaxElements: 400, Budget: 8 * time.Second}

// walkLimits returns the bounds of a walk over remoteAXService on this
// phone's connection.
func (d *Device) walkLimits() walkLimits {
	if d.info.Connection == "wifi" {
		return raxLimitsWiFi
	}
	return raxLimits
}

// raxReady returns the remote accessibility session, connecting on first
// use. A phone that refused it is asked again only after a while, so every
// Observe on it does not pay for a failed connection, except on the phone
// itself (tunnelOnly), where nothing else can read the screen: there every
// call asks again, and waits longer for the first answer.
//
// The dial holds raxDialMu, not axMu: on the phone it may wait 15 s, and
// what looks at the sessions (settling, typing, the inspector's reads)
// should not wait behind it.
func (d *Device) raxReady(ctx context.Context) (*raxSession, error) {
	onPhone := d.tunnelOnly()
	if s, err, ok := d.raxHeld(onPhone); ok {
		return s, err
	}
	d.raxDialMu.Lock()
	defer d.raxDialMu.Unlock()
	// Another call may have dialed meanwhile.
	if s, err, ok := d.raxHeld(onPhone); ok {
		return s, err
	}
	d.mu.Lock()
	closed := d.closed
	d.mu.Unlock()
	if closed {
		return nil, fmt.Errorf("device closed: %w", driver.ErrOffline)
	}
	wait := raxAnswerWait
	if onPhone {
		wait = raxAnswerWaitTunnel
	}
	start := time.Now()
	var s *raxSession
	var err error
	if d.raxDialFn != nil {
		s, err = d.raxDialFn(ctx, wait)
	} else {
		s, err = dialRAX(ctx, d.link().entry, wait)
	}
	d.axMu.Lock()
	if err != nil {
		if ctx.Err() == nil {
			if !onPhone && errors.Is(err, errRAXTimeout) {
				_, repeated := d.raxErr.(*raxDialTimeout)
				err = &raxDialTimeout{error: err, first: !repeated, hold: raxRecheckFailures}
			}
			d.raxErr, d.raxFailedAt = err, time.Now()
		}
		if onPhone {
			d.log.Warn("iphone: remoteAXService did not connect", "device", d.info.ID,
				"after", time.Since(start).Round(time.Millisecond), "err", err)
		}
		d.axMu.Unlock()
		return nil, err
	}
	d.mu.Lock()
	closed = d.closed
	d.mu.Unlock()
	if closed {
		d.axMu.Unlock()
		// Closed during the dial: Close did not see this session. Its
		// goodbye waits for the phone, so not under axMu, as in Close.
		s.Close()
		return nil, fmt.Errorf("device closed: %w", driver.ErrOffline)
	}
	if onPhone {
		d.log.Info("iphone: remoteAXService connected", "device", d.info.ID, "in", time.Since(start).Round(time.Millisecond))
	}
	d.rax, d.raxErr = s, nil
	d.axMu.Unlock()
	return s, nil
}

// raxHeld is the session raxReady has, or the recent failure it repeats
// without dialing; ok is false when it should dial. A session that ended
// is dropped, and closed after axMu.
func (d *Device) raxHeld(onPhone bool) (s *raxSession, err error, ok bool) {
	d.axMu.Lock()
	var dead *raxSession
	if s = d.rax; s != nil && !s.alive() {
		dead, s, d.rax = s, nil, nil
	}
	hold := raxRecheckFailures
	if timeout, ok := d.raxErr.(*raxDialTimeout); ok {
		hold = timeout.hold
	}
	switch {
	case s != nil:
		ok = true
	case d.raxErr != nil && !onPhone && time.Since(d.raxFailedAt) < hold:
		err, ok = d.raxErr, true
	}
	d.axMu.Unlock()
	if dead != nil {
		dead.Close()
	}
	return s, err, ok
}

// readParts holds how long after a read began each of its parts was done,
// for the last line of its trace. The parts run side by side, so the walk,
// the picture and OCR alone may not add up to a read: a log of a slow one
// says which part it waited for (noteRead).
type readParts struct {
	ready   time.Duration // remoteAXService's session
	tree    time.Duration // the walk, or the push it took
	lock    time.Duration // the lock state
	display time.Duration // the display info
	asked   time.Duration // whether the picture may be taken, asked early
	app     time.Duration // the app in front, after the web content and the turn
	picture time.Duration // the picture and its OCR; 0 without
	done    time.Duration
}

func (p readParts) String() string {
	ms := func(d time.Duration) time.Duration { return d.Round(time.Millisecond) }
	s := fmt.Sprintf("parts done at (since the read began): session %v, tree %v, lock state %v, display info %v, capture asked %v, app %v",
		ms(p.ready), ms(p.tree), ms(p.lock), ms(p.display), ms(p.asked), ms(p.app))
	if p.picture > 0 {
		s += fmt.Sprintf(", picture %v", ms(p.picture))
	}
	return s + fmt.Sprintf(", all %v", ms(p.done))
}

// observeRAX reads the screen through remoteAXService: every element with
// its frame, from one walk. OCR runs only when asked for, to add text the
// tree does not have.
func (d *Device) observeRAX(ctx context.Context, opt driver.ObserveOptions, st *ObserveStats) (*screen.Screen, error) {
	start := time.Now()
	rax, err := d.raxReady(ctx)
	if err != nil {
		return nil, err
	}
	// Each part's field is written by the part alone, and read once it is
	// done (the channels below, pictured.Wait).
	var parts readParts
	parts.ready = time.Since(start)
	// AssistiveTouch's process and element, asked for before the read's
	// other requests (assistivetouch.go).
	askNote, redial := d.prepareAssistiveTouch(ctx, rax)
	if askNote != "" {
		st.Trace = append(st.Trace, askNote)
	}
	if redial {
		if rax, err = d.raxReady(ctx); err != nil {
			return nil, err
		}
		parts.ready = time.Since(start)
	}
	// What SpringBoard shows over the app, and what AssistiveTouch shows
	// over everything, looked at in the background while the app's tree
	// comes (see springboard.go).
	sbDone := d.kickSpringBoard(rax, false)
	atDone := d.kickAssistiveTouch(rax)
	// The display's orientation, read while the tree comes: the person
	// may have turned the device since the last read.
	shown := make(chan struct{})
	go func() {
		defer close(shown)
		d.readDisplayNow(ctx)
		parts.display = time.Since(start)
	}()
	var locked bool
	lockKnown := make(chan struct{})
	go func() {
		defer close(lockKnown)
		locked, _ = d.Locked(ctx)
		parts.lock = time.Since(start)
	}()
	front := make(chan *axpObject, 1)
	var els []raxElement
	var complete bool
	var walkErr error
	var treeAt time.Time // when the tree was in
	walked := make(chan struct{})
	go func() {
		defer close(walked)
		t := time.Now()
		var pushed bool
		els, complete, pushed, walkErr = d.raxTree(ctx, rax, &st.Trace, func(app *axpObject) {
			select {
			case front <- app:
			default:
			}
		})
		treeAt = time.Now()
		st.Walk = treeAt.Sub(t)
		parts.tree = treeAt.Sub(start)
		if pushed {
			st.Source = "remoteax-push"
		}
	}()
	var lines []ocrLine
	var ocrErr error
	var shot image.Image // the screenshot, for what it does not show (capture.go)
	var shotAt time.Time // when the picture was begun
	var pictured sync.WaitGroup
	var gate *captureGate
	d.mu.Lock()
	windowed := d.windowPID != 0
	d.mu.Unlock()
	if opt.OCR || windowed && opt.MayCapture != nil {
		// Without OCR, the text only tells where the app's window is
		// (axwindow.go): the read that checks an approval's target again.
		// The picture waits until the read may take it (capturegate.go).
		gate = newCaptureGate(opt.MayCapture, func() {
			pictured.Add(1)
			go func() {
				defer pictured.Done()
				t := time.Now()
				shotAt = t
				png, pic, from, err := d.ocrPicture(ctx, opt)
				st.Shot, st.ShotFrom = time.Since(t), from
				if err != nil {
					ocrErr = err
					return
				}
				decoded := make(chan image.Image, 1)
				go func() {
					if pic != nil {
						decoded <- pic
						return
					}
					decoded <- decodeShot(png)
				}()
				t = time.Now()
				lines, ocrErr = d.readText(png)
				st.OCR = time.Since(t)
				shot = <-decoded
			}()
		})
	}
	asked := make(chan struct{})
	go func() {
		// Ask as soon as the frontmost app and the lock state are known.
		defer close(asked)
		defer func() { parts.asked = time.Since(start) }()
		if gate == nil || opt.MayCapture == nil {
			return
		}
		var app *axpObject
		select {
		case app = <-front:
		case <-walked:
			return
		}
		<-lockKnown
		apps, ok := d.appCandidates(ctx, app.PID, locked)
		if !ok {
			return
		}
		<-shown
		si := d.screen()
		var screens []*screen.Screen
		for _, a := range apps {
			screens = append(screens, &screen.Screen{Width: si.Width, Height: si.Height,
				Orientation: orientationOf(si.Width, si.Height), App: a, Locked: locked})
		}
		gate.early(screens)
	}()
	<-walked
	<-lockKnown
	<-asked
	<-shown
	raw := d.display() // the display info, in the display's own frame
	if len(els) == 0 {
		pictured.Wait() // a picture begun after the app is not left running
		if walkErr == nil {
			walkErr = errRAXTimeout
		}
		return nil, walkErr
	}
	st.WalkError = walkErr
	st.Complete = complete && walkErr == nil
	if st.Source == "" {
		st.Source = "remoteax"
	}

	els = d.markWebContent(ctx, els)
	app := els[0]
	// The screen the right way up: as the display info says, unless the app
	// in front fills it a quarter turn from that (turndoubt.go).
	si := raw.upright()
	var doubt *turnDoubt
	var began bool
	if locked {
		// The lock screen is in front, whatever app is under it.
		d.endTurnDoubt("the phone is locked")
	} else {
		si, doubt, began = d.checkTurn(ctx, app, raw)
	}
	if doubt != nil {
		st.Trace = append(st.Trace, fmt.Sprintf("the app in front, %gx%g points, fills the screen a quarter turn from the display info (currentOrientation %s): read as %dx%d, and gestures are refused",
			app.Frame.W, app.Frame.H, orNone(doubt.orient), si.Width, si.Height))
	}
	s := &screen.Screen{
		Width: si.Width, Height: si.Height,
		Orientation: orientationOf(si.Width, si.Height),
		Locked:      locked,
		Partial:     !st.Complete,
		CapturedAt:  time.Now(),
	}
	var named bool
	s.App, named = d.screenApp(ctx, els, locked, func(format string, args ...any) {
		st.Trace = append(st.Trace, fmt.Sprintf(format, args...))
	})
	if web := hasWeb(els); web || st.Complete {
		// A read that ended early (the app's own two or three elements
		// before the phone stopped answering) does not tell that a page
		// is gone. The page's app is kept only where the read could
		// tell it, as for knewFront below.
		var id string
		if named {
			id = s.App.ID
		}
		d.noteReadWeb(web, id, start)
	}
	parts.app = time.Since(start)
	if gate != nil {
		use := gate.late(s)
		pictured.Wait()
		if !shotAt.IsZero() {
			parts.picture = time.Since(start)
		}
		st.Capture, st.CaptureWait = gate.stats()
		if !use {
			lines, shot, ocrErr = nil, nil, nil
		}
		st.OCRError = ocrErr
	}
	if began {
		// Once a doubt: what the phone said, for a report to tell why.
		d.logTurnDoubt(pictureNote(shot, st.ShotFrom))
	}
	if doubt != nil && st.ShotFrom == "video" {
		// The video's frame was turned upright as the display info says: a
		// quarter off. The next reads take screenshots (videoFrame).
		lines, shot = nil, nil
		st.Trace = append(st.Trace, "the picture, a frame of the video, was turned as the display info says: left out")
	}
	frontApp, _ := d.appForPID(ctx, uint64(app.Object.PID))
	frontSB := frontApp.ID == springBoard
	// SpringBoard's frames may come in the device's own frame, a quarter
	// turn from the interface's (axframes.go).
	sbQ := sbTurn(si, doubt != nil)
	windowPID, window := 0, noWindow
	if !frontSB && !locked && deviceWord(d.info.Model) == "iPad" {
		var win axpRect
		if els, win, window = placeWindow(els, si, lines); window != noWindow {
			app, windowPID = els[0], els[0].Object.PID
		}
		switch window {
		case noWindow:
			if app.HasFrame && iPhoneSized(app.Frame) {
				st.Trace = append(st.Trace, fmt.Sprintf("the app's frame, %gx%g points, is an iPhone's: read as one enlarged to fill the screen", app.Frame.W, app.Frame.H))
			}
		case windowPlaced:
			st.Trace = append(st.Trace, fmt.Sprintf("the app is in a window: %.0fx%.0f points at %.0f,%.0f, by the text in the picture", win.W, win.H, win.X, win.Y))
		case windowUnsure:
			st.Trace = append(st.Trace, fmt.Sprintf("the app may be in a window, %.0fx%.0f points, and the picture does not tell where: elements are placed by their text", win.W, win.H))
		}
	}
	d.mu.Lock()
	d.windowPID, d.window = windowPID, window
	d.mu.Unlock()
	var scale float64
	if frontSB {
		scale = sbScale(app, si)
	} else {
		scale = raxScale(app, si)
	}
	els = turnRaxFrames(els, si, scale)
	if frontSB {
		var turned bool
		if els, turned = turnSpringBoard(els, app.Object.PID, sbQ, scale, si.Width, si.Height, true, false); turned {
			st.Trace = append(st.Trace, "SpringBoard's frames are in the device's own frame: turned into the interface's")
		}
	}
	d.noteFront(app.Object, frontSB)
	var covered []screen.Rect
	var dialog, notes []screen.Element
	var shownOver []sbOverlay
	if !frontSB {
		if over, ok := d.springBoardOverlays(sbDone, sbWait); ok && len(over) > 0 {
			shownOver = over
			var dlg []raxElement
			over = turnOverlays(over, sbQ, scale, si.Width, si.Height)
			s.Events, covered, dlg, notes = d.overlayEvents(ctx, over, scale, si.Width, si.Height)
			dialog = dialogElements(d.springBoardElement(), dlg, scale, si.Width, si.Height)
			st.Trace = append(st.Trace, fmt.Sprintf("SpringBoard shows %d overlays over the app", len(over)))
		} else if ok {
			d.overlayEvents(ctx, nil, scale, si.Width, si.Height) // forget the ones gone
		}
	}
	d.noteReadOverlays(scale, sbQ, si.Width, si.Height, shownOver)
	// What AssistiveTouch shows lies over everything, the home screen and
	// the lock screen too (assistivetouch.go). The text OCR read under it
	// is not the app's. Its process is listed again, when that is due, now
	// that the read is done with the process list.
	d.relistAssistiveTouch()
	assist, atEvents, atNote := d.assistiveTouchShown(d.assistiveTouchLook(atDone, atWait), si, scale)
	if atNote != "" {
		st.Trace = append(st.Trace, atNote)
	}
	if assist.covers() {
		covered = append(covered, assist.r)
		lines = assist.outside(lines, si.Width, si.Height)
	}
	if shown, n := shownInPicture(els, scale, si.Width, si.Height, lines); n > 0 {
		els = shown
		st.Trace = append(st.Trace, fmt.Sprintf("%d elements the phone calls not visible are in the picture", n))
	}
	s.Elements, s.Keyboard, s.KeyboardFrame = raxScreenElements(els, scale, si.Width, si.Height, s.App.ID, covered...)
	if window == windowUnsure {
		for i := range s.Elements {
			s.Elements[i].Bounds = screen.Rect{}
		}
		s.KeyboardFrame = screen.Rect{}
		placeByOCR(s.Elements, nil, lines, si.Width, si.Height)
	}
	if !opt.OCR {
		lines, shot = nil, nil // taken for the window alone
	}
	// Notifications over the app come first, as they are on top.
	s.Elements = append(append(notes, s.Elements...), dialog...)
	if asleepRead(ctx, s, d.ScreenOn) {
		s.Locked = true
		lines, shot = nil, nil // a dark screen
		assist, atEvents = atShown{}, nil
		st.Trace = append(st.Trace, "the screen is off: read as locked")
	}
	// AssistiveTouch lies over everything: last. The gateway keeps gestures
	// by ref off where it takes the touches.
	if e, ok := assist.element(); ok {
		s.Elements = append(s.Elements, e)
		s.Covered = append(s.Covered, assist.r)
	}
	s.Events = append(s.Events, atEvents...)
	// What a read that cannot tell the app may name (knownfront.go).
	switch {
	case s.Locked:
		d.forgetFront(start)
	case named:
		d.knewFront(s.App, start)
	}
	if opt.OCR && len(lines) > 0 {
		if top, kb := keyboardFromOCR(lines); kb {
			noteOCRKeyboard(s, top)
			kept := lines[:0:0]
			for _, l := range lines {
				if l.Y < top {
					kept = append(kept, l)
				}
			}
			lines = kept
		}
		s.Elements = append(s.Elements, ocrExtras(s.Elements, lines, si.Width, si.Height)...)
	}
	if shot != nil {
		// A picture begun before the tree was in may show an earlier
		// screen, such as an app's launch screen (capture.go).
		retook := false
		found := uncapturedNow(s.Elements, shot, lines, si.Width, si.Height, shotAt.Before(treeAt), func() image.Image {
			retook = true
			return d.pictureNow(ctx, opt)
		})
		if retook {
			st.Trace = append(st.Trace, fmt.Sprintf("the picture came %v before the tree and showed some elements blank: %d of them blank on a new picture",
				treeAt.Sub(shotAt).Round(time.Millisecond), len(found)))
		}
		d.capture.mark(s, found)
	} else {
		d.capture.apply(s)
	}
	for _, e := range s.Elements {
		if e.Source == screen.SourceTree && !e.Bounds.Empty() {
			st.Placed++
		}
	}
	st.Elements = len(els) - 1
	st.OCRLines = len(lines)
	st.Total = time.Since(start)
	parts.done = st.Total
	st.Trace = append(st.Trace, parts.String())
	return s, nil
}

// asleepRead reports whether a read that found next to nothing, of a phone
// that does not read as locked, is of a phone asleep: its screen is off.
// The tree of a dark screen has the app's element and one more at most,
// and a phone without a passcode, or one that locks a while after its
// screen went off, reads as unlocked (seen on an iPad Pro 11-inch over
// Wi-Fi for 28 s, until it left the network: 2026-11-08). Such a read
// counts as locked, as the lock screen it shows once woken: an agent is
// told the phone is locked instead of getting an empty screen.
func asleepRead(ctx context.Context, s *screen.Screen, screenOn func(context.Context) (bool, error)) bool {
	if s.Locked || len(s.Elements) > 1 {
		return false
	}
	on, err := screenOn(ctx)
	return err == nil && !on
}

// AccessibilityPlatformTranslation roles seen on iOS 27 (AXPAttributeRole).
// Unlike AutomationType, every source has them, a first push included.
const (
	axpRoleButton     = 2
	axpRoleSwitch     = 3
	axpRoleOther      = 4 // a container or a status bar item
	axpRoleHeader     = 6 // a heading
	axpRoleImage      = 7
	axpRoleTab        = 9  // an item of iOS 27's floating tab bar, value 1 when selected
	axpRoleAdjustable = 13 // a picker wheel, a page indicator
	axpRoleText       = 14
	axpRoleTextField  = 15 // text and search fields
)

// traitAdjustable is UIAccessibilityTraitAdjustable: picker wheels,
// sliders and steppers change with a swipe up or down.
const traitAdjustable = 1 << 12

// stateAdjustable marks an element that a vertical swipe on it changes: a
// picker wheel, a slider, a stepper.
const stateAdjustable = "adjustable"

// xcPickerWheel is XCUIElementTypePickerWheel.
const xcPickerWheel = 39

// traitRemoteHost marks a view that shows another process's elements (the
// keyboard, for one). Observed on iOS 27; not public.
const traitRemoteHost = 1 << 34

// traitSecureText is UIKit's private UIAccessibilityTraitSecureTextField,
// which every secure text field carries, native or on a web page. Without
// an AutomationType (WebKit's text fields, elements a first push lists) it
// alone tells a password field from a plain one. Seen on Safari's password
// fields on iOS 27; the value is UIAccessibility.framework's (Mac Catalyst,
// macOS 27.2), whose bit 23 is the status bar element trait the status
// bar's items carry.
const traitSecureText = 1 << 24

const (
	// raxPushAfter: a push whose first tree arrives sooner than this after
	// an input may describe the screen before it. The phone pushes 1.1–1.5 s
	// after a change.
	raxPushAfter = time.Second
	// raxPushTrust is how long after Pinky's last input a pushed tree is
	// trusted. Later the screen may have changed on its own in ways the
	// phone does not push (a timer's text), so Observe walks; by then the
	// phone is not building a tree, so the walk is quick.
	raxPushTrust = 6 * time.Second
	// raxSecondPush is how long Observe waits for a first push's second
	// one when the first leaves an element unnamed.
	raxSecondPush = 1200 * time.Millisecond
	// raxEmptyWait: an app that has just launched can show its screen
	// before it lists any element; a walk that finds none waits this long
	// for the phone's push, then walks again.
	raxEmptyWait = 1500 * time.Millisecond
	// raxPushLate is how long after it arrived a push still answers for a
	// walk that ended early (earlyWalk), whatever raxPushTrust says: a
	// tree a few seconds old that has every element beats the start of
	// one.
	raxPushLate = 10 * time.Second
	// raxRewalkWait is how long a walk that ended early, with no push to
	// answer for it, waits before one more walk. Requests are slow while
	// the phone builds a push, and quick again once it is done: on an
	// iPhone 14 Pro a walk of about 100 elements took 0.9 s on a still
	// screen and 3 to 4 s, the whole budget, while a push came.
	raxRewalkWait = 1500 * time.Millisecond
)

// latePush reports whether the pushed tree t may answer for a walk of app
// that ended early at now: it is of that app, its first tree came at least
// raxPushAfter after the last input (so it does not show the screen before
// that input), and it arrived within raxPushLate.
func latePush(t *raxTree, app *axpObject, input, now time.Time) bool {
	return t != nil && app != nil && len(t.els) > 0 && t.appPID == app.PID &&
		t.start.After(input.Add(raxPushAfter)) && now.Sub(t.at) < raxPushLate
}

// raxTree returns the elements on screen: the tree the phone pushed after
// Pinky's last input, while that is recent, else a walk. A walk right after
// a change waits behind the tree the phone is building then (1–4 s on
// screens with many images), so after an input it walks and waits for that
// push at once, and takes whichever comes first. A push counts only when
// its first tree came at least raxPushAfter after the input and its app is
// the frontmost app the walk found first: a push can arrive late, after
// the next input, and then describes the screen before it. onApp, when
// set, learns the frontmost app as soon as the walk finds it, before the
// tree.
//
// A walk that ends early (its budget ran out, or a request got no answer)
// has only the first elements of the screen. That happens while the phone
// builds a push: on a long list in a web view, an iPhone 14 Pro answered
// each request in about 30 ms then, against 9 ms otherwise, and far slower
// with the display stream and a recording running (2026-11-18: reads of 0
// to 10 elements out of about 100 for half an hour). Then the latest push
// answers when it may (latePush), which by then the trust rule above has
// often given up on, since the slow first answer took the read past
// raxPushTrust; else the walk is made once more after raxRewalkWait.
func (d *Device) raxTree(ctx context.Context, rax *raxSession, trace *[]string, onApp func(*axpObject)) ([]raxElement, bool, bool, error) {
	input := d.lastInputAt()
	trusted := time.Since(input) < raxPushTrust
	t0 := time.Now()
	note := func(format string, args ...any) {
		*trace = append(*trace, fmt.Sprintf("%v ", time.Since(t0).Round(time.Millisecond))+fmt.Sprintf(format, args...))
	}
	if input.IsZero() {
		// No input yet: t0.Sub would give the longest Duration there is.
		note("no input yet, trusted %v", trusted)
	} else {
		note("input %v ago, trusted %v", t0.Sub(input).Round(time.Millisecond), trusted)
	}
	var stop atomic.Bool
	apps := make(chan *axpObject, 1)
	walked := walkDetached(ctx, rax, d.walkLimits(), &stop, func(app *axpObject) {
		if onApp != nil {
			onApp(app)
		}
		apps <- app
	})
	// earlyWalk answers for a walk that has ended: as it is when it went
	// through the whole screen, else from the latest push or one more walk.
	earlyWalk := func(r walkResult, app *axpObject) ([]raxElement, bool, bool, error) {
		if r.complete && r.err == nil {
			return r.els, true, false, nil
		}
		if r.err == nil && len(r.els) >= d.walkLimits().MaxElements {
			// Not early: the screen has more elements than a read takes.
			return r.els, false, false, nil
		}
		usePush := func() []raxElement {
			if t, _ := rax.pushed(); latePush(t, app, input, time.Now()) && len(t.els) > len(r.els) {
				note("the walk ended early with %d elements; using the push of %d", len(r.els), len(t.els))
				els, _ := rax.fill(t.els)
				return els
			}
			return nil
		}
		if els := usePush(); els != nil {
			return els, true, true, nil
		}
		if r.err != nil || !rax.alive() {
			return r.els, false, false, r.err
		}
		note("the walk ended early with %d elements; walking again in %v", len(r.els), raxRewalkWait)
		if err := sleepCtx(ctx, raxRewalkWait); err != nil {
			return r.els, false, false, nil
		}
		if els := usePush(); els != nil {
			return els, true, true, nil
		}
		select {
		case r2 := <-walkDetached(ctx, rax, d.walkLimits(), &stop, nil):
			note("second walk: %d elements, complete %v, err %v", len(r2.els), r2.complete, r2.err)
			if r2.err == nil && (r2.complete || len(r2.els) > len(r.els)) {
				return r2.els, r2.complete, false, nil
			}
		case <-ctx.Done():
			stop.Store(true)
		}
		return r.els, false, false, nil
	}
	if !trusted {
		select {
		case r := <-walked:
			var app *axpObject
			select {
			case app = <-apps:
			default:
			}
			note("walk: %d elements, complete %v, err %v", len(r.els), r.complete, r.err)
			return earlyWalk(r, app)
		case <-ctx.Done():
			stop.Store(true)
			return nil, false, false, ctx.Err()
		}
	}
	var app *axpObject
	t, next := rax.pushed()
	var first *raxTree // a matching first push still waiting for its second
	var second <-chan time.Time
	// consider returns the elements of a push to use now, or remembers a
	// first push. A first push lacks every element's type and identifier:
	// it is used only when walks or second pushes told them for all its
	// elements, which fill puts in; else Observe waits for the second push,
	// as it does for one that leaves an element unnamed.
	consider := func(t *raxTree) []raxElement {
		if t == nil || app == nil || t.appPID != app.PID || !t.start.After(input.Add(raxPushAfter)) || time.Since(input) >= raxPushTrust {
			return nil
		}
		if !t.first {
			note("push from %v after the input", t.start.Sub(input).Round(time.Millisecond))
			return t.els
		}
		els, known := rax.fill(t.els)
		if known && !t.unnamed() {
			note("first push of known elements, %v after the input", t.start.Sub(input).Round(time.Millisecond))
			return els
		}
		if first == nil || first.start != t.start {
			note("first push with new or unnamed elements, %v after the input", t.start.Sub(input).Round(time.Millisecond))
			first = t
			second = time.After(raxSecondPush)
		}
		return nil
	}
	var empty <-chan time.Time
	rewalked := false
	for {
		select {
		case r := <-walked:
			note("walk: %d elements, complete %v, err %v", len(r.els), r.complete, r.err)
			if r.err != nil || len(r.els) > 1 || rewalked {
				if app == nil {
					select {
					case app = <-apps:
					default:
					}
				}
				return earlyWalk(r, app)
			}
			empty = time.After(raxEmptyWait)
			walked = nil
		case <-empty:
			note("walk again")
			walked = walkDetached(ctx, rax, d.walkLimits(), &stop, nil)
			empty = nil
			rewalked = true
		case app = <-apps:
			note("frontmost app pid %d", app.PID)
			if els := consider(t); els != nil {
				stop.Store(true)
				return els, true, true, nil
			}
		case <-next:
			t, next = rax.pushed()
			if els := consider(t); els != nil {
				stop.Store(true)
				return els, true, true, nil
			}
		case <-second:
			note("no second push; using the first")
			stop.Store(true)
			els, _ := rax.fill(first.els)
			return els, true, true, nil
		case <-ctx.Done():
			stop.Store(true)
			return nil, false, false, ctx.Err()
		}
	}
}

type walkResult struct {
	els      []raxElement
	complete bool
	err      error
}

// walkDetached walks with a context the caller's cancellation does not
// reach: a request cut short would leave its answer in flight and spoil
// the session. A caller that gives up sets stop, and the walk ends between
// two requests.
func walkDetached(ctx context.Context, rax *raxSession, lim walkLimits, stop *atomic.Bool, onApp func(*axpObject)) <-chan walkResult {
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lim.Budget+raxRequestTimeout)
	ch := make(chan walkResult, 1)
	go func() {
		defer cancel()
		els, complete, err := rax.walkUntil(wctx, lim, stop, onApp)
		ch <- walkResult{els, complete, err}
	}()
	return ch
}

// raxScreenElements turns a walk into screen elements: the accessibility
// elements (containers only lead to them), with frames in screen pixels.
// Elements entirely off screen are left out, and so are those under what
// covers them: the keyboard, the tab bar, and covered, in pixels. Elements
// in a scroll view, table or collection view keep only the part of them it
// shows and the app's own bars and buttons leave uncovered (inScrollAreas).
//
// Elements of other processes come with frames relative to the view that
// hosts them. A host is marked by traitRemoteHost and comes right before
// them in the walk; elements of a process with no such host (home screen
// widgets) cannot be placed and are left out, except those of web content
// (Web), which a browser lists without a host and with frames in screen
// points. A process whose elements are mostly single characters is the
// on-screen keyboard: it only marks the keyboard as shown. So do the
// elements of a Keyboard element, and keys of iOS's own keyboard that no
// such element holds (systemKeys: a first pushed tree has no types). The
// keyboard's frame is the box of its keys, empty when none could be placed.
func raxScreenElements(els []raxElement, scale float64, w, h int, appID string, covered ...screen.Rect) ([]screen.Element, bool, screen.Rect) {
	if len(els) == 0 {
		return nil, false, screen.Rect{}
	}
	appPID := els[0].Object.PID
	keyboard := false
	keyboardPID := map[int]bool{}
	chars := map[int]int{}
	for _, e := range els {
		if e.Object.PID != appPID && !e.Web && isKeyChar(e.Label) {
			chars[e.Object.PID]++ // a page's own one-letter links are no keys
		}
	}
	for pid, n := range chars {
		if n >= 8 {
			keyboardPID[pid] = true
			keyboard = true
		}
	}
	sysKeys := systemKeys(els)
	offset := map[int]axpRect{} // by process: its host's frame
	var host *raxElement        // the last host, until an element of the app follows it
	inKeyboard := make([]bool, len(els))
	inTabBar := make([]bool, len(els))
	paths := make([]string, len(els))
	inArea := make([]int, len(els))        // the innermost scroll area each lies in, or -1
	own := make([]int, len(els))           // the scroll area each is, or -1
	rects := make([]screen.Rect, len(els)) // each one's frame on screen, in pixels
	for i := range els {
		inArea[i], own[i] = -1, -1
	}
	var areas []scrollArea
	var tops []topBar
	var at []walkedEl // where each of out came from
	bar := h / 4      // the tallest a bar may be
	var out []screen.Element
	var kb screen.Rect // the keyboard's keys, in pixels
	for i := range els {
		e := els[i]
		switch p := e.Parent; {
		case p > 0 && p < i:
			inKeyboard[i] = inKeyboard[p]
			inTabBar[i] = inTabBar[p]
			paths[i] = paths[p] + "/" + xcName(els[p])
			inArea[i] = inArea[p]
			if own[p] >= 0 {
				inArea[i] = own[p]
			}
		default: // the app, or right below it
			paths[i] = appID
		}
		switch e.Type {
		case xcKeyboard:
			inKeyboard[i] = true
			keyboard = true
		case xcTabBar:
			inTabBar[i] = true
		}
		switch {
		case e.Traits&traitRemoteHost != 0 && e.HasFrame:
			host = &els[i]
		case e.Object.PID == appPID:
			host = nil
		}
		placed := true // the frame is in screen points
		if pid := e.Object.PID; pid != appPID && e.HasFrame {
			if _, ok := offset[pid]; !ok && host != nil && fitsIn(e.Frame, host.Frame) {
				offset[pid] = host.Frame
			}
			hf, ok := offset[pid]
			if !ok && !keyboardPID[pid] && !e.Web {
				continue // no host to place it by
			}
			placed = ok || e.Web
			e.Frame.X += hf.X
			e.Frame.Y += hf.Y
		}
		if e.HasFrame && e.Visible && placed && !e.Web {
			rects[i] = pixelRect(e.Frame, scale, w, h)
		}
		if isTopBar(e.Type, rects[i], h) {
			tops = append(tops, topBar{r: rects[i], area: inArea[i]})
		}
		if i > 0 && isScrollArea(e.Type) && e.Visible && !e.Web {
			own[i] = len(areas)
			areas = append(areas, scrollArea{r: rects[i], up: inArea[i], end: i + 1})
		}
		if i == 0 || !e.IsElement || !e.Visible {
			continue
		}
		if inKeyboard[i] || keyboardPID[e.Object.PID] || sysKeys[i] {
			keyboard = true
			if e.HasFrame && placed {
				kb = union(kb, pixelRect(e.Frame, scale, w, h))
			}
			continue
		}
		if !e.HasFrame || e.Traits&traitRemoteHost != 0 {
			continue
		}
		r := pixelRect(e.Frame, scale, w, h)
		if r.Empty() {
			continue
		}
		role, states := raxRole(e, inTabBar[i])
		label := raxLabel(e, role)
		if label == "" && role == screen.RoleOther {
			continue
		}
		out = append(out, screen.Element{
			Role: role, Label: label, Bounds: r, States: states,
			Source: screen.SourceTree, Path: paths[i], ID: e.Ident, Content: raxContent(e, role), Hint: raxHint(e, role),
		})
		at = append(at, walkedEl{pos: i, area: inArea[i], web: e.Web, bars: barsOf(els, rects, inArea, i, bar), pad: tapReach(e.Type, scale)})
	}
	for i := range els {
		for a := inArea[i]; a >= 0; a = areas[a].up {
			areas[a].end = i + 1
		}
	}
	least := int(math.Round(minVisiblePoints * scale))
	out = inScrollAreas(out, at, areas, tops, bar, least)
	var over []occluder
	if !kb.Empty() {
		over = append(over, occluder{r: kb})
	}
	for _, r := range covered {
		over = append(over, occluder{r: r})
	}
	if tb, ok := tabBar(out, scale, w, h); ok {
		over = append(over, tb)
	}
	return unoccluded(out, over, least), keyboard, kb
}

// barsOf lists the containers of the walk's element i, innermost first, up
// to the first one taller than bar pixels, skipping those without a frame
// on screen: the bar a button lies in, say, which covers what lies under it
// between its buttons too.
func barsOf(els []raxElement, rects []screen.Rect, inArea []int, i, bar int) []walkedBar {
	var bars []walkedBar
	for c, p := i, els[i].Parent; p > 0 && p < c; c, p = p, els[p].Parent {
		r := rects[p]
		if r.Empty() {
			continue
		}
		if r.H > bar {
			break
		}
		bars = append(bars, walkedBar{pos: p, area: inArea[p], r: r})
	}
	return bars
}

// An occluder is something drawn over the app's own elements: the keyboard,
// or the tab bar that iOS 27 floats over the content. member says which
// elements belong to it, and so are not under it.
type occluder struct {
	r      screen.Rect
	member func(screen.Element) bool
}

// minVisiblePoints is the least height and width, in points, of the part
// of a covered element that is left to tap.
const minVisiblePoints = 8

// tabBar finds a tab bar at the bottom of the screen from its tabs: iOS 27
// lists the items of its floating tab bar without the bar, and rows scroll
// on behind it. The bar is the tabs' box with the capsule's margin, down to
// the bottom edge: below the capsule lies the home indicator, where a
// swipe goes home.
func tabBar(els []screen.Element, scale float64, w, h int) (occluder, bool) {
	var r screen.Rect
	for _, e := range els {
		if e.Role == screen.RoleTab && e.Bounds.Center().Y > h*7/10 {
			r = union(r, e.Bounds)
		}
	}
	if r.Empty() {
		return occluder{}, false
	}
	m := int(math.Round(tabBarMargin * scale))
	r = clipRect(screen.Rect{X: r.X - m, Y: r.Y - m, W: r.W + 2*m, H: h - (r.Y - m)}, w, h)
	in := r
	return occluder{r: r, member: func(e screen.Element) bool {
		return e.Role == screen.RoleTab && in.Contains(e.Bounds.Center())
	}}, true
}

// tabBarMargin is how far, in points, iOS 27's tab bar capsule reaches
// beyond its items. Unlike a search field's (searchFieldReach), the
// capsule catches taps only where it is drawn, 4 to 5 points beyond the
// items in Files on the iOS 27.0 Simulator (2026-12-04): a tap 1 point
// above it opened the row behind it, and one 3 points within it switched
// tabs.
const tabBarMargin = 6

// unoccluded drops the elements whose middle lies under an occluder,
// unless a good part of them stays uncovered (a quarter of it, at least min
// pixels each way), which then becomes their bounds: a tap by ref goes to
// the middle of the bounds, which must not land on the tab bar or a key.
func unoccluded(els []screen.Element, over []occluder, min int) []screen.Element {
	if len(over) == 0 {
		return els
	}
	out := make([]screen.Element, 0, len(els))
	for _, e := range els {
		b, keep := e.Bounds, true
		for _, o := range over {
			if (o.member != nil && o.member(e)) || !o.r.Contains(b.Center()) {
				continue
			}
			b = largestOutside(b, o.r)
			if b.W < min || b.H < min || 4*b.W*b.H < e.Bounds.W*e.Bounds.H {
				keep = false
				break
			}
		}
		if keep {
			e.Bounds = b
			out = append(out, e)
		}
	}
	return out
}

// Scroll areas (GitHub issue #267). An app shows its content in scroll
// views, tables and collection views, which show only what lies within
// their frames, and draws its own bars and buttons over them, while the
// walk gives every element its whole frame: rednote's note editor listed
// its last row as an element like any other, half under the bar with the
// Post button, and a tap on the row's middle posted the note.
// inScrollAreas leaves out what does not show:
//
//   - An element in a scroll area keeps only its part within the area's
//     frame and those of the areas around it, and goes when less than min
//     pixels of it show either way.
//   - What the walk lists after a scroll area, outside it, is taken to lie
//     over it: the walk follows the app's reading order, in which a bar
//     along the bottom or a floating button comes after the content it
//     lies over. Such an element covers the area's elements as the
//     keyboard does (unoccluded), and so do its containers that come
//     after the area too, up to the first one taller than a bar: a bar
//     covers what lies between its buttons as well. What covers counts
//     only with its part that shows, so that a cell scrolled partly out
//     of a list covers nothing beyond the list's edge. Only what is no
//     taller than a bar (a quarter of the screen) covers anything, so
//     that a picture listed after the content but drawn behind it does
//     not. A search field that floats over the content covers more than
//     its frame: the glass capsule iOS 26 and later draw around it, which
//     the walk does not list, and a band around the capsule where taps do
//     not reach what lies behind either (searchFieldReach).
//   - A navigation bar along the top covers what scrolls under it
//     wherever the walk lists it, as a rule before the content, and so
//     does the status bar above it (topBar).
//
// Any other bar the walk lists before the content is not taken to cover
// it. Web content is left as it is: a page lays itself out within its
// view, and covers nothing of the app's.

// A scrollArea is a scroll view, table or collection view in a walk.
type scrollArea struct {
	r   screen.Rect // its frame on screen, in pixels; empty when unknown
	up  int         // the scroll area it lies in, or -1
	end int         // the walk's position just past what lies in it
}

// A walkedEl tells inScrollAreas where a screen element came from.
type walkedEl struct {
	pos  int         // its position in the walk
	area int         // the innermost scroll area it lies in, or -1
	web  bool        // web content
	bars []walkedBar // its containers no taller than a bar, innermost first
	pad  int         // how far it covers beyond its frame above and below, in pixels (tapReach)
}

// A walkedBar is a container of an element, at pos in the walk.
type walkedBar struct {
	pos  int
	area int // the innermost scroll area it lies in, or -1
	r    screen.Rect
}

// searchFieldReach is how far, in points, a search field that floats over
// the content catches taps above and below its frame. Settings' 28-point
// field at the bottom of the screen lies in a glass capsule 10 points
// taller each way, which the walk does not list, and taps up to about 20
// points beyond the capsule do not reach the row behind it either (iOS
// 27.0 Simulator, 2026-12-04): a tap 32 points above the field opened the
// row there, while one 29 points above did nothing, nor did one 4 points
// below the capsule, nor one on the capsule, which does not start a
// search. Beside the field the band is narrower, which matters little for
// rows that span the screen. Settings on an iPhone 13 mini (iOS 27.0.1)
// listed a row by its middle, 2 pixels above the field.
const searchFieldReach = 30

// tapReach is how far, in pixels, an element of type typ catches taps
// beyond its frame above and below when it lies over a scroll area.
func tapReach(typ int, scale float64) int {
	if typ != xcSearchField {
		return 0
	}
	return int(math.Round(searchFieldReach * scale))
}

// A topBar is a navigation bar along the top of the screen. What scrolls
// under it lies behind it, and so does what scrolls on above it, under
// the status bar, where a tap scrolls the list back to the top instead
// (Settings on the iOS 27.0 Simulator). The walk lists such a bar before
// the content, in reading order: Settings on an iPhone 13 mini (iOS
// 27.0.1, 2026-12-04) listed a row by its middle, which lay under the
// bar, and on the iOS 27.0 Simulator the part of a row the bar left
// showing lay under the status bar.
type topBar struct {
	r    screen.Rect // the bar's frame on screen, in pixels
	area int         // the innermost scroll area the bar lies in, or -1
}

// isTopBar reports whether a node of type typ with frame r on screen is a
// navigation bar along the top.
func isTopBar(typ int, r screen.Rect, h int) bool {
	return typ == xcNavigationBar && isBar(typ, r, h)
}

// over is what t covers: its frame and the strip above it, up to the top
// edge of the screen.
func (t topBar) over() screen.Rect {
	return screen.Rect{X: t.r.X, W: t.r.W, H: t.r.Y + t.r.H}
}

// covers reports whether t lies over the elements of scroll area a: when
// a, or an area around it, holds t's whole frame, so that its content
// scrolls under the bar, and t does not lie in that area itself, scrolling
// with the content.
func (t topBar) covers(areas []scrollArea, a int) bool {
	for ; a >= 0; a = areas[a].up {
		for b := t.area; b >= 0; b = areas[b].up {
			if b == a {
				return false
			}
		}
		if r := areas[a].r; !r.Empty() && intersect(r, t.r) == t.r {
			return true
		}
	}
	return false
}

// isScrollArea reports whether an XCUIElementType shows only part of what
// it holds.
func isScrollArea(typ int) bool {
	switch typ {
	case xcTable, xcCollectionView, xcScrollView:
		return true
	}
	return false
}

// inScrollAreas leaves out what of the elements in scroll areas does not
// show (see above). at says where each element came from, tops lists the
// navigation bars along the top, bar is the tallest an element covering
// others may be, and min the least width and height of what is left, in
// pixels.
func inScrollAreas(els []screen.Element, at []walkedEl, areas []scrollArea, tops []topBar, bar, min int) []screen.Element {
	if len(areas) == 0 {
		return els
	}
	clips := make([]screen.Rect, len(areas))
	clipped := make([]bool, len(areas))
	for a := range areas {
		clips[a], clipped[a] = areaClip(areas, a)
	}
	// What the areas show of each.
	shown := make([]screen.Rect, len(els))
	for i, e := range els {
		shown[i] = e.Bounds
		if a := at[i].area; a >= 0 && !at[i].web && clipped[a] {
			b := intersect(e.Bounds, clips[a])
			if b.W < min || b.H < min {
				b = screen.Rect{}
			}
			shown[i] = b
		}
	}
	// What lies over them.
	out := make([]screen.Element, 0, len(els))
	var over []screen.Rect
	for i, e := range els {
		b := shown[i]
		if !b.Empty() && at[i].area >= 0 && !at[i].web {
			end, whole := areas[at[i].area].end, b
			over = over[:0]
			for _, t := range tops {
				if t.covers(areas, at[i].area) {
					over = append(over, t.over())
				}
			}
			for j := range els {
				if at[j].pos < end || at[j].web || shown[j].Empty() || shown[j].H > bar {
					continue
				}
				o := shown[j]
				o.Y, o.H = o.Y-at[j].pad, o.H+2*at[j].pad
				for _, c := range at[j].bars {
					if c.pos < end {
						break // around the area too
					}
					r := c.r
					if c.area >= 0 && clipped[c.area] {
						r = intersect(r, clips[c.area]) // a cell scrolled partly out covers only what shows
					}
					if !r.Empty() {
						o = union(o, r)
					}
				}
				over = append(over, o)
			}
			for _, o := range over {
				if !o.Contains(b.Center()) {
					continue
				}
				b = largestOutside(b, o)
				if b.W < min || b.H < min || 4*b.W*b.H < whole.W*whole.H {
					b = screen.Rect{}
					break
				}
			}
		}
		if !b.Empty() {
			e.Bounds = b
			out = append(out, e)
		}
	}
	return out
}

// areaClip is what the scroll area a and those around it show: where their
// frames overlap, which is empty when they do not (an area scrolled out of
// the one around it). ok is false when none has a frame.
func areaClip(areas []scrollArea, a int) (clip screen.Rect, ok bool) {
	for ; a >= 0; a = areas[a].up {
		switch r := areas[a].r; {
		case r.Empty():
		case !ok:
			clip, ok = r, true
		default:
			clip = intersect(clip, r)
		}
	}
	return clip, ok
}

// intersect is where a and b overlap, empty when they do not.
func intersect(a, b screen.Rect) screen.Rect {
	x0, y0 := max(a.X, b.X), max(a.Y, b.Y)
	x1, y1 := min(a.X+a.W, b.X+b.W), min(a.Y+a.H, b.Y+b.H)
	if x1 <= x0 || y1 <= y0 {
		return screen.Rect{}
	}
	return screen.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// largestOutside is the largest part of b that o leaves uncovered: the
// strip above, below, left or right of o.
func largestOutside(b, o screen.Rect) screen.Rect {
	cands := []screen.Rect{
		{X: b.X, Y: b.Y, W: b.W, H: o.Y - b.Y},                     // above
		{X: b.X, Y: o.Y + o.H, W: b.W, H: b.Y + b.H - (o.Y + o.H)}, // below
		{X: b.X, Y: b.Y, W: o.X - b.X, H: b.H},                     // left
		{X: o.X + o.W, Y: b.Y, W: b.X + b.W - (o.X + o.W), H: b.H}, // right
	}
	var best screen.Rect
	for _, c := range cands {
		if c.W > 0 && c.H > 0 && c.W*c.H > best.W*best.H {
			best = c
		}
	}
	return best
}

// union is the smallest rectangle holding a and b; an empty one is ignored.
func union(a, b screen.Rect) screen.Rect {
	switch {
	case a.Empty():
		return b
	case b.Empty():
		return a
	}
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	x1, y1 := max(a.X+a.W, b.X+b.W), max(a.Y+a.H, b.Y+b.H)
	return screen.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// clipRect clips r to a w x h screen.
func clipRect(r screen.Rect, w, h int) screen.Rect {
	x0, y0 := max(r.X, 0), max(r.Y, 0)
	x1, y1 := min(r.X+r.W, w), min(r.Y+r.H, h)
	if x1 <= x0 || y1 <= y0 {
		return screen.Rect{}
	}
	return screen.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// isKeyChar reports whether a label is one letter or digit, as keyboard keys
// are labelled.
func isKeyChar(label string) bool {
	rs := []rune(strings.TrimSpace(label))
	return len(rs) == 1 && (unicode.IsLetter(rs[0]) || unicode.IsDigit(rs[0]))
}

// fitsIn reports whether a frame relative to a host lies within the host's
// size, give or take a point.
func fitsIn(f, host axpRect) bool {
	return f.X >= -1 && f.Y >= -1 && f.X+f.W <= host.W+1 && f.Y+f.H <= host.H+1
}

// xcName names an ancestor in an element's path: its identifier when it has
// one, else its type.
func xcName(e raxElement) string {
	if e.Ident != "" {
		return e.Ident
	}
	return "t" + itoa(e.Type)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// pixelRect converts a frame in points to screen pixels, clipped to the
// screen.
func pixelRect(f axpRect, scale float64, w, h int) screen.Rect {
	x0 := int(math.Round(f.X * scale))
	y0 := int(math.Round(f.Y * scale))
	x1 := int(math.Round((f.X + f.W) * scale))
	y1 := int(math.Round((f.Y + f.H) * scale))
	x0, y0 = max(x0, 0), max(y0, 0)
	x1, y1 = min(x1, w), min(y1, h)
	if x1 <= x0 || y1 <= y0 {
		return screen.Rect{}
	}
	return screen.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// raxRole maps an element's XCUIElementType, or its traits when the type
// says nothing, to a role and states.
func raxRole(e raxElement, inTabBar bool) (string, []string) {
	var role string
	var states []string
	checked := func() {
		if v := strings.ToLower(e.Value); v == "1" || v == "on" || v == "开" {
			states = append(states, screen.StateChecked)
		}
	}
	switch e.Type {
	case xcButton, xcPopUpButton, xcMenuButton, xcToolbarButton, xcMenuItem, xcKey, xcIcon, xcCell, xcIncrementArrow, xcDecrementArrow:
		role = screen.RoleButton
	case xcRadioButton, xcCheckBox:
		role = screen.RoleCheckbox
		checked()
	case xcSwitch, xcToggle:
		role = screen.RoleSwitch
		checked()
	case xcLink:
		role = screen.RoleLink
	case xcImage:
		role = screen.RoleImage
	case xcSearchField, xcTextField, xcTextView:
		role = screen.RoleInput
		states = append(states, screen.StateEditable)
	case xcSecureTextField:
		role = screen.RoleInput
		states = append(states, screen.StateEditable, screen.StatePassword)
	case xcStaticText:
		role = screen.RoleText
	case xcTab:
		role = screen.RoleTab
	case xcTable, xcCollectionView, xcScrollView:
		role = screen.RoleList
	default:
		role, states = axRole(e.Traits, nil, e.Value)
		// A first pushed tree has no AutomationType; the translator's own
		// role tells what traits do not (seen on iOS 27).
		switch e.AXRole {
		case axpRoleSwitch:
			role, states = screen.RoleSwitch, nil
			checked()
		case axpRoleTextField:
			role = screen.RoleInput
			states = appendState(states, screen.StateEditable)
			if e.Traits&traitSecureText != 0 {
				states = appendState(states, screen.StatePassword)
			}
		case axpRoleImage:
			if role == screen.RoleOther {
				role = screen.RoleImage
			}
		case axpRoleButton:
			if role == screen.RoleOther {
				role = screen.RoleButton
			}
		case axpRoleText, axpRoleHeader:
			if role == screen.RoleOther {
				role = screen.RoleText
			}
		}
	}
	// iOS 27's floating tab bar lists its items as buttons, outside any tab
	// bar, with the translator's tab role.
	if e.AXRole == axpRoleTab && (role == screen.RoleButton || role == screen.RoleOther) {
		role = screen.RoleTab
	}
	if e.Traits&traitAdjustable != 0 || e.Type == xcPickerWheel || e.AXRole == axpRoleAdjustable {
		states = appendState(states, stateAdjustable)
	}
	if role == screen.RoleOther && e.IdentValue {
		role = screen.RoleText // shows a value and nothing else
	}
	if inTabBar && role == screen.RoleButton {
		role = screen.RoleTab
	}
	if role == screen.RoleInput && e.Focused {
		states = append(states, screen.StateFocused)
	}
	if e.Selected || e.Traits&traitSelected != 0 {
		states = appendState(states, screen.StateSelected)
	}
	if !e.Enabled || e.Traits&traitNotEnabled != 0 {
		states = appendState(states, screen.StateDisabled)
	}
	return role, states
}

// raxContent is the text typed into a text field that raxLabel shows: its
// value, unless that is its placeholder (an empty field on iOS 27 has its
// placeholder as its value too), its label, or a password field's dots.
func raxContent(e raxElement, role string) string {
	if role != screen.RoleInput {
		return ""
	}
	value := strings.TrimSpace(e.ValueText)
	if value == "" {
		value = strings.TrimSpace(e.Value)
	}
	if value == "" || value == strings.TrimSpace(e.Placeholder) || value == strings.TrimSpace(e.Label) ||
		e.Type == xcSecureTextField || e.Traits&traitSecureText != 0 {
		return ""
	}
	return value
}

// raxHint is a text field's placeholder, which names it to the policy
// where raxLabel names it by its typed text (screen.Element.Hint): a field
// with no label, such as a web page's password field that shows its text.
func raxHint(e raxElement, role string) string {
	if role != screen.RoleInput {
		return ""
	}
	return strings.TrimSpace(e.Placeholder)
}

func appendState(states []string, s string) []string {
	for _, x := range states {
		if x == s {
			return states
		}
	}
	return append(states, s)
}

// raxLabel is what an agent reads for the element: its label, then its
// value as VoiceOver reads it, except for switches and check boxes whose
// value is a state, and tabs whose value says whether they are selected.
// The value VoiceOver reads is the value description when there is one:
// a picker wheel's value is the index of its row in a long looping list
// ("5003"), its description the row ("12 o’clock").
func raxLabel(e raxElement, role string) string {
	label := strings.TrimSpace(e.Label)
	value := strings.TrimSpace(e.ValueText)
	if value == "" {
		value = strings.TrimSpace(e.Value)
	}
	if role == screen.RoleSwitch || role == screen.RoleCheckbox || (role == screen.RoleTab && (value == "0" || value == "1")) {
		value = ""
	}
	if label == "" {
		label, value = value, ""
	}
	if label == "" {
		label = strings.TrimSpace(e.Placeholder)
	}
	if label == "" {
		label = e.Ident
	}
	if value != "" && value != label {
		label += ", " + value
	}
	return label
}
