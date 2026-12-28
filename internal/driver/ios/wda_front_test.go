package ios

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

const (
	bankID     = "com.bank.app"
	memoID     = "com.memo.app"
	frontBoard = `{"bundleId":"com.apple.springboard","name":"","pid":4}`
	memoFront  = `{"bundleId":"com.memo.app","name":"","pid":9}`
	frontDock  = `{"bundleId":"com.apple.DocumentManager.DockFolderViewService","name":"","pid":5}`
)

// appTree is an app's tree in a window of w x h points, by another name than
// Settings'.
func appTree(label string, w, h float64, more ...map[string]any) string {
	n := shownApp(w, h, more...)
	n["label"] = label
	return treeJSON(n)
}

// dockTree is the tree of the Dock's service, which holds nothing.
func dockTree() string {
	return treeJSON(treeNode("Application", "", "DockFolderViewService", 0, 0, 834, 1210, treeNode("Window", "", "", 0, 0, 834, 1210)))
}

// home is the home screen's window, which a window over it takes out of
// SpringBoard's tree.
func boardHome(cards ...map[string]any) string {
	return treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Icon", "Maps", "Maps", 100, 200, 68, 90)),
		treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, cards...),
		treeNode("Window", "", "", 0, 0, 834, 1210,
			treeNode("Other", "user icon list view", "", 91, 1095, 457, 107, treeNode("Icon", "Safari", "Safari", 198, 1114, 68, 69)))))
}

// newFrontPad is an iPad whose WebDriverAgent names front, whose tree is
// source, while SpringBoard's tree is board and the picture shows an app in
// a window at win.
func newFrontPad(t *testing.T, win wdaRect, front, source, board string) *windowPad {
	t.Helper()
	p := newWindowPad(t, win, "0")
	p.shows(win, "Title", "General", "Storage", "Keyboard")
	p.app, p.source, p.cards = front, source, board
	p.d.info.OSVersion = "26.5"
	p.trees = map[string]string{bankID: appTree("Bank", win.Width, win.Height), memoID: appTree("Memo", win.Width, win.Height)}
	return p
}

var frontWin = wdaRect{209, 240, 416, 616}

// A blocked app that shows while WebDriverAgent names SpringBoard, a service
// of the Dock's, or an app under it, is not pictured, and the read is of it.
func TestWDAFrontBlocked(t *testing.T) {
	bank := card(bankID, "Bank", frontWin, true)
	whole := card(bankID, "Bank", wdaRect{0, 0, 834, 1210}, false, treeNode("Other", wdaResizeGrabber, "Resize Bank", 814, 1190, 40, 40))
	plain := card(bankID, "Bank", wdaRect{0, 0, 834, 1210}, false) // the mode "Full Screen Apps"
	memo := card(memoID, "Memo", wdaRect{40, 60, 416, 616}, false)
	for _, c := range []struct {
		name, front, source, board string
	}{
		{"SpringBoard in front", frontBoard, boardTree(bank), boardTree(bank)},
		{"SpringBoard in front, the app fills the screen", frontBoard, boardTree(memo, whole), boardTree(memo, whole)},
		{"SpringBoard in front, a card without marks", frontBoard, boardTree(plain), boardTree(plain)},
		{"the Dock's service in front", frontDock, dockTree(), boardTree(bank)},
		{"an app under it in front", `{"bundleId":"com.memo.app","name":"","pid":9}`, appTree("Memo", 416, 616), boardTree(memo, bank)},
	} {
		p := newFrontPad(t, frontWin, c.front, c.source, c.board)
		if strings.Contains(c.name, "fills the screen") || strings.Contains(c.name, "without marks") {
			p.trees[bankID] = appTree("Bank", 834, 1210)
		}
		for i := range 2 {
			before := p.asked("GET /screenshot")
			s, _ := p.read(t, true, mayCapture)
			if s.App != (screen.App{ID: bankID, Name: "Bank"}) {
				t.Errorf("%s: the read names %+v", c.name, s.App)
			}
			for _, e := range s.Elements {
				if e.Source == screen.SourceOCR {
					t.Errorf("%s: OCR's %q came", c.name, e.Label)
				}
			}
			if n := p.asked("GET /screenshot") - before; n > 0 {
				t.Errorf("%s, read %d: %d pictures of a blocked app", c.name, i, n)
			}
		}
	}
}

// The picture on an iPad waits until the cards told what is over the app that
// WebDriverAgent names, one that fills the screen too, read after read.
func TestWDAFrontPictureWaits(t *testing.T) {
	p := newFrontPad(t, frontWin, memoFront, appTree("Memo", 834, 1210), boardTree(card(memoID, "Memo", wdaRect{0, 0, 834, 1210}, true)))
	p.sourceDelay = 50 * time.Millisecond
	for i := range 3 {
		p.normal(t, "a read", memoID)
		if n := p.asked("GET /screenshot"); p.shotAt.Before(p.sourceAt) || n != i+1 {
			t.Errorf("read %d: the picture came before the tree %v, %d pictures", i, p.shotAt.Before(p.sourceAt), n)
		}
	}
}

// WebDriverAgent names an app that fills the screen, and gives its tree,
// while something else shows: a blocked app in it is not pictured.
func TestWDAFrontOverFullScreen(t *testing.T) {
	whole := wdaRect{0, 0, 834, 1210}
	memo, marked := card(memoID, "Memo", whole, false), card(memoID, "Memo", whole, true)
	strip := card(bankID, "Bank", wdaRect{801, 304, 314, 482}, false)
	switcher := boardTree(card(memoID, "Memo", wdaRect{214, 423, 406, 588}, false), card(bankID, "Bank", wdaRect{315, 84, 203, 299}, false))
	for _, c := range []struct {
		name, os, board, app string
		shots                int
	}{
		{"nothing over it", "18.5", boardTree(memo), memoID, 1},
		{"nothing over it", "26.5", boardTree(marked), memoID, 1},
		{"nothing over it", "27.0", boardTree(marked), memoID, 1},
		{"nothing over it, Full Screen Apps", "26.5", boardTree(memo), memoID, 1},
		{"Slide Over", "18.5", boardTree(memo, card(bankID, "Bank", wdaRect{490, 24, 320, 1162}, false)), "", 0},
		{"a window on top", "26.5", boardTree(memo, card(bankID, "Bank", frontWin, true)), bankID, 0},
		{"the app switcher", "18.5", switcherBoard(), "", 0},
		{"the app switcher", "26.5", switcher, "", 0},
		{"the home screen", "26.5", boardHome(), springBoard, 1},
		{"the home screen with a strip", "26.5", boardHome(strip), springBoard, 0},
		{"no answer", "26.5", "{", "", 0},
		{"no answer", "18.5", "{", "", 0},
	} {
		p := newFrontPad(t, frontWin, memoFront, appTree("Memo", 834, 1210), c.board)
		p.d.info.OSVersion = c.os
		for i := range 2 {
			s, at := p.read(t, true, mayCapture)
			if s.App.ID != c.app || p.asked("GET /screenshot") != c.shots*(i+1) || c.app == "" && len(s.Elements) != 0 || strings.Contains(s.Render(), "ocr ") != (c.shots > 0) {
				t.Errorf("%s on %s: %d pictures: %s", c.name, c.os, p.asked("GET /screenshot"), s.Render())
			}
			if c.app == memoID && at["General"].Bounds.Empty() {
				t.Errorf("%s on %s: General has no place", c.name, c.os)
			}
		}
	}
}

// The app in front changed while the phone built the tree: the read is of
// the app the cards show, with that app's own tree.
func TestWDAFrontChanged(t *testing.T) {
	whole := wdaRect{0, 0, 834, 1210}
	for _, c := range []struct{ name, first, then, source, app string }{
		{"from Memo to the bank, Memo's tree", memoFront, `{"bundleId":"com.bank.app","name":"","pid":7}`, "Memo", bankID},
		{"from Memo to the bank, its tree", memoFront, `{"bundleId":"com.bank.app","name":"","pid":7}`, "Bank", bankID},
		{"from the bank to Memo", `{"bundleId":"com.bank.app","name":"","pid":7}`, memoFront, "Memo", memoID},
		{"from the home screen to Memo", frontBoard, memoFront, "Memo", memoID},
		{"from Memo to an app without a name", memoFront, `{"bundleId":"com.bank.app","name":"","pid":7}`, "Memo", bankID},
	} {
		name := map[string]string{bankID: "Bank", memoID: "Memo"}[c.app]
		if strings.Contains(c.name, "without a name") {
			name = ""
		}
		p := newFrontPad(t, frontWin, c.first, appTree(c.source, 834, 1210), boardTree(card(c.app, name, whole, true)))
		p.appThen, p.sourceDelay = c.then, 50*time.Millisecond
		p.trees = map[string]string{bankID: appTree("Bank", 834, 1210, treeNode("Button", "", "Pay", 300, 900, 100, 44)), memoID: appTree("Memo", 834, 1210)}
		s, at := p.read(t, true, mayCapture)
		if s.App.ID != c.app || (p.asked("GET /screenshot") > 0) != (c.app == memoID) || at["General"].Bounds.Empty() {
			t.Errorf("%s: %d pictures: %s", c.name, p.asked("GET /screenshot"), s.Render())
		}
		if _, ok := at["Pay"]; ok != (c.source == "Memo" && c.app == bankID) {
			t.Errorf("%s: the bank's own tree %v", c.name, ok)
		}
	}
}

