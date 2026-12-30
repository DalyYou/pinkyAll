package ios

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// UIAccessibilityTraits bits (public API).
const (
	traitButton      = 1 << 0
	traitLink        = 1 << 1
	traitImage       = 1 << 2
	traitSelected    = 1 << 3
	traitKeyboardKey = 1 << 5
	traitStaticText  = 1 << 6
	traitNotEnabled  = 1 << 8
	traitSearchField = 1 << 10
	traitTabBar      = 1 << 15
	traitHeader      = 1 << 16
)

// axRole maps traits to a normalized role and states. names are normalized
// trait names (see traitWords); bits are UIAccessibilityTraits when known.
func axRole(bits uint64, names []string, value string) (role string, states []string) {
	switch {
	case has(names, "secure text field"):
		role = screen.RoleInput
		states = append(states, screen.StateEditable, screen.StatePassword)
	case bits&traitSearchField != 0 || has(names, "search field") || has(names, "text field"):
		role = screen.RoleInput
		states = append(states, screen.StateEditable)
	case has(names, "toggle"):
		role = screen.RoleSwitch
		if v := strings.ToLower(value); v == "1" || v == "on" || v == "开" {
			states = append(states, screen.StateChecked)
		}
	case has(names, "tab") || bits&traitTabBar != 0:
		role = screen.RoleTab
	case bits&(traitButton|traitKeyboardKey) != 0 || has(names, "button") || has(names, "back button") || has(names, "menu item") || has(names, "keyboard key"):
		role = screen.RoleButton
	case bits&traitLink != 0 || has(names, "link"):
		role = screen.RoleLink
	case bits&traitImage != 0 || has(names, "image"):
		role = screen.RoleImage
	case bits&(traitStaticText|traitHeader) != 0 || has(names, "header"):
		role = screen.RoleText
	default:
		role = screen.RoleOther
	}
	if bits&traitSelected != 0 || has(names, "selected") {
		states = append(states, screen.StateSelected)
	}
	if bits&traitNotEnabled != 0 || has(names, "dimmed") {
		states = append(states, screen.StateDisabled)
	}
	return role, states
}

// observeLimits bound the accessibility walk of one Observe.
var observeLimits = walkLimits{MaxElements: 150, Budget: 5 * time.Second, Batch: 8}

// axReady returns the accessibility session, connecting on first use. A
// session it has comes under axMu alone; a dial holds svcMu, one at a time
// with the other dials under it, and publishes its session under axMu.
func (d *Device) axReady(ctx context.Context) (*axSession, error) {
	if a := d.axLive(); a != nil {
		return a, nil
	}
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	if a := d.axLive(); a != nil { // another call dialed meanwhile
		return a, nil
	}
	dial := dialAX
	if d.axDial != nil {
		dial = d.axDial
	}
	a, err := dial(ctx, d.link().base)
	if err != nil {
		return nil, err
	}
	d.axMu.Lock()
	d.ax = a
	d.axMu.Unlock()
	return a, nil
}

// axLive returns the inspector's session while its connection is open, and
// drops one whose connection closed; nil without one.
func (d *Device) axLive() *axSession {
	d.axMu.Lock()
	defer d.axMu.Unlock()
	if d.ax != nil {
		select {
		case <-d.ax.conn.Closed():
			d.ax = nil
		default:
		}
	}
	return d.ax
}

// ObserveStats describe the last Observe, for diagnostics.
type ObserveStats struct {
	Source   string // "remoteax" (frames from the phone) or "inspector" (OCR places elements)
	Elements int
	Placed   int // elements with a position: from the phone, or by OCR on the inspector path
	OCRLines int
	Walk     time.Duration
	Shot     time.Duration
	ShotFrom string // what OCR read: "screenshot", or "video" (a frame of the live video, over Wi-Fi)
	// Capture says when the picture for OCR started (captureGate): "at
	// once" (no MayCapture), "after the app", "after the read", or "" when
	// the screen could not be captured; CaptureWait is how long into the
	// read.
	Capture     string
	CaptureWait time.Duration
	OCR         time.Duration
	Total       time.Duration
	// ProcessList and AppList are how long the read waited for the phone's
	// process list and its app list, to name the app, tell web content from
	// it and find AssistiveTouch's process; 0 when it had them already
	// (appLookups).
	ProcessList time.Duration
	AppList     time.Duration
	Complete    bool  // the walk came back to its start
	WalkError   error // the inspector's: its walk, its connection, or its ping
	OCRError    error
	RAXError    error    // why the remoteax path was not used
	Trace       []string // what the remoteax path waited for, with times

	heard bool      // the inspector answered during the read (axstuck.go)
	began time.Time // when a read the inspector stood in for began (axend.go)
}

