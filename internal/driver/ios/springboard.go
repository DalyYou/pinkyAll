package ios

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// What SpringBoard shows over the app in front: notification banners, the
// alert of a timer going off, status banners. None of it is in the app's own
// tree, which reads walk from the frontmost application, so the agent never
// learned that the phone wanted attention (field test item 7: a timer that
// went off during a task showed only as OCR fragments), and the gateway's
// masking of one-time codes and hiding of blocked apps' notifications,
// which work on notification events, did not apply.
//
// SpringBoard's application element answers whichever app is in front (a
// request of type 1 with its pid). While an app is in front, its children
// are the status bar's items, which all carry traitStatusBar, and whatever
// SpringBoard draws over the app. Each read asks for them in the
// background (see springBoardWatch), and what is not the status bar
// becomes an event, once per appearance: an alert a dialog event, whose
// buttons are also listed so that an agent can press them; anything else
// with a button a notification event (a banner opens its app when tapped);
// the rest a toast event. A notification is also listed as one element
// while it shows, with its place and the app that posted it in its ID
// (screen.NotificationID), so that the gateway can hide a blocked app's
// banner and cover it in screenshots, and mask a code in it there too. The
// app's elements under an overlay are left out, as under the tab bar.

// traitStatusBar marks the status bar's items in SpringBoard's tree (the
// time, signal, Wi-Fi, battery, location, the breadcrumb back to an app).
// Observed on iOS 27; not public.
const traitStatusBar = 1 << 23

// XCUIElementTypeAlert and XCUIElementTypeDialog.
const (
	xcAlert  = 7
	xcDialog = 8
)

// Limits for reading SpringBoard's overlays.
var sbLimits = walkLimits{MaxElements: 60, Budget: 1500 * time.Millisecond}

// sbRecheck is how long a SpringBoard whose element could not be had is
// left alone.
const sbRecheck = 30 * time.Second

// sbOverlay is one thing SpringBoard shows over the app: the subtree of one
// of its application element's children.
type sbOverlay struct {
	key    [2]uint64 // the child's process and ID
	els    []raxElement
	cached bool // status bar details reused from an earlier look
}

// sbProbe is what one look at SpringBoard found.
type sbProbe struct {
	overlays []sbOverlay
	// status is the status bar's items, as the look that first found each
	// read it. They are not overlays, but one holds the breadcrumb back to
	// the app that opened this one, at the top left, which takes a tap
	// there (GitHub issue #330): NewOverlays logs them.
	status []sbOverlay
	front  bool // SpringBoard was the frontmost application: nothing applies
	at     time.Time
}

// springBoardWatch keeps track of SpringBoard's overlays for a Device.
type springBoardWatch struct {
	mu       sync.Mutex
	pid      int
	app      *axpObject
	status   map[uint64]sbOverlay // children found to be status bar items, as first read
	failedAt time.Time
	running  chan struct{} // closed when the probe in flight ends
	last     *sbProbe
	shown    map[[2]uint64]bool // overlays already reported
	// posted is the bundle id of the app that posted each notification
	// overlay still shown ("" when not found), found when it came.
	posted map[[2]uint64]string
	// scale, turn, width and height are the last read's pixels per point,
	// turn for SpringBoard's frames (sbTurn) and screen size, and read what
	// it made of the overlays it showed: what NewOverlays places overlays
	// with, and compares them to.
	scale         float64
	turn          quarter
	width, height int
	read          map[[2]uint64]readOverlay
}

// readOverlay is what a read made of one of SpringBoard's overlays: its
// kind, and the place it left the app's elements out of, empty for a
// status banner, which leaves none out (overlayEvents), and for an overlay
// without a place of its own.
type readOverlay struct {
	kind screen.EventKind
	rect screen.Rect
}

// sbWait bounds a read's wait for the look at SpringBoard it started, once
// it has the app's tree: a banner that came since the last look lies over
// the app now, and a tap aimed at what it covers would open it (GitHub
// issue #330).
const sbWait = time.Second