// searchTree is Spotlight's own tree, whose label is in the iPad's language.
func searchTree() string {
	return appTree("聚焦", 834, 1210, treeNode("TextField", "SpotlightSearchField", "搜索", 158, 48, 500, 44))
}

// Spotlight has no card, but a window of its own, and is read as an app over
// the home screen and over apps, without its tree too. It is pictured only
// when each app under it may be. Not without that window.
func TestWDAFrontSpotlight(t *testing.T) {
	const front = `{"bundleId":"com.apple.Spotlight","name":"","pid":6}`
	overlay := treeNode("Window", "SBTransientOverlayWindow", "", 0, 0, 834, 1210)
	board := func(nodes ...map[string]any) string {
		return treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210, nodes...))
	}
	under := func(app string, r wdaRect) map[string]any {
		return treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, card(app, "Under", r, true))
	}
	spotlit := func(app string) string {
		return board(treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Icon", "Maps", "Maps", 380, 90, 68, 90)), // under General
			treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, card(app, "Strip", wdaRect{801, 304, 314, 482}, false)), overlay)
	}
	for _, c := range []struct {
		name, board, app string
		shots            int
	}{
		{"over the home screen", board(overlay), spotlight, 1},
		{"beside an allowed app's strip", spotlit(memoID), spotlight, 1},
		{"beside a blocked app's strip", spotlit(bankID), spotlight, 0},
		{"over an allowed app", board(under(memoID, wdaRect{0, 0, 834, 1210}), overlay), spotlight, 1},
		{"over a blocked app", board(under(bankID, wdaRect{0, 0, 834, 1210}), overlay), spotlight, 0},
		{"over a blocked app's window", board(under(bankID, frontWin), overlay), spotlight, 0},
		{"without its window", board(), "", 0},
		{"without its window, over an app", board(under(memoID, wdaRect{0, 0, 834, 1210})), "", 0},
	} {
		for _, slow := range []bool{false, true} {
			p := newFrontPad(t, frontWin, front, searchTree(), c.board)
			if slow {
				p.d.trees.slower(spotlight, treeShallow, time.Now())
			}
			s, at := p.read(t, true, mayCapture)
			if s.App.ID != c.app || p.asked("GET /screenshot") != c.shots || !slow && c.app == spotlight && at["General"].Bounds.Empty() {
				t.Errorf("%s, no tree %v: %d pictures: %s", c.name, slow, p.asked("GET /screenshot"), s.Render())
			}
		}
	}
}

// Spotlight opens, or closes, while the phone builds the tree: one app's
// elements are not listed as the other's, and the next read, made at once,
// has the right ones.
func TestWDAFrontSpotlightChanged(t *testing.T) {
	const search = `{"bundleId":"com.apple.Spotlight","name":"","pid":6}`
	const bankFront = `{"bundleId":"com.bank.app","name":"","pid":7}`
	defer func(w time.Duration) { wdaSettleWait = w }(wdaSettleWait)
	whole := wdaRect{0, 0, 834, 1210}
	over := func(app, name string) string {
		return treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
			treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, card(app, name, whole, true)),
			treeNode("Window", "SBTransientOverlayWindow", "", 0, 0, 834, 1210)))
	}
	pay := func(name string) string {
		return appTree(name, 834, 1210, treeNode("Button", "", "Pay", 300, 900, 100, 44))
	}
	for _, c := range []struct {
		name, first, then, source, next, board, app string
		once                                        string // what a read alone names
		shots                                       int
	}{
		{"opened over the bank", bankFront, search, pay("Bank"), searchTree(), over(bankID, "Bank"), spotlight, "", 0},
		{"opened over Memo", memoFront, search, pay("Memo"), searchTree(), over(memoID, "Memo"), spotlight, "", 1},
		{"opened over an app without a name", memoFront, search, pay(""), searchTree(), over(memoID, ""), spotlight, "", 1},
		{"opened over an app called as Spotlight is", bankFront, search, pay("聚焦"), searchTree(), over(bankID, "聚焦"), spotlight, "", 0},
		{"closed over Memo", search, memoFront, searchTree(), appTree("Memo", 834, 1210), boardTree(card(memoID, "Memo", whole, true)), memoID, memoID, 1},
		{"closed over an app without a name", search, memoFront, searchTree(), appTree("", 834, 1210), boardTree(card(memoID, "", whole, true)), memoID, memoID, 1},
		{"closed over an app called as Spotlight is", search, memoFront, searchTree(), appTree("聚焦", 834, 1210), boardTree(card(memoID, "聚焦", whole, true)), memoID, memoID, 1},
	} {
		for _, again := range []bool{false, true} {
			p := newFrontPad(t, frontWin, c.first, c.source, c.board)
			p.appThen, p.sourceDelay = c.then, 50*time.Millisecond
			p.trees[memoID] = appTree(map[bool]string{true: "", false: "Memo"}[strings.Contains(c.name, "without a name")], 834, 1210)
			wdaSettleWait = time.Millisecond
			ctx, cancel := context.WithCancel(context.Background())
			if !again {
				ctx, cancel = context.WithTimeout(ctx, 20*time.Second)
				wdaSettleWait = time.Minute // no time for a second read
			}
			p.onCards = func() { p.source = c.next }
			s, err := p.d.Observe(ctx, driver.ObserveOptions{OCR: true, MayCapture: mayCapture})
			cancel()
			if err != nil {
				t.Fatal(c.name, err)
			}
			want, shots := c.app, c.shots
			if !again {
				want = c.once
				if want == "" {
					shots = 0
				}
			}
			listed := strings.Contains(s.Render(), `"Pay"`)
			if s.App.ID != want || listed || p.asked("GET /screenshot") != shots || (len(s.Elements) == 0) != (want == "") {
				t.Errorf("%s, read again %v: %d pictures: %s", c.name, again, p.asked("GET /screenshot"), s.Render())
			}
			if found := strings.Contains(s.Render(), "搜索"); found != (want == spotlight) {
				t.Errorf("%s, read again %v: Spotlight's own field %v", c.name, again, found)
			}
		}
	}
}

// Under an alert of SpringBoard's over Spotlight, its buttons are listed.
func TestWDAFrontSpotlightAlert(t *testing.T) {
	board := treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210, treeNode("Window", "SBTransientOverlayWindow", "", 0, 0, 834, 1210),
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Alert", "", "Allow?", 257, 501, 320, 215, treeNode("Button", "", "Allow", 420, 650, 140, 48)))))
	for _, source := range []string{searchTree(), appTree("Bank", 834, 1210)} {
		p := newFrontPad(t, frontWin, `{"bundleId":"com.apple.Spotlight","name":"","pid":6}`, source, board)
		if s, at := p.read(t, false, mayCapture); s.App.ID != spotlight || at["Allow"].Bounds.Empty() || len(s.Elements) != 2 { // the alert and its button
			t.Errorf("%s", s.Render())
		}
	}
}