// Observe implements driver.Device. It reads the screen through the
// accessibility daemon's remoteAXService, which gives every element with
// its frame (see observeRAX). When that service fails, it falls back to the
// inspector walk, which gives labels, roles and identifiers but no frames,
// and places the elements whose label is on screen by OCR. Text the tree did
// not report comes back as ocr lines when opt.OCR is set.
func (d *Device) Observe(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, error) {
	scr, _, err := d.ObserveWithStats(ctx, opt)
	return scr, err
}

// ObserveWithStats is Observe with timings.
func (d *Device) ObserveWithStats(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, ObserveStats, error) {
	start := time.Now()
	ctx, lookups := withLookups(ctx)
	s, st, err := d.observeWithStats(ctx, opt)
	st.ProcessList, st.AppList = lookups.totals()
	d.noteRead(ctx, time.Since(start), st, err)
	return s, st, d.gone(err)
}

// noteRead logs a read that took slowRead or more, or that could not use
// remoteAXService, with what it waited for. Without it a phone whose
// accessibility service slows down or stops answering leaves nothing in the
// log: on 2026-11-17 an iPhone 14 Pro's reads went from about 3 s to 6–19 s
// over a few minutes before the service stopped answering at all, and the
// log said nothing of it. It logs some quicker reads too (sampleNow): over
// Wi-Fi a read takes about 2 s, and a person who finds that slow can then
// send a log that says where the time went. The trace holds timings and
// counts, not what the screen shows.
//
// Of the paced reads, which ask the phone nothing (axstuck.go), it logs
// the first after each read that asked it, and that read's line counts the
// ones it left out (notePaced): a caller that read again at once logged
// one such line every 20 to 40 ms for 15 s, thousands in two minutes,
// which pushed what came before out of the log (GitHub issue #381).
func (d *Device) noteRead(ctx context.Context, total time.Duration, st ObserveStats, err error) {
	if ctx.Err() != nil {
		return
	}
	log, skipped := d.notePaced(st.Source == "paced")
	if !log {
		return
	}
	if total < slowRead && st.RAXError == nil && err == nil && skipped == 0 && !d.sampleNow(total) {
		return
	}
	args := []any{"device", d.info.ID, "connection", d.info.Connection, "total", total.Round(time.Millisecond), "source", st.Source,
		"elements", st.Elements, "complete", st.Complete, "walk", st.Walk.Round(time.Millisecond)}
	if skipped > 0 {
		// The paced reads since the last line, which noteRead left out.
		args = append(args, "paced_reads_not_logged", skipped)
	}
	if st.ProcessList > 0 {
		args = append(args, "process_list", st.ProcessList.Round(time.Millisecond))
	}
	if st.AppList > 0 {
		args = append(args, "app_list", st.AppList.Round(time.Millisecond))
	}
	if st.Shot > 0 || st.OCR > 0 {
		args = append(args, "picture", st.Shot.Round(time.Millisecond), "from", st.ShotFrom, "ocr", st.OCR.Round(time.Millisecond))
	}
	if st.Capture != "" {
		// When the picture began, and how far into the read.
		args = append(args, "capture", st.Capture, "capture_wait", st.CaptureWait.Round(time.Millisecond))
	}
	// The agent's words about a stuck daemon are not for the log.
	var stuck *axStuckError
	if errors.As(err, &stuck) {
		args = append(args, "stuck_for", stuck.For.Round(time.Second))
		if stuck.Wait > 0 {
			args = append(args, "paced", stuck.Wait.Round(time.Second))
		}
		err = stuck.Cause
	}
	var silent *axSilentError
	if errors.As(err, &silent) {
		args = append(args, "silent_reads", silent.Reads)
		if silent.Wait > 0 {
			args = append(args, "paced", silent.Wait.Round(time.Second))
		}
		err = silent.Cause
	}
	var ended *axEndedError
	if errors.As(err, &ended) {
		args = append(args, "stuck_for", ended.For.Round(time.Second), "axauditd_ended", true)
		err = ended.Cause
	}
	logged := map[string]bool{}
	for _, e := range []struct {
		key string
		err error
	}{{"remoteax_err", st.RAXError}, {"walk_err", st.WalkError}, {"err", err}} {
		if e.err != nil && !logged[e.err.Error()] {
			logged[e.err.Error()] = true
			args = append(args, e.key, e.err.Error())
		}
	}
	if len(st.Trace) > 0 {
		args = append(args, "trace", strings.Join(st.Trace, "; "))
	}
	d.log.Info("iphone: slow or failed screen read", args...)
}

// notePaced counts a read for noteRead: paced, one that asked the phone
// nothing. log is false for a paced read after the first since the last
// read that asked the phone, which it counts instead; for a read that
// asked, skipped is how many it counted since.
func (d *Device) notePaced(paced bool) (log bool, skipped int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if paced {
		if d.pacedLogged {
			d.pacedSkipped++
			return false, 0
		}
		d.pacedLogged = true
		return true, 0
	}
	skipped = d.pacedSkipped
	d.pacedLogged, d.pacedSkipped = false, 0
	return true, skipped
}

