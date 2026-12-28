package ios

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// sbEl is an element of SpringBoard (pid 37) in an overlay's subtree.
func sbEl(id uint64, parent, typ int, traits uint64, label string, f axpRect) raxElement {
	return raxElement{Object: &axpObject{PID: 37, ID: id}, Parent: parent, Type: typ, Traits: traits, Label: label,
		Frame: f, HasFrame: true, IsElement: true, Visible: true, Enabled: true}
}

func timerAlert() sbOverlay {
	els := []raxElement{
		sbEl(500, -1, xcAlert, 0, "", axpRect{0, 0, 375, 812}),
		sbEl(501, 0, xcStaticText, traitStaticText, "Timer", axpRect{40, 300, 295, 30}),
		sbEl(502, 0, xcButton, traitButton, "Stop", axpRect{40, 380, 140, 44}),
		sbEl(503, 0, xcButton, traitButton, "Repeat", axpRect{195, 380, 140, 44}),
	}
	els[0].IsElement = false
	return sbOverlay{key: [2]uint64{37, 500}, els: els}
}

func banner() sbOverlay {
	return sbOverlay{key: [2]uint64{37, 600}, els: []raxElement{
		sbEl(600, -1, 0, traitButton, "Messages, Anna, Your code is 123456", axpRect{8, 10, 359, 80}),
	}}
}

func TestOverlayKind(t *testing.T) {
	if k := overlayKind(timerAlert().els); k != screen.EventDialog {
		t.Errorf("an alert is %s", k)
	}
	if k := overlayKind(banner().els); k != screen.EventNotification {
		t.Errorf("a banner is %s", k)
	}
	hud := []raxElement{sbEl(700, -1, xcStaticText, traitStaticText, "Silent Mode", axpRect{100, 10, 175, 36})}
	if k := overlayKind(hud); k != screen.EventToast {
		t.Errorf("a status banner is %s", k)
	}
}

func TestOverlayText(t *testing.T) {
	if got := overlayText(timerAlert().els); got != "Timer, Stop, Repeat" {
		t.Errorf("alert text %q", got)
	}
	long := []raxElement{sbEl(1, -1, xcStaticText, 0, strings.Repeat("a", 400), axpRect{0, 0, 10, 10})}
	if got := []rune(overlayText(long)); len(got) != maxEventText+1 {
		t.Errorf("long text kept %d characters", len(got))
	}
}

func TestOverlayEvents(t *testing.T) {
	ctx := context.Background()
	d := &Device{apps: &appCatalog{apps: []driver.App{{ID: "com.apple.MobileSMS", Name: "Messages"}}, at: time.Now()}}
	d.sb.app = &axpObject{PID: 37, ID: 1, IsApp: true}
	over := []sbOverlay{timerAlert(), banner()}
	evs, covered, dlg, notes := d.overlayEvents(ctx, over, 3, 1125, 2436)
	if len(evs) != 2 || evs[0].Kind != screen.EventDialog || evs[0].Text != "Timer, Stop, Repeat" {
		t.Fatalf("events %+v", evs)
	}
	if evs[1].Kind != screen.EventNotification || evs[1].App != "com.apple.MobileSMS" || evs[1].Text != "Anna, Your code is 123456" {
		t.Errorf("banner event %+v; want the app's bundle id and the rest of the text", evs[1])
	}
	if len(covered) != 2 || covered[1] != (screen.Rect{X: 24, Y: 30, W: 1077, H: 240}) {
		t.Errorf("covered %v", covered)
	}
	els := dialogElements(d.springBoardElement(), dlg, 3, 1125, 2436)
	var labels []string
	for _, e := range els {
		labels = append(labels, e.Role+" "+e.Label)
		if !strings.HasPrefix(e.Path, springBoard) {
			t.Errorf("%q has path %q", e.Label, e.Path)
		}
	}
	if strings.Join(labels, "; ") != "text Timer; button Stop; button Repeat" {
		t.Errorf("dialog elements: %v", labels)
	}
	// The banner is an element too, with its place, its whole text and
	// the app that posted it, for the gateway to mask and hide.
	wantNote := screen.Element{Role: screen.RoleButton, Label: "Messages, Anna, Your code is 123456", Source: screen.SourceTree,
		Bounds: screen.Rect{X: 24, Y: 30, W: 1077, H: 240}, Path: springBoard, ID: "pinky:notification:com.apple.MobileSMS"}
	if len(notes) != 1 || !sameElement(notes[0], wantNote) {
		t.Errorf("notification elements %+v", notes)
	}
	// While they stay, they are not reported again, but the banner is
	// listed on every read; once gone and back, they are reported.
	evs, _, _, notes = d.overlayEvents(ctx, over, 3, 1125, 2436)
	if len(evs) != 0 {
		t.Errorf("reported again: %+v", evs)
	}
	if len(notes) != 1 || notes[0].ID != wantNote.ID {
		t.Errorf("the banner on a later read: %+v", notes)
	}
	d.overlayEvents(ctx, nil, 3, 1125, 2436)
	if evs, _, _, notes := d.overlayEvents(ctx, over[:1], 3, 1125, 2436); len(evs) != 1 || len(notes) != 0 {
		t.Errorf("an alert that came back: %+v %+v", evs, notes)
	}
}

