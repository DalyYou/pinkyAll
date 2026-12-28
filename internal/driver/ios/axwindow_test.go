package ios

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// windowApp is a Settings-like app of w x h points: its frames start at its
// own corner, moved by x, y.
func windowApp(w, h, x, y float64) []raxElement {
	el := func(label string, r axpRect) raxElement {
		r.X, r.Y = r.X+x, r.Y+y
		return raxElement{Object: &axpObject{PID: 7}, Label: label, Frame: r, HasFrame: true, IsElement: true, Visible: true, Enabled: true}
	}
	return []raxElement{
		{Object: &axpObject{PID: 7, IsApp: true}, Parent: -1, Label: "Settings", Frame: axpRect{X: x, Y: y, W: w, H: h}, HasFrame: true},
		el("Back", axpRect{X: 78, Y: 10, W: 44, H: 44}),
		el("General", axpRect{X: 280, Y: 24, W: 64, H: 22}),
		el("About", axpRect{X: 20, Y: 100, W: 600, H: 44}),
		el("Software Update", axpRect{X: 20, Y: 144, W: 600, H: 44}),
		el("Storage", axpRect{X: 20, Y: 400, W: 600, H: 44}),
		el("Keyboard", axpRect{X: 20, Y: 700, W: 600, H: 44}), // below 480 points
	}
}

// pictured is the lines OCR reads of els: each label at the left of its
// frame, at scale pixels a point from the corner x, y in points.
func pictured(els []raxElement, si screenInfo, scale, x, y float64) []ocrLine {
	var out []ocrLine
	for _, e := range els[1:] {
		if e.Label == "Back" {
			continue // an arrow
		}
		w := math.Min(e.Frame.W, float64(8*len(e.Label)))
		out = append(out, ocrLine{Text: e.Label, Confidence: 1,
			X: (e.Frame.X + x) * scale / float64(si.Width), Y: (e.Frame.Y + y + e.Frame.H/2 - 8) * scale / float64(si.Height),
			W: w * scale / float64(si.Width), H: 16 * scale / float64(si.Height)})
	}
	return out
}

// GitHub issue #448: an iPad app in a window is listed where it is on the
// screen, also its lower part.
func TestPlaceWindow(t *testing.T) {
	si := screenInfo{Width: 2752, Height: 2064, Scale: 2, Orientation: "rot90"}
	const x, y = 572.5, 30.0
	for name, els := range map[string][]raxElement{
		"frames from the window's corner": windowApp(640, 772, 0, 0),
		"frames of the screen":            windowApp(640, 772, x, y),
	} {
		dx, dy := x-els[0].Frame.X, y-els[0].Frame.Y
		first := els[1].Frame
		got, _, state := placeWindow(els, si, pictured(els, si, 2, dx, dy))
		if state != windowPlaced {
			t.Fatalf("%s: not read as a window", name)
		}
		scale := raxScale(got[0], si)
		if scale != 2 {
			t.Fatalf("%s: scale %v", name, scale)
		}
		if els[1].Frame != first {
			t.Errorf("%s: the walk's own elements changed", name)
		}
		out, _, _ := raxScreenElements(got, scale, si.Width, si.Height, "com.apple.Preferences")
		at := map[string]screen.Point{}
		for _, e := range out {
			at[e.Label] = e.Bounds.Center()
		}
		for label, want := range map[string]screen.Point{"Back": {X: 1345, Y: 124}, "General": {X: 1769, Y: 130}, "Keyboard": {X: 1785, Y: 1504}} {
			p, listed := at[label]
			if !listed || math.Abs(float64(p.X-want.X)) > 24 || math.Abs(float64(p.Y-want.Y)) > 24 {
				t.Errorf("%s: %s at %v (listed %v), want %v", name, label, p, listed, want)
			}
		}
	}
}

// Labels in rows as wide as the window leave its place across open: the
// middle of what they allow was 240 points off.
func TestPlaceWindowWideRows(t *testing.T) {
	si := screenInfo{Width: 2752, Height: 2064, Scale: 2, Orientation: "rot90"}
	const x, y = 572.5, 30.0
	rows := func(dx, dy float64) []raxElement {
		els := windowApp(640, 772, dx, dy)
		return append(els[:1:1], els[3:]...)
	}
	els := rows(0, 0)
	if _, _, state := placeWindow(els, si, pictured(els, si, 2, x, y)); state != windowUnsure {
		t.Errorf("rows alone: %v, want unsure", state)
	}
	// The title is in the tree, but OCR did not read it.
	all := windowApp(640, 772, 0, 0)
	if _, _, state := placeWindow(all, si, pictured(els, si, 2, x, y)); state != windowUnsure {
		t.Errorf("rows and a title not read: %v, want unsure", state)
	}
	// Not even when the app's own frame names a corner they fit.
	els = rows(0, 0)
	els[0].Frame.X, els[0].Frame.Y = x, y
	if _, _, state := placeWindow(els, si, pictured(els, si, 2, x, y)); state != windowUnsure {
		t.Errorf("rows and a corner the app names: %v, want unsure", state)
	}
}