// kickSpringBoard starts a look at SpringBoard's overlays, unless one is
// under way, and returns a channel closed when the look in flight ends.
// The look runs on its own deadline: a request cut short would spoil the
// session. Within sbRecheck of a failed look it starts none, unless force
// is set: a tap's check (NewOverlays) looks again, as it has nothing else
// to go by (GitHub issue #330).
func (d *Device) kickSpringBoard(rax *raxSession, force bool) <-chan struct{} {
	w := &d.sb
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.running != nil {
		return w.running
	}
	if !force && !w.failedAt.IsZero() && time.Since(w.failedAt) < sbRecheck {
		done := make(chan struct{})
		close(done)
		return done
	}
	done := make(chan struct{})
	w.running = done
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*sbLimits.Budget+2*raxRequestTimeout)
		defer cancel()
		p, err := d.probeSpringBoard(ctx, rax)
		w.mu.Lock()
		if err != nil {
			w.failedAt = time.Now()
		} else {
			w.last, w.failedAt = p, time.Time{}
		}
		w.running = nil
		w.mu.Unlock()
		close(done)
	}()
	return done
}

// springBoardOverlays returns what SpringBoard shows over the app in
// front: the result of the look started for this read when it ends within
// wait, else of the last one if it is recent.
func (d *Device) springBoardOverlays(done <-chan struct{}, wait time.Duration) ([]sbOverlay, bool) {
	t := time.NewTimer(wait)
	select {
	case <-done:
	case <-t.C:
	}
	t.Stop()
	w := &d.sb
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil || w.last.front || time.Since(w.last.at) > 5*time.Second {
		return nil, false
	}
	return w.last.overlays, true
}

// noteReadOverlays keeps a read's pixels per point, turn for SpringBoard's
// frames and screen size, and what it made of the overlays it showed
// (over, with frames as SpringBoard gave them), for NewOverlays.
func (d *Device) noteReadOverlays(scale float64, q quarter, w, h int, over []sbOverlay) {
	read := make(map[[2]uint64]readOverlay, len(over))
	for _, o := range over {
		ro := readOverlay{kind: overlayKind(o.els)}
		if ro.kind != screen.EventToast {
			ro.rect = overlayRect(turnOverlay(o, q, scale, w, h), scale, w, h)
		}
		read[o.key] = ro
	}
	d.sb.mu.Lock()
	d.sb.scale, d.sb.turn, d.sb.width, d.sb.height, d.sb.read = scale, q, w, h, read
	d.sb.mu.Unlock()
}

// errOverlayLookFailed says that NewOverlays's looks at SpringBoard
// failed: it could not tell, though it had a way to look.
var errOverlayLookFailed = errors.New("the look at SpringBoard's overlays failed")