func sameElement(a, b screen.Element) bool {
	return a.Role == b.Role && a.Label == b.Label && a.Source == b.Source && a.Bounds == b.Bounds && a.Path == b.Path && a.ID == b.ID
}

// A banner of an app the phone's apps do not name, and one whose frames
// are another process's: listed without the app, and without a place.
func TestNotificationElementUnknown(t *testing.T) {
	d := &Device{apps: &appCatalog{apps: []driver.App{{ID: "com.apple.MobileSMS", Name: "Messages"}}, at: time.Now()}}
	live := sbOverlay{key: [2]uint64{37, 700}, els: []raxElement{
		{Object: &axpObject{PID: 90, ID: 1}, Parent: -1, Traits: traitButton, Label: "Northbank, Card charged",
			Frame: axpRect{8, 10, 359, 80}, HasFrame: true, IsElement: true, Visible: true, Enabled: true},
	}}
	_, covered, _, notes := d.overlayEvents(context.Background(), []sbOverlay{live}, 3, 1125, 2436)
	if len(covered) != 0 || len(notes) != 1 || notes[0].ID != "pinky:notification" || !notes[0].Bounds.Empty() ||
		notes[0].Label != "Northbank, Card charged" {
		t.Fatalf("covered %v, notes %+v", covered, notes)
	}
}

// The app's elements under a banner are left out; an alert's buttons are
// listed after the app's.
func TestRAXScreenElementsUnderBanner(t *testing.T) {
	els := []raxElement{
		{Object: &axpObject{PID: 5, ID: 100, IsApp: true}, Parent: -1, Label: "Notes", Frame: axpRect{0, 0, 375, 812}, HasFrame: true, Type: 1},
		{Object: &axpObject{PID: 5, ID: 1}, Parent: 0, Type: xcButton, Label: "Back", Frame: axpRect{8, 50, 60, 30}, HasFrame: true, IsElement: true, Visible: true, Enabled: true},
		{Object: &axpObject{PID: 5, ID: 2}, Parent: 0, Type: xcTextView, Label: "Note", Frame: axpRect{0, 120, 375, 600}, HasFrame: true, IsElement: true, Visible: true, Enabled: true},
	}
	got, _, _ := raxScreenElements(els, 3, 1125, 2436, "com.apple.mobilenotes", screen.Rect{X: 24, Y: 30, W: 1077, H: 240})
	if len(got) != 1 || got[0].Label != "Note" {
		t.Errorf("elements %+v; want the Back button under the banner left out", got)
	}
}

// A read waits, up to its bound, for the look at SpringBoard it started: a
// banner that came since the last look is over the app now, and the read
// leaves out what it covers (GitHub issue #330).
func TestSpringBoardOverlaysWaitsForLook(t *testing.T) {
	d := &Device{}
	d.sb.last = &sbProbe{at: time.Now()} // the last look: nothing over the app
	done := make(chan struct{})
	go func() {
		time.Sleep(50 * time.Millisecond)
		d.sb.mu.Lock()
		d.sb.last = &sbProbe{overlays: []sbOverlay{banner()}, at: time.Now()}
		d.sb.mu.Unlock()
		close(done)
	}()
	over, ok := d.springBoardOverlays(done, time.Second)
	if !ok || len(over) != 1 || over[0].key != banner().key {
		t.Fatalf("overlays %+v, %v; want the banner the look in flight found", over, ok)
	}
	// A look that does not end in time leaves the last one's result.
	over, ok = d.springBoardOverlays(make(chan struct{}), 10*time.Millisecond)
	if !ok || len(over) != 1 {
		t.Fatalf("overlays %+v, %v", over, ok)
	}
}