// Frames stay as they come where the app fills the screen, or is an
// iPhone's; where nothing tells, the read is unsure.
func TestPlaceWindowOthers(t *testing.T) {
	si := screenInfo{Width: 2064, Height: 2752, Scale: 2, Orientation: "rot0"}
	small := windowApp(640, 772, 0, 0)
	shaped := windowApp(640, 853, 0, 0)
	phone := windowApp(402, 874, 0, 0)
	full := windowApp(1032, 1376, 0, 0)
	second := si
	second.DisplayID = 2
	for _, c := range []struct {
		name  string
		els   []raxElement
		si    screenInfo
		lines []ocrLine
		want  windowState
	}{
		{"an app shown enlarged", small, si, pictured(small, si, 2064.0/640, 0, 0), windowNone},
		{"an iPhone app without a picture", phone, si, nil, noWindow},
		{"an iPhone-sized window", phone, si, pictured(phone, si, 2, 100, 100), windowPlaced},
		{"no picture", small, si, nil, windowUnsure},
		{"the screen's shape, no picture", shaped, si, nil, windowUnsure},
		{"the screen's shape, two labels", shaped, si, pictured(shaped[:4], si, 2, 100, 100), windowUnsure},
		{"the screen's shape, enlarged", shaped, si, pictured(shaped, si, 2064.0/640, 0, 0), windowNone},
		{"the screen's shape, in a window", shaped, si, pictured(shaped, si, 2, 100, 100), windowPlaced},
		{"two labels", small, si, pictured(small[:4], si, 2, 100, 100), windowUnsure},
		{"a window that nearly fills the screen", windowApp(1032, 1346, 0, 0), si, pictured(windowApp(1032, 1346, 0, 0), si, 2, 0, 30), windowPlaced},
		{"an app that fills the screen", full, si, pictured(full, si, 2, 0, 0), noWindow},
		{"a second display", small, second, pictured(small, si, 2, 100, 100), noWindow},
	} {
		got, _, state := placeWindow(c.els, c.si, c.lines)
		if state != c.want {
			t.Errorf("%s: %v, want %v", c.name, state, c.want)
		}
		if (state == noWindow || state == windowNone) && &got[0] != &c.els[0] {
			t.Errorf("%s: the frames changed", c.name)
		}
	}
}

// Many labels do not make a read slow.
func TestPlaceWindowManyLabels(t *testing.T) {
	si := screenInfo{Width: 2752, Height: 2064, Scale: 2, Orientation: "rot90"}
	els := windowApp(640, 772, 0, 0)
	for i := range 400 {
		e := els[2]
		e.Label, e.Frame = fmt.Sprintf("Label %d", i), axpRect{X: float64(20 + 90*(i%6)), Y: float64(60 + 10*(i/6)), W: 80, H: 20}
		els = append(els, e)
	}
	start := time.Now()
	if _, _, state := placeWindow(els, si, pictured(els, si, 2, 100, 100)); state != windowPlaced {
		t.Errorf("state %v", state)
	}
	if n := len(windowPairs(els, 7, si, pictured(els, si, 2, 100, 100))); n != windowPairsMax {
		t.Errorf("%d pairs, want %d (took %v)", n, windowPairsMax, time.Since(start))
	}
}

// windowPhone is an iPad with Notes in a window of 640x772 points at x, y,
// read through a scripted remoteAXService.
type windowPhone struct {
	*fallbackPhone
	els []raxElement
}

const windowX, windowY = 572.5, 30.0

func newWindowPhone() *windowPhone {
	p := &windowPhone{fallbackPhone: newFallbackPhone(), els: windowApp(640, 772, 0, 0)}
	for i := range p.els {
		p.els[i].Object = &axpObject{PID: 951, ID: uint64(i + 1), IsApp: i == 0}
	}
	si := screenInfo{Width: 2752, Height: 2064, Scale: 2}
	d := p.d
	d.info.Model = "iPad Pro 13-inch (M4)"
	d.scr, d.raxErr, d.raxFailedAt = si, nil, time.Time{}
	d.done, d.l = make(chan struct{}), &link{}
	d.readInfo = func(context.Context, string) (displayInfo, error) { return displayInfo{Screen: si}, nil }
	d.recognize = func([]byte) ([]ocrLine, error) {
		p.ocrs.Add(1)
		return pictured(p.els, si, 2, windowX, windowY), nil
	}
	d.rax = p.session()
	d.raxDialFn = func(context.Context, time.Duration) (*raxSession, error) { return p.session(), nil }
	return p
}

