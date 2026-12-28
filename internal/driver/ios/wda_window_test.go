package ios

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// treeNode is a node of a tree as WebDriverAgent writes it.
func treeNode(typ, id, label string, x, y, w, h float64, kids ...map[string]any) map[string]any {
	n := map[string]any{"type": typ, "rect": map[string]any{"x": x, "y": y, "width": w, "height": h},
		"isVisible": "1", "isAccessible": "0", "children": kids}
	if id != "" {
		n["rawIdentifier"] = id
	}
	if label != "" {
		n["label"] = label
		n["isAccessible"] = "1"
	}
	return n
}

func treeJSON(n map[string]any) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// shownApp is Settings' tree in a window of w x h points: a bar with a back
// button, rows that scroll under it and below the window's lower edge.
func shownApp(w, h float64, more ...map[string]any) map[string]any {
	row := func(l string, y float64) map[string]any {
		return treeNode("Button", "", l, 20, y, w-40, 44, treeNode("StaticText", "", l, 38, y+8, float64(12*len(l)), 28))
	}
	kids := []map[string]any{treeNode("Window", "", "", 0, 0, w, h,
		treeNode("NavigationBar", "", "", 0, 20, w, 44,
			treeNode("Button", "BackButton", "Settings", 78, 10, 44, 44), treeNode("StaticText", "", "Title", 174, 21, 67, 22)),
		treeNode("CollectionView", "", "", 0, 0, w, h,
			row("Above the bar", -25), row("Under the bar", 22), row("General", 100), row("Storage", 200), row("Keyboard", h-60)),
		row("Behind the bar", 21), row("Below", h+10))}
	return treeNode("Application", "", "Settings", 0, 0, w, h, append(kids, more...)...)
}

const prefs = "com.apple.Preferences"

// card is an app's card in SpringBoard's tree, in the panel's points. The
// window on top has controls.
func card(app, label string, r wdaRect, top bool, kids ...map[string]any) map[string]any {
	if top {
		kids = append(kids, treeNode("Button", wdaControlsPrefix+app, "Window Controls, "+label, r.X+20, r.Y+20, 40, 22),
			treeNode("Other", wdaResizeGrabber, "Resize "+label, r.X+r.Width-20, r.Y+r.Height-20, 40, 40))
	}
	return treeNode("Other", wdaCardPrefix+app+":sceneID:"+app+"-default", label, r.X, r.Y, r.Width, r.Height, kids...)
}

func boardTree(cards ...map[string]any) string {
	return treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
		treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, cards...),
		treeNode("Window", "", "", 0, 0, 834, 1210,
			treeNode("Other", "user icon list view", "", 91, 1095, 457, 107, treeNode("Icon", "Safari", "Safari", 198, 1114, 68, 69)))))
}