// Before a tap, what the last read showed counts only where it left the
// app's elements out: an alert it showed does not, a banner it did not
// does. A status banner that came since counts too, as a banner sliding
// in may have no button yet (GitHub issue #330); one the read showed does
// not. On SpringBoard's own screen nothing applies.
func TestNewOverlayRects(t *testing.T) {
	hud := sbOverlay{key: [2]uint64{37, 700}, els: []raxElement{
		sbEl(700, -1, xcStaticText, traitStaticText, "Silent Mode", axpRect{100, 10, 175, 36})}}
	p := &sbProbe{overlays: []sbOverlay{timerAlert(), banner(), hud}, at: time.Now()}
	d := &Device{}
	d.noteReadOverlays(3, 0, 1125, 2436, []sbOverlay{timerAlert(), hud})
	got, seen := newOverlayRects(p, d.sb.read, 3, 0, 1125, 2436)
	if len(got) != 1 || got[0] != (screen.Rect{X: 24, Y: 30, W: 1077, H: 240}) {
		t.Errorf("new overlays %v; want the banner alone", got)
	}
	want := []string{"500 dialog 0,0 1125x2436 read", "600 notification 24,30 1077x240 covers (new)", "700 toast 300,30 525x108 read"}
	if strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Errorf("logged %q, want %q", seen, want)
	}
	if got, _ := newOverlayRects(p, nil, 3, 0, 1125, 2436); len(got) != 3 {
		t.Errorf("after a read that showed none: %v", got)
	}
	if got, _ := newOverlayRects(&sbProbe{front: true, overlays: p.overlays}, nil, 3, 0, 1125, 2436); len(got) != 0 {
		t.Errorf("with SpringBoard in front: %v", got)
	}
}

// A banner the read saw while it slid in, with no button yet, was a status
// banner to it, and the app's Back button under it stayed listed. Once the
// banner has its button, a tap on Back would open it: it counts, though
// SpringBoard kept its ID (GitHub issue #330). So does a banner that came
// down further than the read saw it.
func TestNewOverlayRectsChanged(t *testing.T) {
	sliding := sbOverlay{key: banner().key, els: []raxElement{
		sbEl(600, -1, xcStaticText, traitStaticText, "Messages, Anna", axpRect{8, 0, 359, 40})}}
	d := &Device{}
	d.noteReadOverlays(3, 0, 1125, 2436, []sbOverlay{sliding})
	if ro := d.sb.read[banner().key]; ro.kind != screen.EventToast || !ro.rect.Empty() {
		t.Fatalf("the read made %+v of a status banner; want no place left out", ro)
	}
	p := &sbProbe{overlays: []sbOverlay{banner()}, at: time.Now()}
	got, seen := newOverlayRects(p, d.sb.read, 3, 0, 1125, 2436)
	if len(got) != 1 || !got[0].Contains(screen.Point{X: 93, Y: 228}) || len(seen) != 1 || !strings.HasSuffix(seen[0], "covers (was toast)") {
		t.Errorf("a banner that got its button: %v %q", got, seen)
	}

	half := banner()
	half.els[0].Frame = axpRect{8, -40, 359, 80}
	d.noteReadOverlays(3, 0, 1125, 2436, []sbOverlay{half})
	if got, seen := newOverlayRects(p, d.sb.read, 3, 0, 1125, 2436); len(got) != 1 || !strings.HasSuffix(seen[0], "covers (moved)") {
		t.Errorf("a banner that came down further: %v %q", got, seen)
	}
	d.noteReadOverlays(3, 0, 1125, 2436, []sbOverlay{banner()})
	if got, seen := newOverlayRects(p, d.sb.read, 3, 0, 1125, 2436); len(got) != 0 || !strings.HasSuffix(seen[0], " read") {
		t.Errorf("the banner where the read saw it: %v %q", got, seen)
	}
}