// The quicker reads noteRead logs: one of sampleRead or more, at most once
// every sampleEvery for each phone, so that a few reads in a row show their
// usual parts and a long task adds a few lines a minute.
const (
	sampleRead  = time.Second
	sampleEvery = 15 * time.Second
)

// sampleNow reports whether noteRead logs a read that took total, under
// slowRead and without errors, and then counts it as the phone's sample.
func (d *Device) sampleNow(total time.Duration) bool {
	if total < sampleRead {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.sampledAt.IsZero() && time.Since(d.sampledAt) < sampleEvery {
		return false
	}
	d.sampledAt = time.Now()
	return true
}

// observeWithStats reads the screen, and once more when Pinky ended a stuck
// axauditd during the read (axend.go) and the read has time for it.
func (d *Device) observeWithStats(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, ObserveStats, error) {
	start := time.Now()
	s, st, err := d.observeOnce(ctx, opt)
	var ended *axEndedError
	if !errors.As(err, &ended) || ctx.Err() != nil {
		return s, st, err
	}
	if by, ok := ctx.Deadline(); ok && time.Until(by) < stuckAgainWait {
		return s, st, err
	}
	first := time.Since(start)
	s, st, err = d.observeOnce(ctx, opt)
	st.Trace = append(st.Trace, fmt.Sprintf("read again after Pinky ended axauditd, %v into the read", first.Round(time.Millisecond)))
	return s, st, err
}

func (d *Device) observeOnce(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, ObserveStats, error) {
	var st ObserveStats
	began := time.Now()
	s, err := d.observeRAX(ctx, opt, &st)
	if err == nil {
		d.daemonAnswered()
		return s, st, nil
	}
	if ctx.Err() != nil {
		return nil, st, ctx.Err()
	}
	start := time.Now()
	st = ObserveStats{RAXError: err, began: began}
	// A locked phone can stop answering accessibility requests (seen with
	// its screen off after a long session), and the inspector walk then
	// times out too. What matters on it is that it is locked: say so
	// rather than fail the read, so the agent hands the phone to the
	// person instead of retrying.
	locked, lerr := d.Locked(ctx)
	if lerr == nil && locked {
		d.forgetFront(start)
		d.endTurnDoubt("the phone is locked") // the doubt was about the app in front (turndoubt.go)
		st.Source = "lockdown"
		return d.lockedScreen(), st, nil
	}
	if d.tunnelOnly() {
		// On the phone itself the inspector is out of reach (it goes
		// through lockdown over usbmuxd): say what remoteAXService said.
		return nil, st, fmt.Errorf("reading the screen: %w", err)
	}
	// While the daemon does not answer, ask it at most every stuckRetry
	// (axstuck.go).
	if p, ok := d.stuck.paced(time.Now()); ok && lerr == nil {
		st.Source = "paced"
		return nil, st, d.pacedError(p)
	}
	s, st, err = d.observeInspector(ctx, opt, st)
	// The daemon may be stuck: Pinky then ends it once, and what else
	// mends it is restarting the iPhone (axstuck.go).
	err = d.followStuck(ctx, st, err, lerr == nil)
	if st.Source == "picture" && st.heard && errors.Is(err, errAppUnknown) && lerr == nil && ctx.Err() == nil {
		err = d.retryDial(st.RAXError, err)
	}
	return s, st, err
}

// The inspector walk and web pages. The walk moves the phone's
// accessibility cursor from the first element on, and a web page scrolls to
// the element the cursor is on: on 2026-11-19, in a mini-program's list on
// an iPhone 14 Pro, remoteAXService stopped answering twice, and each walk
// that stood in for it scrolled the list back to its top (one of 153
// elements went on to the twelfth row, one of 25 stayed at the first), 140
// rows into a task. A native list (Settings) does not scroll under it.
//
// So when the last read remoteAXService answered showed web content, a
// read it fails for goes without the walk: the picture's text alone,
// marked partial, under the app knownFront names (knownfront.go), for which
// the inspector is only pinged. Once it names none (the read that named the
// app began lastFrontKeep ago, or another app came to the front since),
// such reads fail: a walk would scroll the page, and nothing else tells the
// app.
//
// That used to last until a read remoteAXService answered showed no web
// content, even after the page was gone; and a heavy page can keep
// remoteAXService from answering while it is open (GitHub issue #285:
// every read failed for minutes, though the daemon answered every ping,
// until the agent stopped the page's app). So the record also keeps the
// app that read named in front, where screenApp could tell it, and reads
// walk again once Pinky itself took that app off the screen (mayWalk): it
// launched another app or pressed Home, or it stopped that app, which ends
// its page and the record. A stop also has the next read ask
// remoteAXService at once, not after raxRecheckFailures. Only what Pinky
// did counts. The inspector session's app states would say the app left
// when iOS woke another in the background (it reports those in the
// foreground too), and a walk let through then scrolls the page the person
// reads; a person who leaves the page by hand changes nothing.
//
// Reads go without the walk again once the app may be back: Pinky launched
// it again, the inspector session was told of it coming to the foreground
// or began to listen after Pinky took it away (so may have missed that), or
// a walk's elements were its own. A wrong guess here costs reads that fail,
// as before. A record without an app holds until remoteAXService answers.
//
// Reads overlap. As with knewFront, a read changes the record only when it
// began after the record was made or Pinky last took the app away or
// brought it back: one that began before does not undo that when it ends.
// Two times can be the same (on Windows the clock moves in steps of about
// 15.6 ms), and what began at the same instant counts as after: a read, a
// walk that found the app, the app coming to the foreground, the session
// beginning to listen. So a tie leans toward the page being there, where a
// wrong guess costs reads that fail, not a page scrolled back to its top.

// webRead is the record of web content that reads remoteAXService fails for
// go by (see above). The zero value is a phone not read yet: no page.
type webRead struct {
	shown bool      // the last read remoteAXService answered showed web content
	app   string    // the app it named in front; "" when it could not tell
	at    time.Time // when that read began, or Pinky last took the app away or brought it back
	away  bool      // Pinky took the app away since: it launched another app or pressed Home
}

// noteReadWeb records what a read remoteAXService answered, which began at
// at, found: whether it showed web content, and the app it named in front
// ("" when it could not tell).
func (d *Device) noteReadWeb(web bool, app string, at time.Time) {
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	if !at.Before(d.readWeb.at) {
		d.readWeb = webRead{shown: web, app: app, at: at}
	}
}

// launchedApp records that the phone answered Pinky's launch of app id: a
// page of another app went behind it, and one of id's may be back.
func (d *Device) launchedApp(id string) {
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	if w := &d.readWeb; w.shown && w.app != "" {
		w.away, w.at = id != w.app, time.Now()
	}
}

// pressedHome records that Pinky pressed Home: the page went behind the
// home screen.
func (d *Device) pressedHome() {
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	if w := &d.readWeb; w.shown && w.app != "" {
		w.away, w.at = true, time.Now()
	}
}

// stoppedApp records that Pinky stopped app id, or found it not running: a
// page of its own is gone. Whatever the app, the next read asks
// remoteAXService again at once: a heavy page may be what kept it from
// answering, and the gateway reads the screen right after a stop. Only an
// agent's phone_app stops apps.
func (d *Device) stoppedApp(id string) {
	d.svcMu.Lock()
	if w := &d.readWeb; w.shown && w.app != "" && w.app == id {
		*w = webRead{at: time.Now()}
	}
	d.svcMu.Unlock()
	d.axMu.Lock()
	d.raxErr, d.raxFailedAt = nil, time.Time{}
	d.axMu.Unlock()
}

// walkNamed records that a walk which began at at found the elements of
// app id: the page's app, if Pinky took it away, is back.
func (d *Device) walkNamed(id string, at time.Time) {
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	if w := &d.readWeb; w.shown && w.away && w.app == id && !at.Before(w.at) {
		w.away, w.at = false, at
	}
}

// mayWalk reports whether a read remoteAXService failed for may walk (see
// above), by the record and what the inspector session a was told.
func (d *Device) mayWalk(a inspector) bool {
	d.svcMu.Lock()
	w := d.readWeb
	d.svcMu.Unlock()
	switch {
	case !w.shown:
		return true
	case w.app == "" || !w.away:
		return false
	}
	apps, since, ok := a.events()
	if !ok || !since.Before(w.at) {
		return false // the session may have missed the app coming back
	}
	for _, e := range apps {
		if e.id == w.app && e.state == appForeground && !e.at.Before(w.at) {
			return false
		}
	}
	return true
}

func hasWeb(els []raxElement) bool {
	for _, e := range els {
		if e.Web {
			return true
		}
	}
	return false
}

// lockedScreen is a locked phone whose screen could not be read: no
// elements, since its lock screen can show any app's notifications.
func (d *Device) lockedScreen() *screen.Screen {
	si := d.screen()
	return &screen.Screen{
		Width: si.Width, Height: si.Height,
		App:         screen.App{Name: "Home Screen", ID: springBoard},
		Orientation: orientationOf(si.Width, si.Height),
		Locked:      true,
		CapturedAt:  time.Now(),
	}
}

// errEmptyRead is a read in which neither the accessibility tree nor OCR
// found anything.
var errEmptyRead = errors.New("the iPhone answered with an empty screen")

// errAppUnknown is a read that nothing tells the app of (knownfront.go).
var errAppUnknown = errors.New("cannot tell which app is on screen")

// observeInspector is Observe through the inspector walk and OCR. The
// screen's app is the one whose process owns the walk's elements (walkApp),
// SpringBoard only with the home screen's icons or on a locked phone; when
// the walk names none (Pinky cannot name that process, SpringBoard draws
// over an app, or there are no elements), it is what knownFront names, and
// the screen is partial; when neither names one, the read fails
// (knownfront.go).
//
// When mayWalk says no (see "The inspector walk and web pages" above), the
// walk is left out: the inspector is only pinged, and the screen is the
// picture's text, partial.
func (d *Device) observeInspector(ctx context.Context, opt driver.ObserveOptions, st ObserveStats) (*screen.Screen, ObserveStats, error) {
	start := time.Now()
	st.Source = "inspector"
	insp, err := d.inspectorReady(ctx)
	if err != nil {
		st.WalkError = err
		return nil, st, err
	}
	walkAt := time.Now()
	walk := d.mayWalk(insp)
	if !walk {
		st.Source = "picture"
	}
	var wg sync.WaitGroup
	var nodes []axNode
	var complete bool
	var walkErr error // the walk's, or the ping's
	wg.Add(1)
	go func() {
		defer wg.Done()
		if !walk {
			walkErr = insp.ping(ctx)
			return
		}
		t := time.Now()
		nodes, complete, walkErr = insp.walk(ctx, observeLimits)
		st.Walk = time.Since(t)
	}()
	var lines []ocrLine
	var ocrErr error
	var shotW, shotH int // the picture OCR read, the right way up
	var pictured sync.WaitGroup
	// The picture places the elements and adds OCR's text; it waits until
	// the read may take it (capturegate.go), here once the read named the
	// app: on this path, a fallback, the walk is the read.
	gate := newCaptureGate(opt.MayCapture, func() {
		pictured.Add(1)
		go func() {
			defer pictured.Done()
			t := time.Now()
			png, pic, from, err := d.ocrPicture(ctx, opt)
			st.Shot, st.ShotFrom = time.Since(t), from
			if err != nil {
				ocrErr = err
				return
			}
			shotW, shotH = pictureSize(png, pic)
			t = time.Now()
			lines, ocrErr = d.readText(png)
			st.OCR = time.Since(t)
		}()
	})
	var locked bool
	wg.Add(1)
	go func() {
		defer wg.Done()
		locked, _ = d.Locked(ctx)
	}()
	if d.hasDisplayInfo() {
		// The display's orientation, read while the walk runs.
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.readDisplayNow(ctx)
		}()
	}
	wg.Wait()
	st.WalkError = walkErr
	// The daemon answered: with elements, with a first element that had
	// no handle, or to the ping.
	st.heard = walkErr == nil || len(nodes) > 0 || errors.Is(walkErr, errAXNoHandle)
	if locked {
		d.endTurnDoubt("the phone is locked") // the doubt was about the app in front (turndoubt.go)
	}
	si := d.screen()
	app, fromWalk := d.walkApp(ctx, nodes, locked)
	if fromWalk {
		d.walkNamed(app.ID, walkAt)
	}
	switch {
	case locked:
		d.forgetFront(start)
		if !fromWalk {
			app = screen.App{Name: "Home Screen", ID: springBoard} // the lock screen is SpringBoard's
		}
	case fromWalk:
		// A home screen app, or the home screen itself.
		if app.ID == springBoard || d.homeScreenApp(ctx, app.ID) {
			d.knewFront(app, start)
		}
	case st.heard:
		app, _ = d.knownFront(insp)
	}
	s := &screen.Screen{
		Width: si.Width, Height: si.Height,
		App:         app,
		Orientation: orientationOf(si.Width, si.Height),
		Locked:      locked,
		Partial:     !fromWalk,
		CapturedAt:  time.Now(),
	}
	use := gate.late(s)
	pictured.Wait()
	st.Capture, st.CaptureWait = gate.stats()
	if !use {
		lines, ocrErr = nil, nil
	}
	if app.ID == "" && app.Name == "" {
		// No app to put the screen under: the gateway let it take no
		// picture, and it is no screen to show.
		return nil, st, unnamedError(st, walkErr)
	}
	if !d.hasDisplayInfo() && shotW > 0 && shotH > 0 {
		// Without display info (below iOS 27) the screenshot, which is
		// always upright, gives the screen's size as it is now.
		d.mu.Lock()
		d.scr.Width, d.scr.Height = shotW, shotH
		d.mu.Unlock()
		si = d.screen()
		s.Width, s.Height, s.Orientation = si.Width, si.Height, orientationOf(si.Width, si.Height)
	}
	if len(nodes) == 0 {
		if ocrErr != nil || len(lines) == 0 {
			// Nothing to show is not a screen: the phone's services did not
			// answer (seen over Wi-Fi after a session dropped), and an
			// empty read would tell the agent the screen is blank.
			err := walkErr
			if err == nil {
				err = st.RAXError
			}
			if err == nil {
				err = errEmptyRead
			}
			return nil, st, err
		}
		// Without the tree the screen is still worth reading: fall back to
		// OCR text alone.
		opt.OCR = true
	}
	st.OCRError = ocrErr
	st.Complete = complete

	parts := make([]captionParts, len(nodes))
	firsts := make([]string, len(nodes))
	for i, n := range nodes {
		parts[i] = parseCaption(n.caption)
		firsts[i] = parts[i].first
	}
	keys := keyboardKeys(firsts)
	var match []string
	for i, n := range nodes {
		if keys[i] || n.traits&traitKeyboardKey != 0 {
			s.Keyboard = true
			continue
		}
		cp := parts[i]
		role, states := axRole(n.traits, cp.traits, cp.value)
		label := cp.label
		if label == "" {
			label = n.ident
		}
		s.Elements = append(s.Elements, screen.Element{
			Role: role, Label: label, States: states, Source: screen.SourceTree,
			Path: app.ID, ID: n.ident,
		})
		match = append(match, cp.first)
	}
	// The on-screen keyboard is drawn by another process (InputUI), so the
	// walk does not see it; its keys show up in OCR as single letters.
	kbTop, kb := keyboardFromOCR(lines)
	if kb {
		noteOCRKeyboard(s, kbTop)
		kept := lines[:0:0]
		for _, l := range lines {
			if l.Y < kbTop {
				kept = append(kept, l)
			}
		}
		lines = kept
	}
	used := placeByOCR(s.Elements, match, lines, si.Width, si.Height)
	for _, e := range s.Elements {
		if !e.Bounds.Empty() {
			st.Placed++
		}
	}
	if opt.OCR {
		for i, l := range lines {
			if used[i] || strings.TrimSpace(l.Text) == "" || l.Confidence < 0.3 {
				continue
			}
			s.Elements = append(s.Elements, screen.Element{
				Role: screen.RoleText, Label: l.Text, Source: screen.SourceOCR,
				Bounds: ocrRect(l, si.Width, si.Height),
			})
		}
	}
	if ocrErr != nil && len(s.Elements) == 0 {
		return nil, st, fmt.Errorf("observe: %w", ocrErr)
	}
	st.Elements = len(nodes)
	st.OCRLines = len(lines)
	st.Total = time.Since(start)
	return s, st, nil
}