// panelOver is SpringBoard's tree with a panel of its over an app: a button
// in a window of its own.
func panelOver(card map[string]any, x, y, w, h float64) string {
	return treeJSON(treeNode("Application", "", "", 0, 0, 834, 1210,
		treeNode("Window", "SBSwitcherWindow:Main", "", 0, 0, 834, 1210, card),
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("StatusBar", "", "", 0, 0, 834, 32, treeNode("StaticText", "", "2:30", 25, 7, 52, 18))),
		treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Button", "", "Panel", x, y, w, h))))
}

// oddBoard has a card of Settings that has not its window's shape: it is on
// top, and nothing tells where its window is.
func oddBoard() string {
	return boardTree(card(prefs, "Settings", wdaRect{100, 100, 300, 80}, true))
}

// wide gives the first node of type typ in tree the frame of a landscape
// screen.
func wide(tree, typ string) string {
	return strings.Replace(tree, `"height":1210,"width":834,"x":0,"y":0},"type":"`+typ+`"`, `"height":834,"width":1210,"x":0,"y":0},"type":"`+typ+`"`, 1)
}

// onPanel is an interface rect in the panel's points, turned by z degrees.
func onPanel(r wdaRect, z string) wdaRect {
	switch z {
	case "270":
		return wdaRect{X: 834 - r.Y - r.Height, Y: r.X, Width: r.Height, Height: r.Width}
	case "90":
		return wdaRect{X: r.Y, Y: 1210 - r.X - r.Width, Width: r.Height, Height: r.Width}
	case "180":
		return wdaRect{X: 834 - r.X - r.Width, Y: 1210 - r.Y - r.Height, Width: r.Width, Height: r.Height}
	}
	return r
}

// windowPad is an iPad of 834x1210 points at 2x with Settings in a window
// at win, read through a fake WebDriverAgent.
type windowPad struct {
	*fakeWDA
	d *WDADevice
}

func newWindowPad(t *testing.T, win wdaRect, z string) *windowPad {
	t.Helper()
	pic := image.NewGray(image.Rect(0, 0, 8, 12))
	if z == "90" || z == "270" {
		pic = image.NewGray(image.Rect(0, 0, 12, 8))
	}
	var buf bytes.Buffer
	png.Encode(&buf, pic)
	f := &fakeWDA{app: `{"bundleId":"com.apple.Preferences","name":"","pid":8}`, png: buf.Bytes(), turn: z,
		source: treeJSON(shownApp(win.Width, win.Height)),
		cards:  boardTree(card(prefs, "Settings", onPanel(win, z), true))}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	d := &WDADevice{c: newWDAURL(srv.URL, ""), scale: 2, width: 1668, height: 2420,
		info: driver.Info{Model: "iPad Pro 11-inch (M5)"}}
	p := &windowPad{f, d}
	p.shows(win, "Title", "General", "Storage", "Keyboard")
	return p
}

// shows makes OCR read labels where the app's own tree has their text, the
// app being drawn in win.
func (p *windowPad) shows(win wdaRect, labels ...string) {
	var root wdaNode
	json.Unmarshal([]byte(p.source), &root)
	k := win.Width / root.Rect.Width
	p.d.recognize = func([]byte) ([]ocrLine, error) {
		w, h := 834.0, 1210.0
		if p.turn == "90" || p.turn == "270" {
			w, h = h, w
		}
		var out []ocrLine
		eachNode(&root, func(n *wdaNode) bool {
			if l := strOr(n.Label); n.Type == "StaticText" && slices.Contains(labels, l) {
				out = append(out, ocrLine{Text: l, Confidence: 1, X: (win.X + k*(n.Rect.X+4)) / w, Y: (win.Y + k*(n.Rect.Y+5)) / h,
					W: k * (n.Rect.Width - 8) / w, H: k * (n.Rect.Height - 10) / h})
			}
			return true
		})
		return append(out, ocrLine{Text: "11:04 PM", Confidence: 1, X: 0.02, Y: 0.005, W: 0.1, H: 0.01}), nil
	}
}

func (p *windowPad) asked(what string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.bodies[what])
}

