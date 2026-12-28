package ios

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/DIYgod/pinky/internal/screen"
)

// Apps in a window on an iPad. Reported on iPadOS 27 in landscape (GitHub
// issue #448; not measured by us): Settings in a window of about 1280x1545
// pixels at 1145,60 of a 2752x2064 screen. Its elements' frames fit points
// from the window's corner at the display's 2 pixels a point (the back
// button at 99,32 points is at 1344,124), while raxScale took the window's
// width for the screen's and scaled them by 4.3: every element came at the
// wrong place, and those in the lower part of the window fell off the
// screen and were left out.
//
// The walk is not known to say where the window is. The picture does: the
// labels OCR read lie in the frames of the elements they name once those
// are moved by the window's corner. An app smaller than the screen is read
// as a window only when more labels agree on one corner than fit the
// frames scaled up to the screen, as those of an iPhone app shown enlarged
// do.
//
// A tap by ref goes to the middle of an element's bounds, and the rules
// judge the element the agent named: with bounds that are wrong, the tap
// lands on something nobody judged. So when an app may be in a window and
// the picture does not tell where, its elements lose their bounds, and only
// those whose label OCR found get the place of that text (placeByOCR).

const (
	// windowLabels is how many labels must agree on where a window is.
	windowLabels = 3
	// windowSlack is how far, in points, a label's box in the picture may
	// reach past its element's frame.
	windowSlack = 4
	// windowSpread is how far apart, in points, the corners the labels
	// allow may lie. The middle is taken, so a place is off by half of it
	// at most, less than half of a 44-point target. Labels in rows as wide
	// as the window tell little of where it is across.
	windowSpread = 32
	// windowPairsMax bounds the pairs weighed, as windowCorner compares
	// them three at a time. The narrowest frames say the most.
	windowPairsMax = 40
)

// windowState is what placeWindow made of an app's frame.
type windowState int

const (
	noWindow     windowState = iota // the app fills the screen, or has an iPhone's frame
	windowNone                      // smaller than the screen, and the picture shows it enlarged to fill it
	windowPlaced                    // in a window, whose corner the picture shows
	windowUnsure                    // smaller than the screen, and nothing tells where
)

// iPhoneSizes are the screens of iPhones in points, upright: the frames of
// iPhone apps on an iPad.
var iPhoneSizes = [][2]float64{{320, 480}, {320, 568}, {375, 667}, {414, 736}, {375, 812}, {414, 896},
	{390, 844}, {393, 852}, {428, 926}, {430, 932}, {402, 874}, {420, 912}, {440, 956}}

func iPhoneSized(f axpRect) bool {
	a, b := math.Min(f.W, f.H), math.Max(f.W, f.H)
	for _, s := range iPhoneSizes {
		if math.Abs(a-s[0]) < 1 && math.Abs(b-s[1]) < 1 {
			return true
		}
	}
	return false
}

// placeWindow returns els with the frames of an app in a window moved into
// points of the whole screen, the app's own frame being the screen's, when
// lines show where the window is. When it is unsure, the frames are in
// points of the right size and tell no place. Otherwise els stay as they
// are. si is the screen the right way up.
func placeWindow(els []raxElement, si screenInfo, lines []ocrLine) (out []raxElement, window axpRect, state windowState) {
	if len(els) < 2 || els[0].Object == nil || !els[0].HasFrame || si.DisplayID >= 2 || si.Scale <= 0 {
		return els, axpRect{}, noWindow
	}
	f := els[0].Frame
	w, h := float64(si.Width)/si.Scale, float64(si.Height)/si.Scale // the screen, in points
	if f.W <= 0 || f.H <= 0 || f.W > w*1.03 || f.H > h*1.03 || math.Abs(f.W-w) < 0.01*w && math.Abs(f.H-h) < 0.01*h {
		return els, axpRect{}, noWindow
	}
	pid := els[0].Object.PID
	pairs := windowPairs(els, pid, si, lines)
	x, y, spread, n := windowCorner(pairs, si.Scale)
	state = windowPlaced
	if enlarged := fittingAt(pairs, float64(si.Width)/f.W, 0, 0); n < windowLabels || n <= enlarged {
		switch {
		case enlarged >= windowLabels:
			return els, axpRect{}, windowNone
		case iPhoneSized(f):
			return els, axpRect{}, noWindow
		}
		x, y, state = 0, 0, windowUnsure
	} else if spread > windowSpread {
		// The labels do not tell its place closely.
		x, y, state = 0, 0, windowUnsure
	}
	// A corner the app names itself is exact; so is none, when the frames
	// are the screen's already.
	for _, c := range []axpRect{f, {}} {
		if state == windowPlaced && fittingAt(pairs, si.Scale, c.X, c.Y) >= n {
			x, y = c.X, c.Y
			break
		}
	}
	out = append([]raxElement(nil), els...)
	out[0].Frame = axpRect{W: w, H: h}
	for i := range out {
		// Other processes' frames are relative to the view that hosts them.
		if e := &out[i]; i > 0 && e.HasFrame && e.Object != nil && e.Object.PID == pid {
			e.Frame.X += x
			e.Frame.Y += y
		}
	}
	return out, axpRect{X: x, Y: y, W: f.W, H: f.H}, state
}