// appForPID resolves the app a process belongs to, through the process list
// and the app catalog, which an old list serves without waiting
// (catalogNow). Results are cached for the session: a pid does not change
// apps. A process the catalog does not list (a system service, or an app
// installed since the catalog was read, which reads it again) is not
// looked up again for pidRecheck.
func (d *Device) appForPID(ctx context.Context, pid uint64) (driver.App, bool) {
	if pid == 0 {
		return driver.App{}, false
	}
	d.svcMu.Lock()
	app, ok := d.pidApps[pid]
	missed, wasMissed := d.pidMiss[pid]
	d.svcMu.Unlock()
	if ok {
		return app, true
	}
	if wasMissed && time.Since(missed) < pidRecheck {
		return driver.App{}, false
	}
	procs, err := d.processPaths(ctx)
	if err != nil {
		return driver.App{}, false
	}
	exe, ok := procs[pid]
	if !ok {
		return driver.App{}, false
	}
	c, err := d.catalogNow(ctx)
	if err != nil {
		return driver.App{}, false
	}
	app, ok = c.appForExecutable(exe)
	if !ok {
		if c, err = d.catalogFresh(ctx); err == nil {
			app, ok = c.appForExecutable(exe)
		}
	}
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	if !ok {
		if d.pidMiss == nil {
			d.pidMiss = map[uint64]time.Time{}
		}
		d.pidMiss[pid] = time.Now()
		return driver.App{}, false
	}
	if d.pidApps == nil {
		d.pidApps = map[uint64]driver.App{}
	}
	d.pidApps[pid] = app
	return app, true
}