// read is a read's screen and its elements from the tree by label; a read
// without OCR must list none of its text.
func (p *windowPad) read(t *testing.T, ocr bool, may func(*screen.Screen) bool) (*screen.Screen, map[string]screen.Element) {
	t.Helper()
	s, err := p.d.Observe(context.Background(), driver.ObserveOptions{OCR: ocr, MayCapture: may})
	if err != nil {
		t.Fatal(err)
	}
	at := map[string]screen.Element{}
	for _, e := range s.Elements {
		switch {
		case e.Source != screen.SourceOCR:
			at[e.Label] = e
		case !ocr:
			t.Errorf("a read without OCR lists its text: %q", e.Label)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.activeApp != "" && p.activeApp != "auto" {
		t.Errorf("the session was left with %q for the active app", p.activeApp)
	}
	return s, at
}

// lastTap is where the last action put the finger down, in points.
func (p *windowPad) lastTap(t *testing.T) (float64, float64) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	all := p.bodies["POST /actions"]
	if len(all) == 0 {
		t.Fatal("no action")
	}
	var a struct {
		Actions []struct {
			Actions []struct{ X, Y float64 } `json:"actions"`
		} `json:"actions"`
	}
	json.Unmarshal([]byte(all[len(all)-1]), &a)
	return a.Actions[0].Actions[0].X, a.Actions[0].Actions[0].Y
}

func refuse(*screen.Screen) bool { return false }

func nearPoint(a, b screen.Point, by float64) bool {
	return math.Abs(float64(a.X-b.X)) <= by && math.Abs(float64(a.Y-b.Y)) <= by
}

// middle is the middle, in pixels, of a frame of the app drawn in win.
func middle(win wdaRect, k, x, y, w, h float64) screen.Point {
	return screen.Point{X: int(math.Round(2 * (win.X + k*(x+w/2)))), Y: int(math.Round(2 * (win.Y + k*(y+h/2))))}
}

// GitHub issue #448: the elements of an app in a window are where the
// window is, and the screen is the iPad's, whichever way it is turned and
// whatever the window's shape, with OCR, without it, and with no picture
// allowed.
func TestWDAWindow(t *testing.T) {
	for _, c := range []struct {
		name, z, orientation string
		win                  wdaRect
	}{
		{"portrait, upright window", "0", "portrait", wdaRect{60, 100, 416, 616}},
		{"portrait, wide window", "0", "portrait", wdaRect{31, 88, 772, 486}},
		{"landscape, upright window", "270", "landscape", wdaRect{73, 95, 416, 616}},
		{"landscape the other way, upright window", "90", "landscape", wdaRect{73, 95, 416, 616}},
		{"landscape, wide window", "270", "landscape", wdaRect{303, 113, 605, 493}},
		{"upside down", "180", "portrait", wdaRect{215, 120, 404, 856}},
		{"partly off the screen", "0", "portrait", wdaRect{561, 516, 375, 496}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newWindowPad(t, c.win, c.z)
			for _, ocr := range []bool{true, false} {
				for _, may := range []func(*screen.Screen) bool{mayCapture, refuse} {
					before := p.asked("GET /screenshot")
					s, at := p.read(t, ocr, may)
					w, h := 1668, 2420
					if c.orientation == "landscape" {
						w, h = h, w
					}
					if s.Width != w || s.Height != h || s.Orientation != c.orientation {
						t.Fatalf("OCR %v: screen %dx%d %s", ocr, s.Width, s.Height, s.Orientation)
					}
					g := at["General"].Bounds
					want := intersect(wdaRect{c.win.X + 20, c.win.Y + 100, c.win.Width - 40, 44}.pixels(2), screen.Rect{W: w, H: h})
					if g != want {
						t.Errorf("OCR %v: General at %v, want %v", ocr, g, want)
					}
					if b := at["Settings"].Bounds; b.Center() != middle(c.win, 1, 78, 10, 44, 44) && c.name != "partly off the screen" {
						t.Errorf("OCR %v: the back button at %v", ocr, b)
					}
					// What lies under the window's bar or was scrolled past
					// it, and a row below the window's lower edge, do not
					// show.
					for _, l := range []string{"Above the bar", "Under the bar", "Behind the bar", "Below"} {
						if e, ok := at[l]; ok {
							t.Errorf("OCR %v: %s is listed at %v", ocr, l, e.Bounds)
						}
					}
					shots := p.asked("GET /screenshot") - before
					if allowed := ocr && may(s); allowed != (shots == 1) || shots > 1 {
						t.Errorf("OCR %v: %d pictures", ocr, shots)
					}
				}
			}
			// A tap by ref reaches the element.
			_, at := p.read(t, false, mayCapture)
			if err := p.d.Tap(context.Background(), at["Storage"].Bounds.Center(), driver.TapOptions{}); err != nil {
				t.Fatal(err)
			}
			c0 := at["Storage"].Bounds.Center()
			if x, y := p.lastTap(t); math.Abs(x-float64(c0.X)/2) > 0.5 || math.Abs(y-c.win.Y-222) > 0.5 {
				t.Errorf("tapped at %v,%v points", x, y)
			}
		})
	}
}