// Refused inputs count as not done, which the gateway tells the agent.
func TestWDAFrontRefusals(t *testing.T) {
	p := newFrontPad(t, frontWin, memoFront, appTree("Memo", 834, 1210), "{")
	p.read(t, false, mayCapture)
	ctx := context.Background()
	for name, err := range map[string]error{
		"back": p.d.Key(ctx, driver.KeyBack),
		"type": p.d.Type(ctx, "hi", driver.TypeOptions{}),
	} {
		if !errors.Is(err, driver.ErrUnsupported) || !strings.Contains(err.Error(), "bring the app to the front") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if a, k := p.asked("POST /actions"), p.asked("POST /wda/keys"); a+k != 0 {
		t.Errorf("%d gestures and %d texts were sent", a, k)
	}
}

// WebDriverAgent names an app that has no card, while the cards show another
// on top: nothing tells which it is, and neither is read or pictured.
// SpringBoard and the services named instead say nothing against the card.
func TestWDAFrontNoCard(t *testing.T) {
	whole := wdaRect{0, 0, 834, 1210}
	const call = `{"bundleId":"com.apple.facetime","name":"","pid":3}`
	for _, os := range []string{"18.5", "26.5"} {
		for _, slow := range []bool{false, true} {
			for _, c := range []struct{ front, source, app string }{
				{call, appTree("FaceTime", 834, 1210), ""},
				{memoFront, appTree("Memo", 834, 1210), memoID},
				{frontBoard, boardTree(card(memoID, "Memo", whole, os == "26.5")), memoID},
				{frontDock, dockTree(), memoID},
				{`{"bundleId":"com.apple.SharingViewService","name":"","pid":5}`, dockTree(), memoID},
			} {
				p := newFrontPad(t, frontWin, c.front, c.source, boardTree(card(memoID, "Memo", whole, os == "26.5")))
				p.d.info.OSVersion, p.trees[memoID] = os, appTree("Memo", 834, 1210)
				if slow {
					var a wdaApp
					json.Unmarshal([]byte(c.front), &a)
					p.d.trees.slower(a.BundleID, treeShallow, time.Now())
				}
				s, _ := p.read(t, true, mayCapture)
				if s.App.ID != c.app || c.app == "" && (len(s.Elements) != 0 || p.asked("GET /screenshot") != 0) {
					t.Errorf("iPadOS %s, no tree %v, %s: %d pictures: %s", os, slow, c.front, p.asked("GET /screenshot"), s.Render())
				}
			}
		}
	}
}

// Back does nothing where nothing tells what is on top, or the tree of the
// app on top did not come. On the home screen and under an alert it swipes
// from the edge.
func TestWDAFrontBack(t *testing.T) {
	whole := wdaRect{0, 0, 834, 1210}
	memo := card(memoID, "Memo", whole, false)
	alert := treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
		treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, card(memoID, "Memo", whole, true)),
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Alert", "", "Allow?", 257, 501, 320, 215, treeNode("Button", "", "Allow", 420, 650, 140, 48)))))
	for _, c := range []struct {
		name, os, front, source, board string
		lost                           bool
	}{
		{"Slide Over", "18.5", memoFront, appTree("Memo", 834, 1210), boardTree(memo, card(bankID, "Bank", wdaRect{490, 24, 320, 1162}, false)), true},
		{"two windows, one over the other", "18.5", memoFront, appTree("Memo", 416, 616), boardTree(card(memoID, "Memo", frontWin, false), card(bankID, "Bank", wdaRect{100, 200, 416, 616}, false)), true},
		{"the app switcher", "18.5", frontBoard, switcherBoard(), switcherBoard(), true},
		{"no cards came", "26.5", memoFront, appTree("Memo", 834, 1210), "{", true},
		{"the tree of the app on top did not come", "26.5", frontBoard, boardTree(card("com.third.app", "Third", frontWin, true)), "", true},
		{"the home screen", "26.5", frontBoard, boardHome(), boardHome(), false},
		{"the home screen, the Dock's service named", "26.5", frontDock, dockTree(), boardHome(), false},
		{"an alert", "26.5", memoFront, appTree("Memo", 834, 1210), alert, false},
	} {
		for _, slow := range []bool{false, true} {
			if slow && !c.lost {
				continue
			}
			p := newFrontPad(t, frontWin, c.front, c.source, c.board)
			p.d.info.OSVersion, p.notInFront = c.os, c.board == ""
			if slow { // the last read had no tree
				if c.board == "" {
					continue
				}
				p.d.trees.sawApp(wdaApp{BundleID: memoID})
				p.d.trees.slower(memoID, treeShallow, time.Now())
				p.d.trees.slower(springBoard, treeShallow, time.Now())
				p.read(t, false, mayCapture)
			}
			err := p.d.Key(context.Background(), driver.KeyBack)
			if n := p.asked("POST /actions"); errors.Is(err, ErrBackLost) != c.lost || !c.lost && err != nil || (n == 0) != c.lost {
				t.Errorf("%s, no tree %v: %v, %d actions", c.name, slow, err, n)
				continue
			}
			if !c.lost {
				if x, _ := p.lastTap(t); x != 0 {
					t.Errorf("%s: the finger went down at x %v, want a swipe from the edge", c.name, x)
				}
			}
		}
	}
}

// A read that names no app though WebDriverAgent names one is made once more
// after a pause: the home screen's icons are in SpringBoard's tree for a
// moment after an app was opened. Once only, not in the app switcher, and
// not without the time for it.
func TestWDAFrontSettles(t *testing.T) {
	defer func(w time.Duration) { wdaSettleWait = w }(wdaSettleWait)
	wdaSettleWait = 100 * time.Millisecond
	whole := wdaRect{0, 0, 834, 1210}
	opening, open := boardHome(card(memoID, "Memo", whole, false)), boardTree(card(memoID, "Memo", whole, false))
	for _, c := range []struct {
		name, front, source, board, then, app string
		within                                time.Duration
		reads                                 int // of the app in front's tree
	}{
		{"an app just opened", memoFront, appTree("Memo", 834, 1210), opening, open, memoID, time.Minute, 2},
		{"one that takes longer", memoFront, appTree("Memo", 834, 1210), opening, opening, "", time.Minute, 2},
		{"Slide Over", memoFront, appTree("Memo", 834, 1210), boardTree(card(memoID, "Memo", whole, false), card(bankID, "Bank", wdaRect{490, 24, 320, 1162}, false)), "", "", time.Minute, 2},
		{"the app switcher", frontBoard, switcherBoard(), switcherBoard(), "", "", time.Minute, 1},
		{"told at once", memoFront, appTree("Memo", 834, 1210), open, "", memoID, time.Minute, 1},
		{"no time left", memoFront, appTree("Memo", 834, 1210), opening, open, "", 90 * time.Millisecond, 1},
	} {
		p := newFrontPad(t, frontWin, c.front, c.source, c.board)
		p.d.info.OSVersion = "18.5"
		ctx, cancel := context.WithTimeout(context.Background(), c.within)
		start := time.Now()
		p.onCards = func() {
			if c.then != "" && time.Since(start) >= wdaSettleWait {
				p.cards = c.then
			}
		}
		s, err := p.d.Observe(ctx, driver.ObserveOptions{OCR: true, MayCapture: mayCapture})
		cancel()
		if err != nil {
			t.Fatal(c.name, err)
		}
		if s.App.ID != c.app {
			t.Errorf("%s: %s", c.name, s.Render())
		}
		apps := p.asked("GET /source")
		if c.front == memoFront {
			apps /= 2 // the app's and SpringBoard's
		}
		if apps != c.reads {
			t.Errorf("%s: %d reads, want %d", c.name, apps, c.reads)
		}
	}
}

// Another read is made only when the time left is enough for one that takes
// longer than the last.
func TestWDAFrontSettleTime(t *testing.T) {
	defer func(w time.Duration) { wdaSettleWait = w }(wdaSettleWait)
	wdaSettleWait = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if awaitSettled(ctx, 6*time.Second) || !awaitSettled(ctx, time.Second) || !awaitSettled(context.Background(), time.Hour) {
		t.Error("the time left does not decide")
	}
}

// Short trees that do not come are logged, with the device and the time they
// took: the first at once, then how many there were, now and again.
func TestWDAFrontLogsNoCards(t *testing.T) {
	var buf bytes.Buffer
	p := newFrontPad(t, frontWin, frontDock, dockTree(), "{")
	p.d.info.ID, p.d.log = "pad-1", slog.New(slog.NewTextHandler(&buf, nil))
	lines := func() int { return strings.Count(buf.String(), "short tree did not come") }
	for range 3 {
		p.read(t, false, mayCapture)
	}
	if s := buf.String(); lines() != 1 || !strings.Contains(s, "device=pad-1") || !strings.Contains(s, "waited=") || !strings.Contains(s, "times=1") {
		t.Errorf("after three: %s", s)
	}
	p.d.cardless.logged = time.Now().Add(-cardlessEvery)
	p.read(t, false, mayCapture)
	if s := buf.String(); lines() != 2 || !strings.Contains(s, "times=3") {
		t.Errorf("later: %s", s)
	}
	p.cards = boardHome()
	p.d.cardless.logged = time.Time{}
	p.read(t, false, mayCapture)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.d.cardTree(ctx) // given up on, not late
	if lines() != 2 {
		t.Errorf("one that came, or was not waited for, is logged: %s", buf.String())
	}
}