// pidRecheck is how long a process that is no app is not looked up again.
const pidRecheck = 30 * time.Second

// unnamedError is the error of a fallback read that names no app: the
// inspector's when it did not answer either, else that nothing tells the
// app, after why remoteAXService was not used.
func unnamedError(st ObserveStats, inspector error) error {
	if !st.heard && inspector != nil {
		return inspector
	}
	if st.RAXError == nil {
		return errAppUnknown
	}
	return fmt.Errorf("%w; %w", st.RAXError, errAppUnknown)
}

// walkApp names the app of a walk's elements: the app of the process that
// owns most of them. SpringBoard is the home screen only on a locked phone
// (its lock screen) or when its elements show the home screen's icons
// (walkShowsHome); otherwise it draws over an app (Face ID's prompt or its
// fade-out, an alert, a banner), which the walk does not name, as
// screenApp finds on the remoteAXService path. When the owner is a web
// view's content process, which is no app, it is the home screen app
// among the other owners: the page's host, whose bars and buttons are its
// own (the process list tells web content apart, as markWebContent does).
// ok is false when it names none.
func (d *Device) walkApp(ctx context.Context, nodes []axNode, locked bool) (app screen.App, ok bool) {
	owners := ownerPIDs(nodes)
	if len(owners) == 0 {
		return screen.App{}, false
	}
	if a, ok := d.appForPID(ctx, owners[0]); ok {
		if a.ID == springBoard && !locked && !d.walkShowsHome(ctx, nodes, owners[0]) {
			return screen.App{}, false
		}
		return screen.App{Name: a.Name, ID: a.ID}, true
	}
	if !d.webProcess(ctx, owners[0]) {
		return screen.App{}, false
	}
	for _, pid := range owners[1:] {
		if a, ok := d.appForPID(ctx, pid); ok && a.ID != springBoard && d.homeScreenApp(ctx, a.ID) {
			return screen.App{Name: a.Name, ID: a.ID}, true
		}
	}
	return screen.App{}, false
}