// An iPhone app is drawn in the middle of a card as large as the screen,
// enlarged or not, and on iPadOS 26.5 and in Stage Manager enlarged in a
// window of its own: the frames measured on the Simulators.
func TestWDAWindowIPhoneApp(t *testing.T) {
	upright, wideApp := wdaRect{Width: 375, Height: 667}, wdaRect{Width: 667, Height: 375}
	whole := wdaRect{0, 0, 834, 1210}
	for _, c := range []struct {
		name, os, z string
		app, card   wdaRect // the card in the panel's points, as the next
		view        wdaRect
		win         wdaRect // where the app shows
	}{
		{"actual size", "27.0", "0", upright, whole, wdaRect{229, 271, 376, 668}, wdaRect{229.5, 271.5, 375, 667}},
		{"enlarged", "27.0", "0", upright, whole, wdaRect{89, 22, 656, 1166}, wdaRect{89.2, 22, 655.6, 1166}},
		{"enlarged, landscape", "27.0", "270", upright, whole, wdaRect{22, 382, 790, 446}, wdaRect{382.9, 22, 444.2, 790}},
		{"a larger view of its shape in the card", "27.0", "0", upright, wdaRect{31, 80, 375, 667}, wdaRect{-165, -214, 750, 1334}, wdaRect{31, 80, 375, 667}},
		{"in a window", "26.5", "0", upright, wdaRect{110, 58, 615, 1095}, wdaRect{110, 58, 615, 1095}, wdaRect{109.7, 58, 615.6, 1095}},
		// Before iPadOS 26 nothing marks its card, and the card is as large
		// as the screen all the same.
		{"actual size", "18.5", "0", upright, whole, wdaRect{229, 271, 376, 668}, wdaRect{229.5, 271.5, 375, 667}},
		{"actual size, landscape", "18.5", "270", upright, whole, wdaRect{83, 417, 668, 376}, wdaRect{417.5, 83.5, 375, 667}},
		{"enlarged", "18.5", "0", upright, whole, wdaRect{89, 22, 656, 1166}, wdaRect{89.2, 22, 655.6, 1166}},
		{"enlarged, landscape", "18.5", "270", upright, whole, wdaRect{22, 382, 790, 446}, wdaRect{382.9, 22, 444.2, 790}},
		{"turned on its side", "18.5", "0", wideApp, whole, wdaRect{83, 417, 668, 376}, wdaRect{83.5, 417.5, 667, 375}},
		{"in Stage Manager", "18.5", "0", upright, wdaRect{91, 24, 653, 1162}, wdaRect{91, 24, 653, 1162}, wdaRect{90.9, 24, 653.3, 1162}},
	} {
		p := newWindowPad(t, c.app, c.z)
		p.d.info.OSVersion = c.os
		p.cards = boardTree(card(prefs, "Settings", c.card, c.card.Height < 1210, treeNode("Other", "", "", c.view.X, c.view.Y, c.view.Width, c.view.Height)))
		if c.z == "270" && c.os != "18.5" { // with an iPhone app, the root has the interface's frame
			p.cards = wide(p.cards, "Application")
		}
		for _, ocr := range []bool{true, false} {
			s, at := p.read(t, ocr, mayCapture)
			if g, want := at["General"].Bounds.Center(), middle(c.win, c.win.Height/c.app.Height, 20, 100, c.app.Width-40, 44); s.App.ID != prefs || !nearPoint(g, want, 2) {
				t.Errorf("%s on %s, OCR %v: %q, General at %v, want %v", c.name, c.os, ocr, s.App.ID, g, want)
			}
		}
	}
}