// After the app that filled the screen, WebDriverAgent names SpringBoard, or
// an app under the bank's: no picture starts on either.
func TestWDAFrontLatePicture(t *testing.T) {
	bank := card(bankID, "Bank", frontWin, true)
	under := boardTree(card(memoID, "Memo", wdaRect{40, 60, 416, 616}, false), bank)
	none := func(p *windowPad, after string) {
		t.Helper()
		before := p.asked("GET /screenshot")
		if s, _ := p.read(t, true, mayCapture); s.App.ID != bankID || p.asked("GET /screenshot") != before {
			t.Errorf("after %s: %+v, %d pictures", after, s.App, p.asked("GET /screenshot")-before)
		}
	}
	p := newFrontPad(t, frontWin, memoFront, appTree("Memo", 834, 1210), "")
	p.read(t, true, mayCapture)
	p.app, p.source, p.cards = frontBoard, boardTree(bank), boardTree(bank)
	none(p, "an app that filled the screen")

	// After an app in a window, on top.
	p = newFrontPad(t, frontWin, memoFront, appTree("Memo", 416, 616), boardTree(card(memoID, "Memo", frontWin, true)))
	p.read(t, true, mayCapture)
	p.cards = under
	none(p, "an app in a window")

	// After an app that filled the screen, for which it named SpringBoard.
	whole := boardTree(card(memoID, "Memo", wdaRect{0, 0, 834, 1210}, true))
	p = newFrontPad(t, frontWin, frontBoard, whole, whole)
	p.trees[memoID] = appTree("Memo", 834, 1210)
	if s, _ := p.read(t, true, mayCapture); s.App.ID != memoID {
		t.Fatalf("the read names %+v", s.App)
	}
	p.app, p.source, p.cards = memoFront, appTree("Memo", 416, 616), under
	none(p, "an app it did not name")
}

// Allowed for the task, or not blocked, the app on top is read whole: its
// elements where they are, and the picture's text.
func TestWDAFrontWindow(t *testing.T) {
	for _, may := range []func(*screen.Screen) bool{mayCapture, nil} {
		board := boardTree(card(memoID, "Memo", frontWin, true))
		p := newFrontPad(t, frontWin, frontBoard, board, board)
		s, at := p.read(t, true, may)
		if s.App != (screen.App{ID: memoID, Name: "Memo"}) || s.Partial {
			t.Errorf("the read names %+v, partial %v", s.App, s.Partial)
		}
		if b, want := at["General"].Bounds, (wdaRect{229, 340, 376, 44}).pixels(2); b != want {
			t.Errorf("General at %v, want %v", b, want)
		}
		if _, ok := at["Window Controls, Memo"]; ok {
			t.Error("SpringBoard's elements are listed")
		}
		if !strings.Contains(s.Render(), `ocr "11:04 PM"`) {
			t.Error("the picture's text is missing")
		}
		if n := p.asked("GET /screenshot"); n != 1 {
			t.Errorf("%d pictures", n)
		}
	}
}

// The app on top is named without its elements when its tree does not come,
// and nothing of the picture's text comes either; the next read has both.
func TestWDAFrontBare(t *testing.T) {
	board := boardTree(card(memoID, "Memo", frontWin, true))
	for name, broken := range map[string]func(p *windowPad){
		"not in the foreground":  func(p *windowPad) { p.notInFront = true },
		"a tree without a frame": func(p *windowPad) { p.trees[memoID] = appTree("Memo", 0, 0) },
		"no tree":                func(p *windowPad) { p.trees[memoID] = "{" },
	} {
		p := newFrontPad(t, frontWin, frontBoard, board, board)
		tree := p.trees[memoID]
		broken(p)
		s, _ := p.read(t, true, mayCapture)
		if s.App.ID != memoID || len(s.Elements) != 0 || !s.Partial {
			t.Errorf("%s: %+v, partial %v, %d elements", name, s.App, s.Partial, len(s.Elements))
		}
		if n := p.asked("GET /screenshot"); n != 0 {
			t.Errorf("%s: %d pictures", name, n)
		}
		p.trees[memoID], p.notInFront = tree, false
		p.normal(t, name, memoID)
	}
}

// now changes what the fake WebDriverAgent says: a request a read gave up on
// may still run.
func (p *windowPad) now(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

// normal checks that a read is whole again: of app, with General where its
// window is and the picture's text.
func (p *windowPad) normal(t *testing.T, after, app string) {
	t.Helper()
	s, at := p.read(t, true, mayCapture)
	if s.App.ID != app || s.Partial || s.TreeTooSlow || at["General"].Bounds.Empty() || !strings.Contains(s.Render(), `ocr "11:04 PM"`) {
		t.Errorf("after %s: %s", after, s.Render())
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.activeApp != "auto" && p.activeApp != "" || p.depth != wdaDepth {
		t.Errorf("after %s: the session has %q for the active app and depth %d", after, p.activeApp, p.depth)
	}
}

// A card's label ends with its window's title, and an app may have none: the
// bundle id tells the app.
func TestWDAFrontLabels(t *testing.T) {
	for _, c := range []struct{ card, tree, name string }{
		{"Memo, Shopping list", "Memo", "Memo"},
		{"", "Memo", "Memo"},
		{" ", " ", ""},
		{"Memo", "Another name", "Another name"},
	} {
		board := boardTree(card(memoID, c.card, frontWin, true))
		p := newFrontPad(t, frontWin, frontBoard, board, board)
		p.trees[memoID] = appTree(c.tree, 416, 616)
		if s, _ := p.read(t, true, mayCapture); s.App != (screen.App{ID: memoID, Name: c.name}) {
			t.Errorf("card %q, tree %q: %+v", c.card, c.tree, s.App)
		}
		if _, at := p.read(t, false, refuse); at["General"].Bounds != (wdaRect{229, 340, 376, 44}).pixels(2) {
			t.Errorf("card %q, tree %q: General at %v", c.card, c.tree, at["General"].Bounds)
		}
		p.normal(t, c.card, memoID)
	}
	// WebDriverAgent names it: the card still places its window.
	p := newFrontPad(t, frontWin, memoFront, appTree("Memo", 416, 616), boardTree(card(memoID, "Memo, Shopping list", frontWin, true)))
	if _, at := p.read(t, false, refuse); at["General"].Bounds != (wdaRect{229, 340, 376, 44}).pixels(2) {
		t.Errorf("General at %v", at["General"].Bounds)
	}
}

// An app may have several cards, as in the shelf of its windows.
func TestWDAFrontTwoCards(t *testing.T) {
	board := boardTree(card(memoID, "Memo", wdaRect{0, 0, 834, 1210}, false), card(memoID, "Memo", wdaRect{313, 1019, 88, 128}, false))
	p := newFrontPad(t, frontWin, frontBoard, board, board)
	p.trees[memoID] = appTree("Memo", 834, 1210)
	if s, _ := p.read(t, true, mayCapture); s.App.ID != memoID {
		t.Errorf("%s", s.Render())
	}
}

// What a service shows in an app is in the app's tree; a service in front
// with elements of its own is listed, as the app's.
func TestWDAFrontService(t *testing.T) {
	board := boardTree(card(memoID, "Memo", wdaRect{0, 0, 834, 1210}, true))
	sheet := treeJSON(treeNode("Application", "", "SharingViewService", 0, 0, 834, 1210,
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Button", "", "Save to Files", 100, 600, 300, 44))))
	p := newFrontPad(t, frontWin, `{"bundleId":"com.apple.SharingViewService","name":"","pid":5}`, sheet, board)
	s, at := p.read(t, true, mayCapture)
	if s.App.ID != memoID || at["Save to Files"].Bounds != (wdaRect{100, 600, 300, 44}).pixels(2) {
		t.Errorf("%s", s.Render())
	}
}

// SpringBoard's alert over an app: its buttons are listed, and the read is
// of the app.
func TestWDAFrontAlert(t *testing.T) {
	alert := func(app string) string {
		n := card(app, "Bank", frontWin, true)
		n["isVisible"] = "0"
		return treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
			treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, n),
			treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Alert", "", "Notifications?", 257, 501, 320, 215,
				treeNode("Button", "", "Allow", 420, 650, 140, 48)))))
	}
	for _, front := range []string{frontBoard, frontDock} {
		for _, app := range []string{bankID, memoID} {
			board := alert(app)
			source := board
			if front == frontDock {
				source = dockTree()
			}
			p := newFrontPad(t, frontWin, front, source, board)
			s, at := p.read(t, true, mayCapture)
			if s.App.ID != app {
				t.Errorf("over %s: the read names %+v", app, s.App)
			}
			if b, want := at["Allow"].Bounds, (wdaRect{420, 650, 140, 48}).pixels(2); b != want {
				t.Errorf("over %s: Allow at %v, want %v", app, b, want)
			}
			if front == frontDock && p.keptOnBoard != 1 {
				t.Errorf("over %s: %d whole trees of SpringBoard", app, p.keptOnBoard)
			}
			if n := p.asked("GET /screenshot"); (n == 0) != (app == bankID) {
				t.Errorf("over %s: %d pictures", app, n)
			}
		}
	}
}