// The home screen in the inspector's walk. remoteAXService gives each
// element its type, and screenApp takes SpringBoard for the home screen
// when one of its elements is a visible icon (homeIcons). The walk gives
// only captions, identifiers and handles (no traits: readAttributes is not
// called), and nothing recorded tells an icon from SpringBoard's other
// elements by them: SpringBoard's identifiers were never looked at on this
// path, and captions are in the phone's language. On iOS 27.0.1 in English
// an icon read "Settings, 1 new item, Updates Frequently", a folder "💸
// Wallets folder, 20 apps" and the page dots "Search, Page 1 of 2,
// Adjustable, Activate to open Spotlight." (TestParseCaption,
// TestPlaceByOCRPartOfLabel). An icon's caption starts with the name under
// the icon, which the app catalog has from SpringBoard's icon layout in the
// phone's language, so a test by those names does not depend on the
// language. What follows the name is the language's too: ", " in English,
// "，" in Chinese, and in Japanese, which no phone has shown, likely "、".
// So a caption names an app when it begins with one of the app's names
// followed by its end or any punctuation mark, the longest such name when
// several are ("Mail-Box, 1 new item" names Mail-Box, not Mail), which
// also lets a name hold a punctuation mark ("Yahoo!") (captionApp). But a
// banner's caption starts with its app's name too (as postingApp reads
// it), and an alert's button may be named like an app ("Settings"). So the
// walk shows the home screen only when SpringBoard's elements name
// homeIconsMin different apps so: more than Face ID's prompt, an alert and
// a banner over an app name together, fewer than the Dock holds. A home
// screen the rule misses is named as a read that names no app
// (knownfront.go), never pictured as the home screen on a guess.