// Without a card that tells, the labels in the picture place the app, for a
// read without OCR too; and with no picture nothing has a place, which the
// gateway refuses to tap by ref.
func TestWDAWindowWithoutCard(t *testing.T) {
	win := wdaRect{73, 95, 416, 616}
	for name, cards := range map[string]string{
		"two windows of the app":    boardTree(card(prefs, "Settings", onPanel(win, "270"), true), card(prefs, "Settings", wdaRect{0, 0, 616, 416}, false)),
		"a card of another shape":   boardTree(card(prefs, "Settings", wdaRect{100, 100, 616, 500}, true)),
		"the cards' window is wide": wide(boardTree(card(prefs, "Settings", onPanel(win, "270"), true)), "Window"),
		"views that disagree": boardTree(card(prefs, "Settings", onPanel(win, "270"), true,
			treeNode("Other", "", "", 143, 73, 583, 394))),
	} {
		p := newWindowPad(t, win, "270")
		p.cards = cards
		for _, ocr := range []bool{true, false} {
			s, at := p.read(t, ocr, mayCapture)
			if s.Width != 2420 || s.Height != 1668 {
				t.Errorf("%s, OCR %v: screen %dx%d", name, ocr, s.Width, s.Height)
			}
			if g, want := at["General"].Bounds.Center(), middle(win, 1, 20, 100, 376, 44); !nearPoint(g, want, 32) {
				t.Errorf("%s, OCR %v: General at %v, want %v", name, ocr, g, want)
			}
		}
		if n := p.asked("GET /screenshot"); n != 2 {
			t.Errorf("%s: %d pictures for two reads", name, n)
		}
		for _, ocr := range []bool{true, false} {
			for _, may := range []func(*screen.Screen) bool{refuse, nil} {
				if ocr && may == nil {
					continue // any screen may be captured
				}
				_, at := p.read(t, ocr, may)
				if _, ok := at["General"]; !ok {
					t.Errorf("%s: General is not listed", name)
				}
				for l, e := range at {
					if !e.Bounds.Empty() {
						t.Errorf("%s, no picture: %s has a place, %v", name, l, e.Bounds)
					}
				}
			}
		}
		if n := p.asked("GET /screenshot"); n != 2 {
			t.Errorf("%s: a picture was taken that may not be", name)
		}
		// With too few labels, only the elements whose text shows have a
		// place, that of the text.
		p.shows(win, "General")
		for _, ocr := range []bool{true, false} {
			_, at := p.read(t, ocr, mayCapture)
			if g, want := at["General"].Bounds.Center(), middle(win, 1, 38, 108, 84, 28); !nearPoint(g, want, 2) {
				t.Errorf("%s, one label, OCR %v: General at %v, want %v", name, ocr, g, want)
			}
			if b := at["Storage"].Bounds; !b.Empty() {
				t.Errorf("%s, one label, OCR %v: Storage has a place, %v", name, ocr, b)
			}
		}
	}
}

// iPadOS enlarges an iPhone app to the screen's height, in the middle. A few
// labels near the top also fit it enlarged to the width, which would put the
// rows further down in other rows' places: no element may be in the wrong
// row, whichever rows' text OCR reads.
func TestWDAWindowEnlargedByLabels(t *testing.T) {
	app, win := wdaRect{Width: 375, Height: 667}, wdaRect{X: 89, Y: 22, Width: 656, Height: 1166}
	p := newWindowPad(t, app, "0")
	p.cards = oddBoard()
	var rows []map[string]any
	var names []string
	for i := range 12 {
		l, y := "Entry "+string(rune('A'+i)), float64(10+50*i)
		names = append(names, l)
		rows = append(rows, treeNode("Button", "", l, 16, y, 343, 44))
	}
	p.source = treeJSON(treeNode("Application", "", "Settings", 0, 0, 375, 667, treeNode("Window", "", "", 0, 0, 375, 667, rows...)))
	for _, read := range [][]string{names, names[:3], names[:1], names[9:], nil} {
		p.d.recognize = func([]byte) ([]ocrLine, error) {
			var out []ocrLine
			for i, l := range names {
				if slices.Contains(read, l) { // 14 points high, at the left of its row
					k, y := 656.0/375, float64(10+50*i+15)
					out = append(out, ocrLine{Text: l, Confidence: 1, X: (win.X + k*32) / 834, Y: (win.Y + k*y) / 1210, W: k * 56 / 834, H: k * 14 / 1210})
				}
			}
			return out, nil
		}
		for _, ocr := range []bool{true, false} {
			_, at := p.read(t, ocr, mayCapture)
			for i, l := range names {
				b, want := at[l].Bounds, middle(win, 656.0/375, 16, float64(10+50*i), 343, 44)
				if !b.Empty() && math.Abs(float64(b.Center().Y-want.Y)) > 44 {
					t.Errorf("%d labels read, OCR %v: %s at %v, want y %d", len(read), ocr, l, b, want.Y)
				}
				if b.Empty() && slices.Contains(read, l) {
					t.Errorf("%d labels read, OCR %v: %s has no place", len(read), ocr, l)
				}
			}
		}
	}
}