// Something else of SpringBoard's over the app, a banner or a panel: it is
// not listed as the app's, and what of the app lies under it has no place,
// however WebDriverAgent names the app and whichever way the iPad is turned.
// Its status bar is no such thing.
func TestWDAFrontPanel(t *testing.T) {
	for _, z := range []string{"0", "270"} {
		w, h := 834.0, 1210.0
		if z == "270" {
			w, h = h, w
		}
		full := wdaRect{0, 0, w, h}
		small := wdaRect{209, 140, 416, 616}
		for name, c := range map[string]struct {
			front string
			win   wdaRect
			board bool // WebDriverAgent gives SpringBoard's own tree
		}{
			"SpringBoard named":                     {frontBoard, small, true},
			"SpringBoard named, over a full screen": {frontBoard, full, true},
			"the Dock's service named":              {frontDock, small, false},
			"the app named":                         {memoFront, small, false},
			"the app named, over a full screen":     {memoFront, full, false},
		} {
			for _, over := range []bool{true, false} {
				p := newWindowPad(t, c.win, z)
				p.d.info.OSVersion, p.app = "26.5", c.front
				at := onPanel(wdaRect{c.win.X + c.win.Width/2 - 40, c.win.Y + 90, 80, 60}, z) // over General
				if !over {
					at = onPanel(wdaRect{w - 90, h - 90, 80, 60}, z)
				}
				memo := card(memoID, "Memo", onPanel(c.win, z), true)
				p.cards = panelOver(memo, at.X, at.Y, at.Width, at.Height)
				p.trees = map[string]string{memoID: appTree("Memo", c.win.Width, c.win.Height)}
				p.source = map[string]string{frontBoard: p.cards, frontDock: dockTree(), memoFront: p.trees[memoID]}[c.front]
				s, els := p.read(t, false, mayCapture)
				if _, listed := els["Panel"]; s.App.ID != memoID || listed {
					t.Errorf("%s, turned %s: %s", name, z, s.Render())
				}
				if e, ok := els["General"]; !ok || e.Bounds.Empty() != over || els["Storage"].Bounds.Empty() {
					t.Errorf("%s, turned %s, over it %v: General %v at %v, Storage at %v", name, z, over, ok, e.Bounds, els["Storage"].Bounds)
				}
			}
		}
	}
}

// The status bar and the Dock, which are there with nothing over the app,
// cover nothing.
func TestWDAFrontCoversNothing(t *testing.T) {
	p := newWindowPad(t, frontWin, "0")
	status := treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("StatusBar", "", "", 0, 0, 834, 32, treeNode("StaticText", "", "2:30", 25, 7, 52, 18)))
	dock := treeNode("Window", "SBFloatingDockWindow", "", 0, 0, 834, 1210,
		treeNode("Other", "user icon list view", "", 91, 1095, 457, 107, treeNode("Icon", "Safari", "Safari", 198, 1114, 68, 69)))
	for name, w := range map[string]map[string]any{"the status bar": status, "the Dock": dock} {
		var sb wdaNode
		if err := json.Unmarshal([]byte(treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210, w))), &sb); err != nil {
			t.Fatal(err)
		}
		if over := p.d.boardCovers(&sb, 0); len(over) != 0 {
			t.Errorf("%s covers %v", name, over)
		}
	}
}

// An alert of SpringBoard's over an app in a window that WebDriverAgent
// names: the alert's buttons are listed.
func TestWDAFrontAlertAppNamed(t *testing.T) {
	board := treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
		treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, card(memoID, "Memo", frontWin, true)),
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Alert", "", "Allow?", 257, 501, 320, 215, treeNode("Button", "", "Allow", 420, 650, 140, 48)))))
	p := newFrontPad(t, frontWin, memoFront, appTree("Memo", 416, 616), board)
	if s, at := p.read(t, false, mayCapture); s.App.ID != memoID || at["Allow"].Bounds.Empty() {
		t.Errorf("%s", s.Render())
	}
}

// An app whose id or name ends as the system's services' do is an app, in a
// window too.
func TestWDAFrontFieldService(t *testing.T) {
	const field, home = "com.acme.FieldService", "com.acme.home"
	for name, c := range map[string]struct {
		label, app string
		win        wdaRect
	}{
		"its id":                   {"Acme", field, wdaRect{0, 0, 834, 1210}},
		"its id and its name":      {"FieldService", field, wdaRect{0, 0, 834, 1210}},
		"its name alone":           {"Home Service", home, wdaRect{0, 0, 834, 1210}},
		"its name, in a window":    {"Home Service", home, frontWin},
		"both, in a window":        {"FieldService", field, frontWin},
		"its id, in a window":      {"Acme", field, frontWin},
		"its title after its name": {"Home Service, Jobs", home, frontWin},
	} {
		label, _, _ := strings.Cut(c.label, ", ")
		p := newFrontPad(t, frontWin, `{"bundleId":"`+c.app+`","name":"","pid":9}`, appTree(label, c.win.Width, c.win.Height),
			boardTree(card(c.app, c.label, c.win, true)))
		p.trees[c.app] = appTree(label, c.win.Width, c.win.Height)
		for i := range 2 {
			s, at := p.read(t, true, mayCapture)
			g, want := at["General"].Bounds.Center(), middle(c.win, 1, 20, 100, c.win.Width-40, 44)
			if s.App.ID != c.app || s.Partial || !nearPoint(g, want, 2) || p.asked("GET /screenshot") != i+1 {
				t.Errorf("%s: %d pictures, General at %v, want %v: %s", name, p.asked("GET /screenshot"), g, want, s.Render())
			}
		}
	}
}

// In Split View before iPadOS 26 it is read too.
func TestWDAFrontServiceNameSplitView(t *testing.T) {
	const home = "com.acme.home"
	win := wdaRect{0, 0, 504, 1210}
	for _, front := range []string{`{"bundleId":"com.acme.home","name":"","pid":9}`, `{"bundleId":"com.apple.SharingViewService","name":"","pid":5}`} {
		p := newFrontPad(t, win, front, appTree("Home Service", 504, 1210),
			boardTree(card(home, "Home Service", win, false), card(memoID, "Memo", wdaRect{514, 0, 320, 1210}, false)))
		p.d.info.OSVersion, p.trees[home] = "18.5", appTree("Home Service", 504, 1210)
		s, at := p.read(t, true, mayCapture)
		if named := strings.Contains(front, home); (s.App.ID == home) != named || at["General"].Bounds.Empty() == named || (p.asked("GET /screenshot") > 0) != named {
			t.Errorf("%s: %d pictures: %s", front, p.asked("GET /screenshot"), s.Render())
		}
	}
}

// The tree is a service's, and by the time WebDriverAgent is asked for the
// app in front it names another: the blocked app on top is not pictured.
func TestWDAFrontServiceThenApp(t *testing.T) {
	for _, front := range []string{memoFront, `{"bundleId":"com.apple.SharingViewService","name":"","pid":5}`} {
		p := newFrontPad(t, frontWin, front, appTree("SharingViewService", 834, 1210), boardTree(card(bankID, "Bank", frontWin, true)))
		for range 2 {
			if s, _ := p.read(t, true, mayCapture); s.App.ID != bankID || p.asked("GET /screenshot") != 0 {
				t.Errorf("%s: %d pictures: %s", front, p.asked("GET /screenshot"), s.Render())
			}
		}
	}
}