// homeIconsMin is how many different apps SpringBoard's elements in a walk
// must name for the walk to show the home screen.
const homeIconsMin = 3

// walkShowsHome reports whether the elements of SpringBoard's process pid
// in a walk show the home screen: their captions name at least
// homeIconsMin different listed apps (captionApp), by the names the home
// screen gives them or by their other names.
func (d *Device) walkShowsHome(ctx context.Context, nodes []axNode, pid uint64) bool {
	c, err := d.catalogNow(ctx)
	if err != nil {
		return false
	}
	ids := map[string]string{} // an app's name -> its bundle id
	c.mu.Lock()
	for _, a := range c.apps {
		if a.ID == springBoard {
			continue
		}
		for _, name := range append([]string{a.Name}, a.Aliases...) {
			if name = strings.TrimSpace(name); name != "" && ids[name] == "" {
				ids[name] = a.ID
			}
		}
	}
	c.mu.Unlock()
	named := map[string]bool{}
	for _, n := range nodes {
		if handlePID(n.handle) != pid {
			continue
		}
		if id := captionApp(n.caption, ids); id != "" {
			named[id] = true
		}
	}
	return len(named) >= homeIconsMin
}

// captionApp returns the bundle id of the app a caption names, by ids (an
// app's name -> its bundle id): the app of the longest name that the
// caption, trimmed, begins with, followed by its end or a punctuation mark
// (unicode.IsPunct), or "" when it names none. Of two names a caption
// begins with, one begins the other, so the longest is a single name in
// whatever order the map gives them.
func captionApp(caption string, ids map[string]string) string {
	caption = strings.TrimSpace(caption)
	best := ""
	for name := range ids {
		rest, ok := strings.CutPrefix(caption, name)
		if !ok || len(name) <= len(best) {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(rest); rest == "" || unicode.IsPunct(r) {
			best = name
		}
	}
	return ids[best]
}

// ownerPIDs lists the processes that own walked elements, the one that
// owns most first.
func ownerPIDs(nodes []axNode) []uint64 {
	count := map[uint64]int{}
	var pids []uint64
	for _, n := range nodes {
		p := handlePID(n.handle)
		if p == 0 {
			continue
		}
		if count[p] == 0 {
			pids = append(pids, p)
		}
		count[p]++
	}
	sort.SliceStable(pids, func(i, j int) bool { return count[pids[i]] > count[pids[j]] })
	return pids
}

// webProcess reports whether process pid is WebKit's web content, by the
// process list (knowWeb).
func (d *Device) webProcess(ctx context.Context, pid uint64) bool {
	d.knowWeb(ctx, []int{int(pid)})
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	return d.web.m[int(pid)].web
}

// norm folds a string for matching: lower case, letters and digits only.
func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// truncated reports whether OCR text ends in an ellipsis, as truncated
// labels do on screen, and returns the text before it.
func truncated(s string) (string, bool) {
	t := strings.TrimSpace(s)
	for _, suf := range []string{"…", "...", "…."} {
		if strings.HasSuffix(t, suf) {
			return strings.TrimSuffix(t, suf), true
		}
	}
	return t, false
}

// placeByOCR gives tree elements the box of the OCR line that shows their
// label, in rounds so that a loose match never takes a line another element
// matches exactly: equal text first, then text truncated with an ellipsis,
// then a line that holds the label as whole words (OCR merges neighbouring
// labels into one line; the element then gets its share of the box), and
// last a line that is part of the label. Lines are taken in reading order, so repeated labels map onto
// repeated text from top to bottom. It returns which lines were used.
func placeByOCR(els []screen.Element, match []string, lines []ocrLine, w, h int) []bool {
	order := make([]int, len(lines))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		la, lb := lines[order[a]], lines[order[b]]
		if dy := la.Y - lb.Y; dy > 0.01 || dy < -0.01 {
			return la.Y < lb.Y
		}
		return la.X < lb.X
	})
	normed := make([]string, len(lines))
	for i, l := range lines {
		normed[i] = norm(l.Text)
	}
	want := make([]string, len(els))
	for i, e := range els {
		if e.Source != screen.SourceTree {
			continue
		}
		if i < len(match) {
			want[i] = match[i]
		}
		if norm(want[i]) == "" {
			want[i] = e.Label
		}
	}
	used := make([]bool, len(lines))
	placed := make([]bool, len(els))
	// Inputs go first: a field shows its placeholder, and the same word
	// often labels a row elsewhere (Settings has a "Search" field and a
	// "Search" row that may be off screen).
	idx := make([]int, 0, len(els))
	for i, e := range els {
		if e.Role == screen.RoleInput {
			idx = append(idx, i)
		}
	}
	for i, e := range els {
		if e.Role != screen.RoleInput {
			idx = append(idx, i)
		}
	}
	rounds := []func(label string, j int) bool{
		func(label string, j int) bool { return normed[j] == norm(label) },
		func(label string, j int) bool {
			pre, ok := truncated(lines[j].Text)
			p := norm(pre)
			return ok && len([]rune(p)) >= 3 && strings.HasPrefix(norm(label), p)
		},
		func(label string, j int) bool {
			return len([]rune(norm(label))) >= 3 && containsWords(lines[j].Text, label)
		},
		// Last, a line that is a whole-word part of the label: a home
		// screen folder reads "Wallets folder" and shows "Wallets".
		func(label string, j int) bool {
			return len([]rune(normed[j])) >= 4 && containsWords(label, lines[j].Text)
		},
	}
	for round, ok := range rounds {
		for _, i := range idx {
			if placed[i] || want[i] == "" || norm(want[i]) == "" {
				continue
			}
			for _, j := range order {
				if used[j] || normed[j] == "" || !ok(want[i], j) {
					continue
				}
				r := ocrRect(lines[j], w, h)
				if round == 2 {
					r = shareOf(r, lines[j].Text, want[i])
				}
				els[i].Bounds = r
				placed[i] = true
				used[j] = true
				break
			}
		}
	}
	return used
}