// The labels do not place the app by a picture turned another way than the
// screen.
func TestWDAWindowPictureTurnedAway(t *testing.T) {
	p := newWindowPad(t, wdaRect{73, 95, 416, 616}, "270")
	p.cards, p.png = oddBoard(), pngBytes(t) // upright
	for _, ocr := range []bool{true, false} {
		if _, at := p.read(t, ocr, mayCapture); !at["General"].Bounds.Empty() {
			t.Errorf("OCR %v: General at %v", ocr, at["General"].Bounds)
		}
	}
}

// The keyboard of an app in a window is the screen's: its window has the
// interface's frames on iPadOS 27.0 and the panel's on 26.5. It covers the
// app's elements under it.
func TestWDAWindowKeyboard(t *testing.T) {
	win := wdaRect{60, 62, 404, 760}
	for name, kb := range map[string]map[string]any{
		"the interface's frames": treeNode("Window", "", "", 0, 0, 1210, 834, treeNode("Keyboard", "", "", 0, 461, 1210, 370), treeNode("Button", "", "Undo", 28, 435, 22, 20)),
		"the panel's frames":     treeNode("Window", "", "", 0, 0, 834, 1210, treeNode("Keyboard", "", "", 3, 0, 370, 1210), treeNode("Button", "", "Undo", 379, 28, 20, 22)),
	} {
		p := newWindowPad(t, win, "270")
		p.source = treeJSON(shownApp(win.Width, win.Height, kb))
		s, at := p.read(t, false, mayCapture)
		if want := (screen.Rect{X: 0, Y: 922, W: 2420, H: 740}); !s.Keyboard || s.KeyboardFrame != want {
			t.Errorf("%s: keyboard %v at %v, want %v", name, s.Keyboard, s.KeyboardFrame, want)
		}
		if b, want := at["Undo"].Bounds, (screen.Rect{X: 56, Y: 870, W: 44, H: 40}); b != want {
			t.Errorf("%s: Undo at %v, want %v", name, b, want)
		}
		if e, ok := at["Keyboard"]; ok { // the row, 700 points down
			t.Errorf("%s: a row under the keyboard is listed at %v", name, e.Bounds)
		}
		if at["General"].Bounds.Empty() {
			t.Errorf("%s: General has no place", name)
		}
		// Unsure of the app's place, the keyboard still counts as shown.
		p.cards = oddBoard()
		s, at = p.read(t, false, refuse)
		if _, row := at["Keyboard"]; !row || !s.Keyboard || !s.KeyboardFrame.Empty() || !at["General"].Bounds.Empty() {
			t.Errorf("%s, unsure: keyboard %v at %v, General at %v", name, s.Keyboard, s.KeyboardFrame, at["General"].Bounds)
		}
	}
	// A window of a size that is neither's: nothing says whose frames.
	p := newWindowPad(t, win, "270")
	p.source = treeJSON(shownApp(win.Width, win.Height, treeNode("Window", "", "", 0, 0, 500, 300, treeNode("Button", "", "Odd", 10, 10, 50, 50))))
	if _, at := p.read(t, false, refuse); !at["Odd"].Bounds.Empty() || !at["General"].Bounds.Empty() {
		t.Errorf("a window of another size: Odd at %v, General at %v", at["Odd"].Bounds, at["General"].Bounds)
	}
}

// WebDriverAgent may read an app that lies under another window. Where
// nothing marks the one on top, as in Slide Over before iPadOS 26, the read
// names no app and lists nothing; marked, the app's elements have places.
func TestWDAWindowUnderAnother(t *testing.T) {
	win, other := wdaRect{60, 100, 416, 616}, wdaRect{200, 180, 404, 60}
	for _, top := range []bool{false, true} {
		p := newWindowPad(t, win, "0")
		p.d.info.OSVersion = "18.5"
		p.cards = boardTree(card("com.other", "Other", other, false), card(prefs, "Settings", win, top))
		for _, ocr := range []bool{true, false} {
			s, at := p.read(t, ocr, mayCapture)
			if (s.App.ID == prefs) != top || at["General"].Bounds.Empty() == top || !top && len(s.Elements) != 0 {
				t.Errorf("on top %v, OCR %v: %s", top, ocr, s.Render())
			}
		}
	}
}