// NewOverlays returns where SpringBoard's overlays lie over the app in
// front now that the last read did not leave the app's elements out under,
// from a look begun after the call (driver.OverlayChecker): a tap's last
// check before it touches. The look runs on its own deadline
// (kickSpringBoard); the call waits for it until ctx ends. What the look
// found is logged, the status bar's items too, so that a report shows what
// the tap met.
func (d *Device) NewOverlays(ctx context.Context) ([]screen.Rect, error) {
	rax, err, ok := d.raxHeld(d.tunnelOnly())
	if !ok || err != nil || rax == nil {
		return nil, driver.ErrNoOverlayLook // no session to look with: dialing one takes too long
	}
	w := &d.sb
	w.mu.Lock()
	scale, q, sw, sh, read := w.scale, w.turn, w.width, w.height, w.read
	w.mu.Unlock()
	if scale <= 0 || sw <= 0 || sh <= 0 {
		return nil, driver.ErrNoOverlayLook // no read yet to place overlays with
	}
	begun := time.Now()
	// A look in flight may have begun before the banner came: wait for it
	// to end, then begin one.
	for range 2 {
		select {
		case <-d.kickSpringBoard(rax, true):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		w.mu.Lock()
		p := w.last
		w.mu.Unlock()
		if p == nil || p.at.Before(begun) {
			continue
		}
		out, seen := newOverlayRects(p, read, scale, q, sw, sh)
		if d.log != nil {
			d.log.Info("iphone: overlays before a tap", "device", d.info.ID, "springboard_front", p.front,
				"overlays", strings.Join(seen, "; "), "status_bar", strings.Join(statusLines(p, scale, q, sw, sh), "; "))
		}
		return out, nil
	}
	return nil, errOverlayLookFailed
}

// newOverlayRects returns the places, their frames turned q as turnOverlay
// says, where the overlays p found would take a tap that the read (read)
// aimed at the app: an overlay the read did not show, status banners too
// (a banner sliding in may have no button yet, GitHub issue #330); one
// whose kind changed since (a banner the read took for a status banner,
// whose elements under it it kept); and one that now reaches beyond where
// the read left the app's elements out. A status banner the read showed
// counts no more. It also returns a line on each overlay p found, for the
// log.
func newOverlayRects(p *sbProbe, read map[[2]uint64]readOverlay, scale float64, q quarter, w, h int) ([]screen.Rect, []string) {
	if p.front {
		return nil, nil
	}
	var out []screen.Rect
	var seen []string
	for _, o := range p.overlays {
		kind := overlayKind(o.els)
		r := overlayRect(turnOverlay(o, q, scale, w, h), scale, w, h)
		prev, shown := read[o.key]
		var why string
		switch {
		case r.Empty():
			why = "no place"
		case !shown:
			why = "new"
		case prev.kind != kind:
			why = "was " + string(prev.kind)
		case kind == screen.EventToast:
			why = "" // the read showed it, and it takes no touch the read left to the app
		case !rectWithin(r, prev.rect):
			why = "moved"
		}
		counts := why != "" && why != "no place"
		if counts {
			out = append(out, r)
		}
		state := "read"
		switch {
		case counts:
			state = "covers (" + why + ")"
		case why == "no place":
			state = why
		}
		seen = append(seen, fmt.Sprintf("%d %s %d,%d %dx%d %s", o.key[1], kind, r.X, r.Y, r.W, r.H, state))
	}
	return out, seen
}

// statusLines describes the status bar's items p found, each as
// "<id> x,y wxh traits=<hex>", with " button" when it or an element in it
// is a button and then its label (a breadcrumb names the app it goes back
// to). A cached item was present by ID, but its frame, traits and label
// are from the first look that found it. Frames are turned q as turnOverlay says.
func statusLines(p *sbProbe, scale float64, q quarter, w, h int) []string {
	var out []string
	for _, o := range p.status {
		if len(o.els) == 0 {
			continue
		}
		r := overlayRect(turnOverlay(o, q, scale, w, h), scale, w, h)
		line := fmt.Sprintf("%d %d,%d %dx%d traits=%#x", o.key[1], r.X, r.Y, r.W, r.H, o.els[0].Traits)
		for _, e := range o.els {
			if e.Traits&traitButton != 0 {
				line += " button " + strconv.Quote(shortLabel(e.Label))
				break
			}
		}
		if o.cached {
			line += " (cached)"
		}
		out = append(out, line)
	}
	return out
}

// shortLabel cuts a label for the log.
func shortLabel(s string) string {
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "…"
	}
	return s
}

// rectWithin reports whether r lies inside outer.
func rectWithin(r, outer screen.Rect) bool {
	return !outer.Empty() && r.X >= outer.X && r.Y >= outer.Y && r.X+r.W <= outer.X+outer.W && r.Y+r.H <= outer.Y+outer.H
}