// windowPair is an element's frame, in points, and the box, in pixels, of
// the one line that reads as its label.
type windowPair struct {
	frame axpRect
	box   screen.Rect
}

// windowPairs pairs the visible elements of process pid with the lines that
// read as their labels, leaving out labels that either has twice.
func windowPairs(els []raxElement, pid int, si screenInfo, lines []ocrLine) []windowPair {
	line := map[string]int{}
	for i, l := range lines {
		k := norm(l.Text)
		if _, twice := line[k]; twice {
			i = -1
		}
		line[k] = i
	}
	count := map[string]int{}
	label := func(e raxElement) string {
		if !e.IsElement || !e.Visible || !e.HasFrame || e.Frame.W <= 0 || e.Frame.H <= 0 || e.Object == nil || e.Object.PID != pid {
			return ""
		}
		if k := norm(strings.TrimSpace(e.Label)); len([]rune(k)) >= 2 {
			return k
		}
		return ""
	}
	for _, e := range els[1:] {
		count[label(e)]++
	}
	var out []windowPair
	for _, e := range els[1:] {
		k := label(e)
		if i, ok := line[k]; k != "" && count[k] == 1 && ok && i >= 0 {
			out = append(out, windowPair{e.Frame, ocrRect(lines[i], si.Width, si.Height)})
		}
	}
	if len(out) > windowPairsMax {
		slices.SortStableFunc(out, func(a, b windowPair) int { return cmp.Compare(a.frame.W, b.frame.W) })
		out = out[:windowPairsMax]
	}
	return out
}

// corners is where a window's corner may be, in points, for p's box to lie
// in its frame at scale pixels a point; ok is false when the box is larger.
func (p windowPair) corners(scale float64) (x0, x1, y0, y1 float64, ok bool) {
	x0 = float64(p.box.X+p.box.W)/scale - p.frame.X - p.frame.W - windowSlack
	x1 = float64(p.box.X)/scale - p.frame.X + windowSlack
	y0 = float64(p.box.Y+p.box.H)/scale - p.frame.Y - p.frame.H - windowSlack
	y1 = float64(p.box.Y)/scale - p.frame.Y + windowSlack
	return x0, x1, y0, y1, x0 <= x1 && y0 <= y1
}

// windowCorner is the corner most pairs agree on, the middle of where they
// allow it, how far across or down they allow it (the wider), and how many
// agree.
func windowCorner(pairs []windowPair, scale float64) (x, y, spread float64, n int) {
	// Where most ranges overlap, some range begins, across and down.
	for _, a := range pairs {
		ax, _, _, _, ok := a.corners(scale)
		if !ok {
			continue
		}
		for _, b := range pairs {
			_, _, by, _, ok := b.corners(scale)
			if !ok {
				continue
			}
			k, right, bottom := 0, math.Inf(1), math.Inf(1)
			for _, p := range pairs {
				if x0, x1, y0, y1, ok := p.corners(scale); ok && x0 <= ax && ax <= x1 && y0 <= by && by <= y1 {
					k++
					right, bottom = math.Min(right, x1), math.Min(bottom, y1)
				}
			}
			if s := math.Max(right-ax, bottom-by); k > n || k == n && k > 0 && s < spread {
				n, x, y, spread = k, (ax+right)/2, (by+bottom)/2, s
			}
		}
	}
	return x, y, spread, n
}

// fittingAt counts the pairs whose box lies in its frame when the frames
// are moved by x, y points, at scale pixels a point.
func fittingAt(pairs []windowPair, scale, x, y float64) int {
	n := 0
	for _, p := range pairs {
		if x0, x1, y0, y1, ok := p.corners(scale); ok && x0 <= x && x <= x1 && y0 <= y && y <= y1 {
			n++
		}
	}
	return n
}