// An app that fills an iPad's screen takes SpringBoard's short tree too, and
// any app on an iPhone one tree, nothing else asked.
func TestWDAWindowAsksNothingMore(t *testing.T) {
	for _, c := range []struct {
		name, model string
		w, h        float64
	}{
		{"an iPad", "iPad Pro 11-inch (M5)", 834, 1210},
		{"an iPad in landscape", "iPad Pro 11-inch (M5)", 1210, 834},
		{"an iPhone app at another scale", "iPhone 17", 417, 605},
		{"no model", "", 417, 605},
	} {
		p := newWindowPad(t, wdaRect{0, 0, c.w, c.h}, "0")
		p.d.info.Model = c.model
		more := 0
		if p.d.iPad() {
			more = 1
		}
		s, at := p.read(t, false, mayCapture)
		if at["General"].Bounds.Empty() || (s.Width > s.Height) != (c.w > c.h) {
			t.Errorf("%s: screen %dx%d, General at %v", c.name, s.Width, s.Height, at["General"].Bounds)
		}
		if n, turns, sets, shots, apps := p.asked("GET /source"), p.asked("GET /rotation"), p.asked("POST /appium/settings"), p.asked("GET /screenshot"), p.asked("GET /wda/activeAppInfo"); n != 1+more || turns != 0 || sets != 1+2*more || shots != 0 || apps != 1+more {
			t.Errorf("%s: %d trees, %d rotations, %d settings, %d pictures, %d active apps", c.name, n, turns, sets, shots, apps)
		}
	}
}

// With windows on a landscape iPad, SpringBoard's tree, which WebDriverAgent
// reads when none lies over the point it looks at, has the panel's frames.
func TestWDASpringBoardWithWindows(t *testing.T) {
	p := newWindowPad(t, wdaRect{303, 113, 605, 493}, "270")
	p.app = `{"bundleId":"com.apple.springboard","name":"","pid":4}`
	p.source = boardTree(card(prefs, "Settings", wdaRect{40, 40, 300, 400}, false), card("com.other", "Other", wdaRect{400, 40, 300, 400}, false))
	s, at := p.read(t, false, mayCapture)
	if s.Width != 2420 || s.Height != 1668 || s.App.ID != "" {
		t.Fatalf("screen %dx%d of %q", s.Width, s.Height, s.App.ID)
	}
	if b, want := at["Safari"].Bounds, (screen.Rect{X: 2228, Y: 1136, W: 138, H: 136}); b != want {
		t.Errorf("Safari at %v, want %v", b, want)
	}
}

// The session must not stay on SpringBoard: a setting that fails is made up
// for before the next tree or text, and no input goes out meanwhile.
func TestWDAWindowLeavesSpringBoard(t *testing.T) {
	p := newWindowPad(t, wdaRect{60, 100, 416, 616}, "0")
	free := false
	p.onCards = func() {
		if p.d.inputMu.TryLock() {
			p.d.inputMu.Unlock()
			free = true
		}
	}
	p.autoFails = 1
	if _, err := p.d.Observe(context.Background(), driver.ObserveOptions{}); err != nil {
		t.Fatal(err)
	}
	if p.activeApp != springBoard {
		t.Fatalf("the test's setting did not fail: %q", p.activeApp)
	}
	if _, at := p.read(t, false, nil); at["General"].Bounds.Empty() {
		t.Errorf("General at %v after the setting failed", at["General"].Bounds)
	}
	for name, typed := range map[string]func() error{
		"text":  func() error { return p.d.Type(context.Background(), "hi", driver.TypeOptions{Append: true}) },
		"a key": func() error { return p.d.Key(context.Background(), driver.KeyEnter) },
		"a tap": func() error { return p.d.Tap(context.Background(), screen.Point{X: 300, Y: 300}, driver.TapOptions{}) },
		"a swipe": func() error {
			return p.d.Swipe(context.Background(), screen.Point{X: 300, Y: 300}, screen.Point{X: 300, Y: 600}, 0)
		},
		"a pinch": func() error {
			return p.d.Pinch(context.Background(), driver.Pinch{Center: screen.Point{X: 300, Y: 300}, From: 100, To: 200, Duration: 100 * time.Millisecond})
		},
		"a drag": func() error {
			return p.d.Drag(context.Background(), driver.Drag{From: screen.Point{X: 300, Y: 300}, Stops: []driver.DragStop{{Point: screen.Point{X: 300, Y: 600}, Move: 100 * time.Millisecond}}})
		},
	} {
		p.autoFails = 1
		if _, err := p.d.Observe(context.Background(), driver.ObserveOptions{}); err != nil {
			t.Fatal(err)
		}
		if err := typed(); err != nil || p.activeApp != "auto" {
			t.Errorf("%s: %v, sent to %q", name, err, p.activeApp)
		}
	}
	if p.keptOnBoard != 0 {
		t.Errorf("%d trees of SpringBoard read for the app's", p.keptOnBoard)
	}
	if free {
		t.Error("input could go out while the session took SpringBoard for the app")
	}
}