// The read records what it showed and how it placed it; without a session
// to look with, NewOverlays says it cannot tell, and the tap goes ahead.
func TestNewOverlaysNoSession(t *testing.T) {
	d := &Device{}
	d.noteReadOverlays(3, 0, 1125, 2436, []sbOverlay{banner()})
	if ro, ok := d.sb.read[banner().key]; !ok || ro.kind != screen.EventNotification || d.sb.scale != 3 || d.sb.width != 1125 || d.sb.height != 2436 {
		t.Fatalf("noted read %v, scale %v, size %dx%d", d.sb.read, d.sb.scale, d.sb.width, d.sb.height)
	}
	if _, err := d.NewOverlays(context.Background()); !errors.Is(err, driver.ErrNoOverlayLook) {
		t.Fatalf("a look without a session: %v, want ErrNoOverlayLook", err)
	}
}

// Within sbRecheck of a failed look, a read starts none; a tap's check
// (force) waits for the look in flight like a read does.
func TestKickSpringBoardAfterFailure(t *testing.T) {
	d := &Device{}
	d.sb.failedAt = time.Now()
	select {
	case <-d.kickSpringBoard(nil, false):
	default:
		t.Fatal("a read's kick after a failure started a look")
	}
	if d.sb.running != nil {
		t.Fatal("a look runs")
	}
	running := make(chan struct{})
	d.sb.running = running
	if got := d.kickSpringBoard(nil, true); got != running {
		t.Fatal("a forced kick did not wait for the look in flight")
	}
}

// The log of a tap's check lists the status bar's items, with the label of
// one that is a button: the breadcrumb back to the app that opened this
// one, at the top left, takes a tap there, and the check does not count
// it (GitHub issue #330).
func TestStatusLines(t *testing.T) {
	clock := sbOverlay{key: [2]uint64{37, 800}, els: []raxElement{
		sbEl(800, -1, xcStaticText, traitStatusBar|traitStaticText, "9:41", axpRect{30, 14, 50, 22})}}
	crumb := sbOverlay{key: [2]uint64{37, 801}, els: []raxElement{
		sbEl(801, -1, 0, traitStatusBar|traitButton, "Back to Safari", axpRect{16, 36, 80, 16})}}
	got := statusLines(&sbProbe{status: []sbOverlay{clock, crumb}}, 3, 0, 1125, 2436)
	want := []string{"800 90,42 150x66 traits=0x800040", `801 48,108 240x48 traits=0x800001 button "Back to Safari"`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("logged %q, want %q", got, want)
	}
}

func TestStatusLinesMarkCachedItems(t *testing.T) {
	d := &Device{}
	d.noteFront(&axpObject{PID: 37, ID: 1, IsApp: true}, true)
	crumb := sbEl(801, -1, 0, traitStatusBar|traitButton, "Back to Safari", axpRect{16, 36, 80, 16})
	reads := 0
	s := idleRAX()
	s.answer = func(r axpRequest) (*axpResponse, error) {
		resp := &axpResponse{RequestType: r.Type}
		switch {
		case r.Type == axpReqFrontmostApp:
			resp.Result = &axpObject{PID: 42, ID: 1, IsApp: true}
		case r.Type == axpReqAttributes && r.Object.IsApp:
			resp.Result = axpDict{axpAttrChildren: []any{crumb.Object}}
		case r.Type == axpReqAttributes && r.Object.ID == 801:
			reads++
			resp.Result = axpDict{axpAttrFrame: crumb.Frame, axpAttrLabel: crumb.Label, axpAttrTraits: crumb.Traits}
		default:
			t.Fatalf("unexpected request: %+v", r)
		}
		return resp, nil
	}
	check := func(want string, wantReads int) {
		t.Helper()
		p, err := d.probeSpringBoard(t.Context(), s)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(statusLines(p, 3, 0, 1125, 2436), "|")
		if got != want || reads != wantReads || len(p.overlays) != 0 {
			t.Errorf("logged %q, reads %d, overlays %d; want %q, %d reads and no overlays", got, reads, len(p.overlays), want, wantReads)
		}
	}
	const first = `801 48,108 240x48 traits=0x800001 button "Back to Safari"`
	check(first, 1)
	crumb.Label, crumb.Frame = "Back to Mail", axpRect{20, 36, 60, 16}
	check(first+" (cached)", 1)
	d.noteFront(&axpObject{PID: 37, ID: 2, IsApp: true}, true)
	check(`801 60,108 180x48 traits=0x800001 button "Back to Mail"`, 2)
}