func (p *windowPhone) session() *raxSession {
	s := idleRAX()
	s.answer = func(r axpRequest) (*axpResponse, error) {
		ok := func(v any) (*axpResponse, error) { return &axpResponse{RequestType: r.Type, Result: v}, nil }
		switch {
		case r.Type == axpReqFrontmostApp:
			return ok(p.els[0].Object)
		case r.Type == axpReqAttributes && r.Object.PID == 951 && int(r.Object.ID) <= len(p.els):
			e := p.els[r.Object.ID-1]
			ad := axpDict{axpAttrFrame: e.Frame, axpAttrLabel: e.Label, axpAttrIsElement: e.IsElement, axpAttrIsVisible: true}
			if e.Object.IsApp {
				var kids []any
				for _, k := range p.els[1:] {
					kids = append(kids, k.Object)
				}
				ad[axpAttrChildren] = kids
			}
			return ok(ad)
		}
		return nil, fmt.Errorf("test: no answer to request %d, attribute %d", r.Type, r.Attribute)
	}
	return s
}

func (p *windowPhone) observe(t *testing.T, ocr bool, may func(*screen.Screen) bool) map[string]screen.Element {
	t.Helper()
	s, st, err := p.d.ObserveWithStats(t.Context(), driver.ObserveOptions{OCR: ocr, MayCapture: may})
	if err != nil || s.App.ID != notesApp.ID {
		t.Fatalf("read = %+v, %v", s, err)
	}
	if st.Source != "remoteax" {
		t.Fatalf("read through %q: %v", st.Source, st.Trace)
	}
	at := map[string]screen.Element{}
	for _, e := range s.Elements {
		if e.Source != screen.SourceOCR {
			at[e.Label] = e
		} else if !ocr {
			t.Errorf("a read without OCR lists its text: %q", e.Label)
		}
	}
	return at
}

// The read an agent gets, and the one without OCR before an action and
// after an approval, list the window's elements where they are.
func TestWindowRead(t *testing.T) {
	p := newWindowPhone()
	want := map[string]screen.Point{"Back": {X: 1345, Y: 124}, "About": {X: 1785, Y: 304}, "Keyboard": {X: 1785, Y: 1504}}
	for _, ocr := range []bool{true, false, false} {
		at := p.observe(t, ocr, mayCapture)
		for label, w := range want {
			c := at[label].Bounds.Center()
			if at[label].Bounds.Empty() || math.Abs(float64(c.X-w.X)) > 32 || math.Abs(float64(c.Y-w.Y)) > 32 {
				t.Errorf("OCR %v: %s at %v, want %v", ocr, label, at[label].Bounds, w)
			}
		}
	}
	if n := p.shots.Load(); n != 3 {
		t.Errorf("%d pictures for three reads", n)
	}
}

// Without a picture nothing tells where the window is: its elements have no
// place, which the gateway refuses to tap by ref, and none is taken of an
// app that may not be captured.
func TestWindowReadRefusedPicture(t *testing.T) {
	p := newWindowPhone()
	no := func(*screen.Screen) bool { return false }
	for _, ocr := range []bool{true, false} {
		at := p.observe(t, ocr, no)
		if len(at) != len(p.els)-1 {
			t.Errorf("OCR %v: %d elements, want %d", ocr, len(at), len(p.els)-1)
		}
		for label, e := range at {
			if !e.Bounds.Empty() {
				t.Errorf("OCR %v: %s has a place, %v", ocr, label, e.Bounds)
			}
		}
	}
	if n := p.shots.Load(); n != 0 {
		t.Errorf("%d pictures of an app that may not be captured", n)
	}
}

// The tap that gives a field its focus back goes by a read without a
// picture: none is made in a window, also when the last read had no OCR.
func TestWindowNoRefocusTap(t *testing.T) {
	for _, ocr := range []bool{true, false} {
		p := newWindowPhone()
		p.observe(t, ocr, mayCapture)
		_, _, err := deviceFocusIO{d: p.d, rax: p.session()}.read(t.Context())
		if !errors.Is(err, errRefocusWindow) {
			t.Errorf("after a read with OCR %v: %v, want %v", ocr, err, errRefocusWindow)
		}
	}
}