// Nothing tells which app is on top: the read names none, which MayCapture
// refuses.
func TestWDAFrontUnknown(t *testing.T) {
	a, b := wdaRect{267, 567, 300, 444}, wdaRect{267, 84, 300, 444}
	switcher := boardTree(card(bankID, "Bank", a, false), card(memoID, "Memo", b, false))
	bare := treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210, treeNode("Window", "SBMainWindow", "", 0, 0, 834, 1210)))
	docked := treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210, treeNode("Window", "SBDockWindow", "", 0, 0, 834, 1210,
		treeNode("Other", "user icon list view", "", 91, 1095, 457, 107, treeNode("Icon", "Safari", "Safari", 198, 1114, 68, 69)))))
	for _, c := range []struct {
		name, os, front, source, board string
	}{
		{"the app switcher", "26.5", frontBoard, switcher, switcher},
		{"the app switcher, the Dock's service in front", "26.5", frontDock, dockTree(), switcher},
		{"two marked", "26.5", frontBoard, boardTree(card(bankID, "Bank", a, true), card(memoID, "Memo", b, true)), ""},
		{"two marked beside another", "26.5", frontBoard, boardTree(card(bankID, "Bank", a, true), card("com.third.app", "Third", b, true), card(memoID, "Memo", frontWin, false)), ""},
		{"a card over the home screen", "26.5", frontBoard, boardHome(card(bankID, "Bank", wdaRect{0, 0, 834, 1210}, false)), ""},
		{"two side by side without a mark, where there should be one", "26.5", memoFront, appTree("Memo", 504, 1210), splitBoard("com.third.app")},
		{"two side by side before the marks, neither named", "18.5", frontBoard, splitBoard("com.third.app"), ""},
		{"nothing in the tree", "26.5", frontBoard, bare, bare},
		{"nothing in the tree, before the marks", "18.5", frontBoard, bare, bare},
		{"the Dock's icons alone", "26.5", frontBoard, docked, docked},
		{"the app switcher, before the marks", "18.5", frontBoard, switcher, switcher},
		{"SpringBoard's tree does not come", "26.5", frontDock, dockTree(), "{"},
		{"nor for a service's tree, an app named", "26.5", memoFront, dockTree(), "{"},
		// An app in a window named, for a read without a picture or its
		// elements.
		{"an app named, SpringBoard's tree does not come", "26.5", memoFront, appTree("Memo", 416, 616), "{"},
		{"an app named in the app switcher", "26.5", memoFront, appTree("Memo", 416, 616), switcher},
		{"an app named, two marked", "26.5", memoFront, appTree("Memo", 416, 616), boardTree(card(bankID, "Bank", a, true), card(memoID, "Memo", b, true))},
		{"an app named, nothing in the tree", "26.5", memoFront, appTree("Memo", 416, 616), bare},
		{"an app named that has no card, before the marks", "18.5", `{"bundleId":"com.third.app","name":"","pid":9}`, appTree("Third", 416, 616), switcher},
	} {
		p := newFrontPad(t, frontWin, c.front, c.source, c.board)
		p.d.info.OSVersion = c.os
		s, _ := p.read(t, true, mayCapture)
		if s.App != (screen.App{}) {
			t.Errorf("%s: the read names %+v", c.name, s.App)
		}
		if n := p.asked("GET /screenshot"); n != 0 || strings.Contains(s.Render(), "ocr ") {
			t.Errorf("%s: %d pictures: %s", c.name, n, s.Render())
		}
		if strings.Contains(s.Render(), "General") {
			t.Errorf("%s: an app's elements are listed: %s", c.name, s.Render())
		}
		if s.Width != 1668 {
			t.Errorf("%s: screen %dx%d", c.name, s.Width, s.Height)
		}
		if err := p.d.Type(context.Background(), "hi", driver.TypeOptions{}); !errors.Is(err, ErrTopLost) || len(p.focusIn) != 0 {
			t.Errorf("%s: typing over the field's text: %v, looked for it in %q", c.name, err, p.focusIn)
		}
		if err := p.d.Type(context.Background(), "hi", driver.TypeOptions{Append: true}); err != nil {
			t.Errorf("%s: typing: %v", c.name, err)
		}
		// Then the app alone, in its window.
		p.d.info.OSVersion = "26.5"
		p.app, p.source, p.cards = memoFront, appTree("Memo", 416, 616), boardTree(card(memoID, "Memo", frontWin, true))
		p.normal(t, c.name, memoID)
		if err := p.d.Type(context.Background(), "hi", driver.TypeOptions{}); err != nil {
			t.Errorf("after %s: typing: %v", c.name, err)
		}
	}
	// The app in front is not named again for its window's place.
	p := newFrontPad(t, frontWin, memoFront, appTree("Memo", 416, 616), boardTree(card(bankID, "Bank", frontWin, true)))
	p.appAnswers, p.sourceDelay = 1, 50*time.Millisecond
	if s, _ := p.read(t, true, mayCapture); s.App != (screen.App{}) || len(s.Elements) != 0 || p.asked("GET /screenshot") != 0 {
		t.Errorf("no app named the second time: %d pictures: %s", p.asked("GET /screenshot"), s.Render())
	}
	// The app in front changed between the two answers.
	p = newFrontPad(t, frontWin, frontBoard, treeJSON(shownApp(834, 1210)), "")
	if s, _ := p.read(t, true, mayCapture); s.App != (screen.App{}) || len(s.Elements) != 0 || p.asked("GET /screenshot") != 0 {
		t.Errorf("Settings' tree for SpringBoard: %+v, %d pictures", s.App, p.asked("GET /screenshot"))
	}
}

// A window's tree that is not listed does not tell the screen's turn.
func TestWDAFrontUnknownLandscape(t *testing.T) {
	p := newWindowPad(t, frontWin, "270")
	p.app, p.source = memoFront, appTree("Memo", 416, 616)
	p.cards = boardTree(card(memoID, "Memo", onPanel(frontWin, "270"), true))
	for _, cards := range []string{p.cards, "{", p.cards} {
		p.cards = cards
		if s, _ := p.read(t, false, mayCapture); s.Width != 2420 || (s.App.ID == memoID) != (cards != "{") {
			t.Errorf("%dx%d of %+v", s.Width, s.Height, s.App)
		}
	}
}

// A read without a tree asks SpringBoard's short one what is on top, whatever
// app WebDriverAgent names, and has only the picture's text, where it may.
func TestWDAFrontSlowTree(t *testing.T) {
	bank, memo := card(bankID, "Bank", frontWin, true), card(memoID, "Memo", wdaRect{40, 60, 416, 616}, false)
	side := card(bankID, "Bank", wdaRect{490, 24, 320, 1162}, false)
	full := card(memoID, "Memo, Shopping list", wdaRect{0, 0, 834, 1210}, false)
	for _, c := range []struct {
		name, os, board, app string
		shots                int
	}{
		{"the home screen", "26.5", boardHome(), springBoard, 1},
		{"the home screen, before the marks", "18.5", boardHome(), springBoard, 1},
		{"a blocked app in a window", "26.5", boardTree(bank), bankID, 0},
		{"a blocked app over the one named", "26.5", boardTree(memo, bank), bankID, 0},
		{"an app in a window", "26.5", boardTree(card(memoID, "Memo", frontWin, true)), memoID, 1},
		{"an app that fills the screen, before the marks", "18.5", boardTree(full), memoID, 1},
		{"the app switcher", "26.5", boardTree(card(bankID, "Bank", frontWin, false), card(memoID, "Memo", frontWin, false)), "", 0},
		{"no answer", "26.5", "{", "", 0},
		{"no answer, before the marks", "18.5", "{", "", 0},
	} {
		for _, front := range []string{frontBoard, memoFront} {
			p := newFrontPad(t, frontWin, front, appTree("Memo", 834, 1210), c.board)
			p.d.info.OSVersion = c.os
			key := memoID
			if front == frontBoard {
				key = springBoard
			}
			p.d.trees.slower(key, treeShallow, time.Now())
			want := c.app
			if front == memoFront && c.name == "a blocked app in a window" {
				want = "" // Memo, which it names, has no card
			}
			s, _ := p.read(t, true, mayCapture)
			if s.App.ID != want || !s.TreeTooSlow || p.asked("GET /screenshot") != c.shots || strings.Contains(s.Render(), "ocr ") != (c.shots > 0) {
				t.Errorf("%s: %+v, too slow %v, %d pictures: %s", c.name, s.App, s.TreeTooSlow, p.asked("GET /screenshot"), s.Render())
			}
			// The tree is asked for again later.
			p.d.trees.slow = nil
			p.app, p.source, p.cards = memoFront, appTree("Memo", 834, 1210), boardTree(full)
			p.normal(t, c.name, memoID)
		}
	}
	// Before iPadOS 26, without a tree: Slide Over, a window of Stage
	// Manager's that nothing marks, and the app switcher name no app; of
	// two side by side in Split View it is the one WebDriverAgent names.
	for _, c := range []struct {
		name, board, app string
		shots            int
	}{
		{"Slide Over", boardTree(full, side), "", 0},
		{"a card over the other", boardTree(memo, card(bankID, "Bank", frontWin, false)), "", 0},
		{"the app switcher", switcherBoard(), "", 0},
		{"Split View", splitBoard("com.apple.reminders"), memoID, 1},
		{"Split View on its side", boardTree(card(memoID, "Memo", wdaRect{0, 0, 834, 825}, false), card("com.apple.reminders", "Reminders", wdaRect{0, 835, 834, 375}, false)), memoID, 1},
	} {
		p := newFrontPad(t, frontWin, memoFront, "", c.board)
		p.d.info.OSVersion = "18.5"
		p.d.trees.slower(memoID, treeShallow, time.Now())
		if s, _ := p.read(t, true, mayCapture); s.App.ID != c.app || p.asked("GET /screenshot") != c.shots || strings.Contains(s.Render(), "ocr ") != (c.shots > 0) {
			t.Errorf("%s: %+v, %d pictures: %s", c.name, s.App, p.asked("GET /screenshot"), s.Render())
		}
	}
}

