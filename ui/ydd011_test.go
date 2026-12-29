package ui

import (
	"image"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

func TestYDD011Panel(t *testing.T) {
	d := driver.Info{Platform: driver.Android, Model: "YDD011"}
	black := func(x, y int) byte { return 16 }
	pic := lumaYUV(1280, 720, black)
	if got := yddPanel(d, false, 0, pic); got != image.Rect(438, 0, 843, 720) {
		t.Fatal(got)
	}
	if got := yddPanel(d, false, 0, lumaYUV(640, 360, black)); got != image.Rect(219, 0, 422, 360) {
		t.Fatal(got)
	}
	other := d
	other.Model = "Other"
	ios := d
	ios.Platform = driver.IOS
	for _, p := range []image.Rectangle{
		yddPanel(other, false, 0, pic), yddPanel(ios, false, 0, pic), yddPanel(d, true, 0, pic), yddPanel(d, false, 1, pic),
		yddPanel(d, false, 0, lumaYUV(720, 1280, black)), yddPanel(d, false, 0, lumaYUV(1280, 720, func(x, y int) byte { return 220 })),
	} {
		if !p.Empty() {
			t.Fatal(p)
		}
	}
}

// Draw a clockwise image with four distinct quadrants in a wide video.
// Check the rendered colors AND the coordinates received by the fake phone.
func TestYDD011MirrorAndTouch(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the approval", func() bool { _, ok := ta.approval(); return ok })
	pic := lumaYUV(1280, 720, func(x, y int) byte {
		if x < 438 || x >= 843 {
			return 0
		}
		v := byte(45)
		if y >= 360 {
			v += 55
		}
		if x < 640 {
			v += 110
		}
		return v
	})
	m := yuvMirror(ta, "pixel-9", pic)
	m.panel = yddPanel(driver.Info{Platform: driver.Android, Model: "YDD011"}, false, 0, pic)
	shot := mirrorImage(pic.RGBA(), m.panel, m.turn)
	if shot.Bounds() != image.Rect(0, 0, 720, 405) {
		t.Fatal(shot.Bounds())
	}
	tt := mg.NewTester(ta.view, 1440, 850)
	tt.Frame()
	tt.Frame()
	r := findPhone(t, tt, "Pixel 9").screen
	img := tt.Image()
	for _, tc := range []struct {
		x, y float32
		want int
	}{{.18, .2, 45}, {.82, .2, 100}, {.18, .8, 155}, {.82, .8, 210}} {
		v := int(img.RGBAAt(int(r.X+r.W*tc.x), int(r.Y+r.H*tc.y)).R)
		s := int(shot.RGBAAt(int(720*tc.x), int(405*tc.y)).R)
		if v < tc.want-10 || v > tc.want+10 || s < tc.want-10 || s > tc.want+10 {
			t.Errorf("at %v: display %d, screenshot %d, bounds %v", tc, v, s, r)
		}
	}
	for _, p := range [][2]float32{{.05, .05}, {.95, .05}, {.5, .5}, {.05, .95}, {.95, .95}, {.625, .75}} {
		tt.Frame()
		r = findPhone(t, tt, "Pixel 9").screen
		down, up := clickScreen(t, ta, tt, r, p[0], p[1])
		if down != up || !nearPoint(down, int(1280*p[0]), int(720*p[1])) {
			t.Errorf("click %v reached %v -> %v", p, down, up)
		}
	}
	for _, p := range []screen.Point{{X: 0, Y: 0}, {X: 1279, Y: 719}, {X: 800, Y: 540}} {
		if got := m.toPicture(p); got != p {
			t.Fatal(got)
		}
	}
}
