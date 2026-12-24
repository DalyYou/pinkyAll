package android

import (
	"context"
	"testing"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/driver/android/scrcpy"
	"github.com/DIYgod/pinky/internal/screen"
)

// TestObserveAfterFold: a read right after the phone was unfolded or folded
// says the size of the screen in use now, with the elements placed on it,
// and not the one of the read before.
func TestObserveAfterFold(t *testing.T) {
	stubOCR(t, &ocrStub{supported: driver.ErrUnsupported})
	p := &restlessPhone{focus: "com.android.settings/.Settings", still: true}
	d := restlessDevice(t, p)
	for _, size := range []screen.Rect{{W: 1080, H: 2340}, {W: 2076, H: 2152}, {W: 1080, H: 2340}} {
		p.set(func(p *restlessPhone) { p.w, p.h = size.W, size.H })
		s, err := d.Observe(context.Background(), driver.ObserveOptions{})
		if err != nil || s.Width != size.W || s.Height != size.H {
			t.Fatalf("a read of the %dx%d screen = %+v, %v", size.W, size.H, s, err)
		}
	}
}

// TestPositionAfterFold: once the phone is unfolded under a running
// session, touches map from the size of the screen in use now. The phone is
// asked for it once a screen, not before every touch, nor when it turns, and
// again a while later when it still says the size from before.
func TestPositionAfterFold(t *testing.T) {
	ctx := context.Background()
	p := &restlessPhone{w: 1080, h: 2340}
	d := restlessDevice(t, p)
	z := &screenSizer{d: d}
	l := testLive(1080, 2340, z.size)
	touch := func(what string, vw, vh int, at screen.Point, want scrcpy.Position, sizes int) {
		t.Helper()
		l.vw, l.vh = vw, vh
		for range 2 {
			if got, err := l.position(ctx, at); err != nil || got != want {
				t.Errorf("%s: %v goes to %+v, %v; want %+v", what, at, got, err, want)
			}
		}
		if p.sizes != sizes {
			t.Errorf("%s: the phone was asked for its size %d times, want %d", what, p.sizes, sizes)
		}
	}
	touch("folded", 1080, 2340, screen.Point{X: 540, Y: 1170}, scrcpy.Position{X: 540, Y: 1170, Width: 1080, Height: 2340}, 1)
	touch("turned", 2340, 1080, screen.Point{X: 2000, Y: 100}, scrcpy.Position{X: 2000, Y: 100, Width: 2340, Height: 1080}, 1)
	// The video is ahead of wm size: the size is used for now, for every step
	// of a drag, and read again a while later.
	touch("the old size", 2076, 2152, screen.Point{X: 540, Y: 1170}, scrcpy.Position{X: 1038, Y: 1076, Width: 2076, Height: 2152}, 2)
	if z.again.IsZero() {
		t.Fatal("a size of another shape than the video's is kept")
	}
	z.again = z.again.Add(-sizeRecheck)
	p.set(func(p *restlessPhone) { p.w, p.h = 2076, 2152 })
	touch("unfolded", 2076, 2152, screen.Point{X: 1900, Y: 2000}, scrcpy.Position{X: 1900, Y: 2000, Width: 2076, Height: 2152}, 3)
	// A video the encoder takes only at half size.
	touch("unfolded, a smaller video", 1038, 1076, screen.Point{X: 1900, Y: 2000}, scrcpy.Position{X: 950, Y: 1000, Width: 1038, Height: 1076}, 4)
}