// switcherBoard is SpringBoard's tree in the app switcher of iPadOS 18.5, as
// measured: a card for each app, none over another, and no status bar.
func switcherBoard() string {
	return boardTree(card("com.apple.Preferences", "Settings", wdaRect{245, 170, 250, 364}, false),
		card(memoID, "Memo", wdaRect{539, 607, 251, 363}, false), card(bankID, "Bank", wdaRect{539, 170, 251, 364}, false))
}

// splitBoard is SpringBoard's tree in Split View of iPadOS 18.5, Memo beside
// another app.
func splitBoard(other string) string {
	return boardTree(card(memoID, "Memo, Shopping list", wdaRect{0, 0, 504, 1210}, false), card(other, "Other", wdaRect{514, 0, 320, 1210}, false))
}

// With a tree too: a card over the one WebDriverAgent names, and the app
// switcher, name no app before iPadOS 26. Stage Manager marks the one on top
// there.
func TestWDAFrontBeforeMarks(t *testing.T) {
	memo := wdaRect{51, 24, 715, 1048}
	for _, c := range []struct{ name, board, app string }{
		{"the bank's window over Memo's", boardTree(card(memoID, "Memo", memo, false), card(bankID, "Bank", frontWin, false)), ""},
		{"Slide Over, the one over the other named", boardTree(card(bankID, "Bank", wdaRect{0, 0, 834, 1210}, false), card(memoID, "Memo", memo, false)), ""},
		{"the app switcher", switcherBoard(), ""},
		{"the app switcher with one app", boardTree(card(memoID, "Memo", wdaRect{539, 170, 251, 364}, false)), ""},
		{"Stage Manager, the bank on top", boardTree(card(memoID, "Memo", memo, false), card(bankID, "Bank", frontWin, true)), bankID},
		{"Stage Manager, Memo on top", boardTree(card(bankID, "Bank", frontWin, false), card(memoID, "Memo", memo, true)), memoID},
	} {
		p := newFrontPad(t, memo, memoFront, appTree("Memo", 715, 1048), c.board)
		p.d.info.OSVersion = "18.5"
		p.trees[bankID] = appTree("Bank", 416, 616)
		for range 2 {
			before := p.asked("GET /screenshot")
			s, _ := p.read(t, true, mayCapture)
			if s.App.ID != c.app || (p.asked("GET /screenshot") > before) != (c.app == memoID) || c.app == "" && len(s.Elements) != 0 {
				t.Errorf("%s: %d pictures: %s", c.name, p.asked("GET /screenshot")-before, s.Render())
			}
		}
	}
}

// The tree does not come in time, while WebDriverAgent names an app: the
// short tree gets time of its own.
func TestWDAFrontTreeTimeout(t *testing.T) {
	defer func(w time.Duration) { wdaTreeWait = w }(wdaTreeWait)
	wdaTreeWait = 100 * time.Millisecond
	p := newFrontPad(t, frontWin, memoFront, appTree("Memo", 834, 1210),
		boardTree(card(memoID, "Memo", wdaRect{0, 0, 834, 1210}, false), card(bankID, "Bank", frontWin, true)))
	hold := make(chan struct{})
	p.sourceHold = hold
	time.AfterFunc(400*time.Millisecond, func() {
		p.mu.Lock()
		p.sourceHold = nil
		p.mu.Unlock()
		close(hold)
	})
	s, _ := p.read(t, true, mayCapture)
	if s.App.ID != bankID || !s.TreeTooSlow || p.asked("GET /screenshot") != 0 {
		t.Errorf("%+v, %d pictures", s.App, p.asked("GET /screenshot"))
	}
	wdaTreeWait = 5 * time.Second
	for range 200 { // the tree given up on
		p.d.trees.mu.Lock()
		busy := p.d.trees.inflight != nil
		p.d.trees.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	p.d.trees.slow = nil
	p.now(func() { p.cards = boardTree(card(memoID, "Memo", wdaRect{0, 0, 834, 1210}, true)) })
	p.normal(t, "the timeout", memoID)
}

// Split View before iPadOS 26: two cards side by side, and the app that
// WebDriverAgent names is read as in a window.
func TestWDAFrontSplitView(t *testing.T) {
	left := wdaRect{0, 0, 504, 1210}
	p := newFrontPad(t, left, memoFront, appTree("Memo", 504, 1210),
		boardTree(card(memoID, "Memo, Shopping list", left, false), card("com.apple.reminders", "Reminders", wdaRect{514, 0, 320, 1210}, false)))
	p.d.info.OSVersion = "18.5"
	s, at := p.read(t, true, mayCapture)
	if s.App.ID != memoID || at["General"].Bounds != (wdaRect{20, 100, 464, 44}).pixels(2) {
		t.Errorf("%s", s.Render())
	}
}

// The trees Pinky asks for are as deep as a full read's, whatever the last
// read's depth, which comes back after them.
func TestWDAFrontDepth(t *testing.T) {
	board := boardTree(card(memoID, "Memo", frontWin, true))
	p := newFrontPad(t, frontWin, frontDock, dockTree(), board)
	p.d.trees.slower("com.apple.DocumentManager.DockFolderViewService", treeFull, time.Now())
	p.read(t, false, mayCapture)
	if len(p.cardDepths) != 1 || p.cardDepths[0] != wdaDepth || p.depth != wdaShallowDepth {
		t.Errorf("SpringBoard's trees %v deep, then %d; want %d, then %d", p.cardDepths, p.depth, wdaDepth, wdaShallowDepth)
	}
}

// What a read holds input for is bounded, however many trees it asks for,
// and the reads after it are whole again.
func TestWDAFrontWaits(t *testing.T) {
	defer func(card, pinned, grace time.Duration) {
		wdaCardWait, wdaPinnedWait, wdaUnpinGrace = card, pinned, grace
	}(wdaCardWait, wdaPinnedWait, wdaUnpinGrace)
	board := boardTree(card(memoID, "Memo", frontWin, true))
	const slack = 100 * time.Millisecond // of a busy computer
	for _, c := range []struct {
		name                       string
		card, pinned               time.Duration
		cardDelay, wholeDelay      time.Duration
		front, source, board, want string
		bare                       bool
	}{
		{"the short tree late", 50 * time.Millisecond, 5 * time.Second, 300 * time.Millisecond, 0, frontDock, dockTree(), board, "", true},
		{"a whole tree longer than the short one may take", 100 * time.Millisecond, 5 * time.Second, 0, 200 * time.Millisecond, frontBoard, board, board, memoID, false},
		{"a whole tree late", 5 * time.Second, 100 * time.Millisecond, 0, 400 * time.Millisecond, frontBoard, board, board, memoID, true},
		{"both within their waits, but not together", 5 * time.Second, 300 * time.Millisecond, 200 * time.Millisecond, 200 * time.Millisecond, frontDock, dockTree(), board, memoID, true},
		{"the home screen's tree late", 5 * time.Second, 100 * time.Millisecond, 0, 400 * time.Millisecond, memoFront, appTree("Memo", 416, 616), boardHome(card(memoID, "Memo", wdaRect{801, 304, 314, 482}, false)), springBoard, true},
	} {
		p := newFrontPad(t, frontWin, c.front, c.source, c.board)
		p.cardDelay, p.wholeDelay = c.cardDelay, c.wholeDelay
		if c.bare {
			p.autoDelay = 300 * time.Millisecond // busy with a tree Pinky gave up on
		}
		wdaCardWait, wdaPinnedWait, wdaUnpinGrace = c.card, c.pinned, 50*time.Millisecond
		var held time.Duration // how long an input would have waited in all
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				case <-time.After(time.Millisecond):
					at := time.Now()
					p.d.inputMu.Lock()
					p.d.inputMu.Unlock()
					held += time.Since(at)
				}
			}
		}()
		s, _, _, err := p.d.observeOnce(context.Background(), driver.ObserveOptions{OCR: true, MayCapture: mayCapture})
		close(stop)
		<-done
		if err != nil || s.App.ID != c.want || s.Partial != c.bare {
			t.Errorf("%s: %+v, partial %v, %v", c.name, s.App, s.Partial, err)
		}
		if text := strings.Contains(s.Render(), `ocr "11:04 PM"`); text != (!c.bare || c.want == springBoard) {
			t.Errorf("%s: the picture's text %v", c.name, text)
		}
		if held > min(c.pinned, 300*time.Millisecond)+wdaUnpinGrace+slack {
			t.Errorf("%s: input waited %v", c.name, held)
		}
		time.Sleep(c.cardDelay + c.wholeDelay)
		p.now(func() {
			p.cardDelay, p.wholeDelay, p.autoDelay = 0, 0, 0
			p.app, p.source, p.cards = memoFront, appTree("Memo", 416, 616), board
		})
		p.normal(t, c.name, memoID)
	}
}