// containsWords reports whether text holds label as whole words, ignoring
// case.
func containsWords(text, label string) bool {
	t, l := strings.ToLower(text), strings.ToLower(strings.TrimSpace(label))
	for start := 0; ; {
		k := strings.Index(t[start:], l)
		if k < 0 {
			return false
		}
		k += start
		before := k == 0 || !isWordRune(lastRune(t[:k]))
		after := k+len(l) == len(t) || !isWordRune(firstRune(t[k+len(l):]))
		if before && after {
			return true
		}
		start = k + 1
	}
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

// shareOf narrows a line's box to the part that shows label, by character
// position.
func shareOf(r screen.Rect, text, label string) screen.Rect {
	t := []rune(strings.ToLower(text))
	l := []rune(strings.ToLower(strings.TrimSpace(label)))
	k := strings.Index(string(t), string(l))
	if k < 0 || len(t) == 0 {
		return r
	}
	off := len([]rune(string(t)[:k]))
	r.X += r.W * off / len(t)
	r.W = r.W * len(l) / len(t)
	return r
}

// pictureSize is the size of the picture OCR read: the decoded one, else
// the PNG's header.
func pictureSize(b []byte, img image.Image) (int, int) {
	if img != nil {
		return img.Bounds().Dx(), img.Bounds().Dy()
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(b)); err == nil {
		return cfg.Width, cfg.Height
	}
	return 0, 0
}