// probeSpringBoard reads SpringBoard's children that are not the status
// bar's, each with what lies below it, and lists the status bar's.
func (d *Device) probeSpringBoard(ctx context.Context, rax *raxSession) (*sbProbe, error) {
	app, err := d.springBoardApp(ctx, rax)
	if err != nil {
		return nil, err
	}
	front, err := rax.frontmostApp(ctx)
	if err != nil {
		return nil, err
	}
	p := &sbProbe{at: time.Now()}
	if front.PID == app.PID {
		p.front = true
		return p, nil
	}
	r, err := rax.request(ctx, axpRequest{Type: axpReqAttributes, Client: raxClientType, Object: app,
		Params: map[string]any{"attributes": []int{axpAttrChildren, axpAttrNavigationOrder}}})
	if err != nil {
		return nil, err
	}
	ad, _ := r.Result.(axpDict)
	_, kids := raxElementFrom(app, ad, -1, 0)
	w := &d.sb
	for _, k := range kids {
		w.mu.Lock()
		st, status := w.status[k.ID]
		w.mu.Unlock()
		if status {
			st.cached = true
			p.status = append(p.status, st)
			continue
		}
		els, _, err := rax.walkFrom(ctx, k, sbLimits, nil)
		if err != nil {
			return nil, err
		}
		if len(els) == 0 {
			continue
		}
		o := sbOverlay{key: [2]uint64{uint64(k.PID), k.ID}, els: els}
		if els[0].Traits&traitStatusBar != 0 {
			w.mu.Lock()
			if w.status == nil {
				w.status = map[uint64]sbOverlay{}
			}
			w.status[k.ID] = o
			w.mu.Unlock()
			p.status = append(p.status, o)
			continue
		}
		p.overlays = append(p.overlays, o)
	}
	return p, nil
}

// springBoardApp returns SpringBoard's application element, found through
// its pid in the process list.
func (d *Device) springBoardApp(ctx context.Context, rax *raxSession) (*axpObject, error) {
	w := &d.sb
	w.mu.Lock()
	app := w.app
	w.mu.Unlock()
	if app != nil {
		return app, nil
	}
	procs, err := d.processPaths(ctx)
	if err != nil {
		return nil, err
	}
	pid := 0
	for p, exe := range procs {
		if strings.HasPrefix(exe, "/System/Library/CoreServices/SpringBoard.app/") {
			pid = int(p)
		}
	}
	if pid == 0 {
		return nil, errNoSpringBoard
	}
	app, err = rax.appObject(ctx, pid)
	if err != nil {
		return nil, err
	}
	w.mu.Lock()
	w.pid, w.app = pid, app
	w.mu.Unlock()
	return app, nil
}

// noteFront tells the watch which application a read found in front: when
// it is SpringBoard, its element is that one.
func (d *Device) noteFront(front *axpObject, isSpringBoard bool) {
	if !isSpringBoard {
		return
	}
	w := &d.sb
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.app == nil || w.app.PID != front.PID || w.app.ID != front.ID {
		w.app, w.pid, w.status = front, front.PID, nil
		w.failedAt = time.Time{}
	}
}

var errNoSpringBoard = errors.New("SpringBoard is not running")

// springBoardElement returns SpringBoard's application element, if known.
func (d *Device) springBoardElement() *axpObject {
	d.sb.mu.Lock()
	defer d.sb.mu.Unlock()
	return d.sb.app
}

// overlayKind says what an overlay is, as an event kind.
func overlayKind(els []raxElement) screen.EventKind {
	button := false
	for _, e := range els {
		switch {
		case e.Type == xcAlert || e.Type == xcDialog:
			return screen.EventDialog
		case e.Type == xcButton || e.Traits&traitButton != 0 || e.AXRole == axpRoleButton:
			button = true
		}
	}
	if button {
		return screen.EventNotification
	}
	return screen.EventToast
}

// overlayText is what an overlay says: its elements' labels and values as
// agents read them, in order, each once.
func overlayText(els []raxElement) string {
	var parts []string
	seen := map[string]bool{}
	for _, e := range els {
		if !e.IsElement || !e.Visible {
			continue
		}
		role, _ := raxRole(e, false)
		l := strings.TrimSpace(raxLabel(e, role))
		if l == "" || seen[l] {
			continue
		}
		seen[l] = true
		parts = append(parts, l)
	}
	text := strings.Join(parts, ", ")
	if r := []rune(text); len(r) > maxEventText {
		text = string(r[:maxEventText]) + "…"
	}
	return text
}

// maxEventText bounds an event's text, in characters.
const maxEventText = 300