// SpringBoard's whole tree, asked for, lists an element once, as a read's own
// does.
func TestWDAFrontRepeats(t *testing.T) {
	bar := treeNode("Other", "", "Vertical scroll bar", 700, 100, 30, 500)
	alert := treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
		treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, card(memoID, "Memo", frontWin, true)),
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Alert", "", "Allow?", 257, 501, 320, 215, treeNode("Button", "", "Allow", 420, 650, 140, 48)), bar, bar)))
	edge := treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Icon", "Maps", "Maps", 100, 200, 68, 90), bar, bar),
		treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, card(memoID, "Memo", wdaRect{801, 304, 314, 482}, false))))
	for name, c := range map[string][3]string{
		"an alert":        {frontDock, dockTree(), alert},
		"the home screen": {memoFront, appTree("Memo", 416, 616), edge},
	} {
		p := newFrontPad(t, frontWin, c[0], c[1], c[2])
		s, _ := p.read(t, false, mayCapture)
		n := 0
		for _, e := range s.Elements {
			if e.Label == "Vertical scroll bar" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: %d scroll bars", name, n)
		}
	}
}

// The home screen is read as before and costs no more; with a strip of a
// blocked app's window at its edge it is not pictured.
func TestWDAFrontHome(t *testing.T) {
	strip := func(app string) map[string]any { return card(app, "Bank", wdaRect{801, 304, 314, 482}, false) }
	hidden := card(bankID, "Bank", wdaRect{900, 304, 314, 482}, false)
	for _, c := range []struct {
		name, os, front, source, board string
		shots, sources, sets           int
	}{
		{"no windows", "26.5", frontBoard, boardHome(), "", 1, 1, 1},
		{"no windows, before cards", "18.5", frontBoard, boardHome(), "", 1, 1, 1},
		{"no windows, the Dock's service in front", "26.5", frontDock, dockTree(), boardHome(), 1, 2, 3},
		{"an allowed app's strip", "26.5", frontBoard, boardHome(strip(memoID)), "", 1, 1, 1},
		{"a blocked app's strip", "26.5", frontBoard, boardHome(strip(bankID)), "", 0, 1, 1},
		{"a blocked app's window off the screen", "26.5", frontBoard, boardHome(hidden), "", 1, 1, 1},
		{"the app at the edge in front", "26.5", `{"bundleId":"com.memo.app","name":"","pid":9}`, appTree("Memo", 416, 616), boardHome(strip(memoID)), 1, 3, 5},
	} {
		p := newFrontPad(t, frontWin, c.front, c.source, c.board)
		p.d.info.OSVersion = c.os
		s, at := p.read(t, true, mayCapture)
		if s.App != (screen.App{Name: "Home Screen", ID: springBoard}) {
			t.Errorf("%s: the read names %+v", c.name, s.App)
		}
		if c.front != frontDock && at["Maps"].Bounds.Empty() {
			t.Errorf("%s: no icons: %s", c.name, s.Render())
		}
		shots, sources, sets := p.asked("GET /screenshot"), p.asked("GET /source"), p.asked("POST /appium/settings")
		if shots != c.shots || sources != c.sources || sets != c.sets {
			t.Errorf("%s: %d pictures, %d trees, %d settings", c.name, shots, sources, sets)
		}
		if c.sources > 1 || strings.Contains(c.name, "window ") || strings.Contains(c.name, "strip") {
			continue
		}
		turns := p.asked("GET /rotation")
		p.read(t, false, mayCapture)
		if p.asked("GET /source") != 2 || p.asked("GET /rotation") != turns || p.asked("GET /wda/activeAppInfo") != 2 || p.asked("GET /screenshot") != shots {
			t.Errorf("%s: a read without OCR asks for more than a tree and the app in front", c.name)
		}
	}
}

// A locked iPad, whose lock screen is SpringBoard's, is read as before, and
// so is its passcode pad.
func TestWDAFrontLocked(t *testing.T) {
	board := treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210, treeNode("Window", "SBCoverSheetWindow", "", 0, 0, 834, 1210,
		treeNode("StaticText", "", "Carrier", 100, 100, 80, 20))))
	for _, os := range []string{"26.5", "18.5"} {
		p := newFrontPad(t, frontWin, frontBoard, board, board)
		p.d.info.OSVersion, p.locked = os, true
		s, at := p.read(t, true, mayCapture)
		if !s.Locked || s.App.ID != springBoard || at["Carrier"].Bounds.Empty() || p.asked("GET /screenshot") != 0 || p.asked("GET /source") != 1 {
			t.Errorf("iPadOS %s: %+v, locked %v, %d pictures, %d trees", os, s.App, s.Locked, p.asked("GET /screenshot"), p.asked("GET /source"))
		}
	}
	// The same sheet over an unlocked iPad, with its notifications.
	p := newFrontPad(t, frontWin, frontBoard, board, board)
	p.d.info.OSVersion = "18.5"
	if s, _ := p.read(t, true, mayCapture); s.App.ID != springBoard {
		t.Errorf("the cover sheet: %+v", s.App)
	}
	// Locked over an app whose card still comes: the lock screen.
	marked := boardTree(card(bankID, "Bank", frontWin, true))
	p = newFrontPad(t, frontWin, frontBoard, marked, marked)
	p.locked = true
	if s, _ := p.read(t, true, mayCapture); s.App.ID != springBoard || len(s.Elements) != 0 || p.asked("GET /screenshot") != 0 {
		t.Errorf("locked over an app: %s", s.Render())
	}
}

// The field to empty before typing is looked for in the app on top, and the
// session then finds the active app itself again.
func TestWDAFrontType(t *testing.T) {
	board := boardTree(card(memoID, "Memo", frontWin, true))
	p := newFrontPad(t, frontWin, frontBoard, board, board)
	p.read(t, false, mayCapture)
	ctx := context.Background()
	if err := p.d.Type(ctx, "hi", driver.TypeOptions{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.focusIn, []string{memoID}) || p.activeApp != "auto" {
		t.Errorf("the field was looked for in %q; the active app is %q", p.focusIn, p.activeApp)
	}
	// An app that WebDriverAgent names itself again.
	p.app, p.source = `{"bundleId":"com.apple.Preferences","name":"","pid":8}`, treeJSON(shownApp(834, 1210))
	p.cards = boardTree(card(prefs, "Settings", wdaRect{0, 0, 834, 1210}, true))
	p.read(t, false, mayCapture)
	if err := p.d.Type(ctx, "hi", driver.TypeOptions{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.focusIn, []string{memoID, "auto"}) {
		t.Errorf("the field was looked for in %q", p.focusIn)
	}
}

// On an iPhone, SpringBoard in front is the home screen, whatever its tree.
func TestWDAFrontIPhone(t *testing.T) {
	board := boardTree(card(bankID, "Bank", frontWin, true))
	p := newFrontPad(t, frontWin, frontBoard, board, board)
	p.d.info.Model = "iPhone 17"
	if s, _ := p.read(t, true, mayCapture); s.App.ID != springBoard || p.asked("GET /source") != 1 || p.asked("GET /screenshot") != 1 {
		t.Errorf("%+v, %d trees, %d pictures", s.App, p.asked("GET /source"), p.asked("GET /screenshot"))
	}
	// Its picture does not wait for the tree.
	p.sourceDelay = 200 * time.Millisecond
	p.read(t, true, mayCapture)
	if !p.shotAt.Before(p.sourceAt) {
		t.Error("the picture waited for the tree")
	}
}