// So do Back's swipe from the edge and the mirror's touches, with one finger
// and with two.
func TestWDAWindowGesturesLeaveSpringBoard(t *testing.T) {
	ctx := context.Background()
	at := func(y int) screen.Point { return screen.Point{X: 300, Y: y} }
	for name, send := range map[string]func(d *WDADevice) error{
		"back": func(d *WDADevice) error {
			d.trees.sawApp(wdaApp{BundleID: prefs})
			d.trees.slower(prefs, treeShallow, time.Now()) // no tree to find a button in
			return d.Key(ctx, driver.KeyBack)
		},
		"a touch": func(d *WDADevice) error {
			d.Touch(ctx, driver.TouchDown, at(300))
			time.Sleep(20 * time.Millisecond)
			d.Touch(ctx, driver.TouchMove, at(600))
			return d.Touch(ctx, driver.TouchUp, at(700))
		},
		"two fingers": func(d *WDADevice) error {
			d.Touch2(ctx, driver.TouchDown, at(300), at(600))
			time.Sleep(20 * time.Millisecond)
			d.Touch2(ctx, driver.TouchMove, at(200), at(700))
			return d.Touch2(ctx, driver.TouchUp, at(100), at(800))
		},
	} {
		p := newWindowPad(t, wdaRect{60, 100, 416, 616}, "0")
		p.d.pinned.Store(true)
		p.activeApp = springBoard
		if err := send(p.d); err != nil || p.asked("POST /actions") != 1 || p.activeApp != "auto" {
			t.Errorf("%s: %v, %d gestures, sent to %q", name, err, p.asked("POST /actions"), p.activeApp)
		}
	}
}

// Back taps the button where the window has it, and the unlock swipe goes
// by the iPad's screen.
func TestWDAWindowBackAndSize(t *testing.T) {
	win := wdaRect{31, 88, 772, 486}
	p := newWindowPad(t, win, "0")
	p.windowSize = `{"width":772,"height":486}`
	ctx := context.Background()
	if w, h := p.d.sizeNow(ctx); w != 1668 || h != 2420 {
		t.Errorf("size %dx%d with a wide window on an upright iPad", w, h)
	}
	if err := p.d.Key(ctx, driver.KeyBack); err != nil {
		t.Fatal(err)
	}
	if x, y := p.lastTap(t); math.Abs(x-131) > 0.5 || math.Abs(y-120) > 0.5 {
		t.Errorf("back tapped %v,%v, want 131,120", x, y)
	}
	// Not where nothing tells the button's place, nor under a panel.
	for name, cards := range map[string]string{
		"unsure":        oddBoard(),
		"under a panel": panelOver(card(prefs, "Settings", win, true), 100, 100, 300, 300),
	} {
		p.cards = cards
		if err := p.d.Key(ctx, driver.KeyBack); err != nil {
			t.Fatal(err)
		}
		if x, _ := p.lastTap(t); x != 0 {
			t.Errorf("%s: back put the finger down at x %v, want a swipe from the edge", name, x)
		}
	}
}