// overlayRect is the part of the screen an overlay covers, in pixels, from
// the frames of SpringBoard's own elements (another process's, such as a
// live activity's, have frames of their own only).
func overlayRect(o sbOverlay, scale float64, w, h int) screen.Rect {
	var r screen.Rect
	for _, e := range o.els {
		if e.HasFrame && e.Object.PID == int(o.key[0]) {
			r = union(r, pixelRect(e.Frame, scale, w, h))
		}
	}
	return r
}

// overlayEvents turns what SpringBoard shows into events, each overlay
// once while it stays, and returns the overlays' places, to leave out the
// app's elements under them, the dialogs' elements, to list, and an
// element for each notification shown (notificationElement).
func (d *Device) overlayEvents(ctx context.Context, over []sbOverlay, scale float64, w, h int) (evs []screen.Event, covered []screen.Rect, dialog []raxElement, notes []screen.Element) {
	sw := &d.sb
	sw.mu.Lock()
	now := map[[2]uint64]bool{}
	var fresh []sbOverlay
	for _, o := range over {
		now[o.key] = true
		if !sw.shown[o.key] {
			fresh = append(fresh, o)
		}
	}
	sw.shown = now
	posted := map[[2]uint64]string{}
	for k, app := range sw.posted {
		if now[k] {
			posted[k] = app
		}
	}
	sw.mu.Unlock()
	for _, o := range fresh {
		kind := overlayKind(o.els)
		text := overlayText(o.els)
		if text == "" {
			continue
		}
		ev := screen.Event{Kind: kind, Text: text}
		if kind == screen.EventNotification {
			ev.App, ev.Text = d.postingApp(ctx, text)
			posted[o.key] = ev.App
		}
		evs = append(evs, ev)
	}
	sw.mu.Lock()
	sw.posted = posted
	sw.mu.Unlock()
	for _, o := range over {
		kind := overlayKind(o.els)
		if kind == screen.EventToast {
			continue // a status banner, gone in a moment
		}
		r := overlayRect(o, scale, w, h)
		if !r.Empty() {
			covered = append(covered, r)
		}
		switch kind {
		case screen.EventDialog:
			dialog = append(dialog, o.els...)
		case screen.EventNotification:
			if e, ok := notificationElement(o, r, posted[o.key]); ok {
				notes = append(notes, e)
			}
		}
	}
	return evs, covered, dialog, notes
}

// notificationElement is the element that stands for a notification
// SpringBoard shows over the app: its whole text, its app's name first, as
// a button (a tap opens the app), at its place r; app is the bundle id of
// the app that posted it, if known. A banner whose frames are another
// process's has no place: the gateway then withholds a screenshot of a
// blocked app's.
func notificationElement(o sbOverlay, r screen.Rect, app string) (screen.Element, bool) {
	text := overlayText(o.els)
	if text == "" {
		return screen.Element{}, false
	}
	return screen.Element{Role: screen.RoleButton, Label: text, Bounds: r, Source: screen.SourceTree,
		Path: springBoard, ID: screen.NotificationID(app)}, true
}

// dialogElements turns the elements of SpringBoard's alerts into screen
// elements, as children of SpringBoard's application element.
func dialogElements(app *axpObject, els []raxElement, scale float64, w, h int) []screen.Element {
	if app == nil || len(els) == 0 {
		return nil
	}
	tree := make([]raxElement, 0, len(els)+1)
	tree = append(tree, raxElement{Object: app, Parent: -1})
	base := 1
	for _, e := range els {
		if e.Parent < 0 {
			base = len(tree) // a new overlay's top element
			e.Parent = 0
		} else {
			e.Parent += base
		}
		tree = append(tree, e)
	}
	out, _, _ := raxScreenElements(tree, scale, w, h, springBoard)
	return out
}

// postingApp finds the app a banner names first ("Messages, Anna, Lunch?"),
// and returns its bundle id, which blocks and filters go by, and the rest
// of the text. Without one the text stays whole.
func (d *Device) postingApp(ctx context.Context, text string) (string, string) {
	name, rest, ok := strings.Cut(text, ", ")
	if !ok {
		return "", text
	}
	if app, found := d.appByName(ctx, name); found {
		return app.ID, rest
	}
	return "", text
}
