package ui

import (
	"image"
	"image/color"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/screen"
)

// A step's outline is where the step acted, whatever the size of the
// picture it is drawn on: a recording is made smaller than the screen, and
// so are the live pictures of some phones.
func TestOverlayFitsThePicture(t *testing.T) {
	pixel, iphone := screen.Size{W: 1080, H: 2400}, screen.Size{W: 1125, H: 2436}
	target := screen.Rect{X: 40, Y: 304, W: 1000, H: 140}
	const w, h = 270, 600 // the box the picture is drawn in
	at := func(pw, ph float32) image.Rectangle {
		x := func(v int) int { return int(float32(v) * w / pw) }
		y := func(v int) int { return int(float32(v) * h / ph) }
		return image.Rect(x(target.X), y(target.Y), x(target.X+target.W), y(target.Y+target.H)).Inset(-5)
	}
	for _, c := range []struct {
		name   string
		screen screen.Size
		pw, ph float32
		want   image.Rectangle
	}{
		{"the screen's size", pixel, 1080, 2400, at(1080, 2400)},
		{"a smaller recording", pixel, 576, 1280, at(1080, 2400)},
		{"a recording an encoder rounded down", pixel, 1080, 2392, at(1080, 2400)},
		{"an iPhone's, with its padding", iphone, 1136, 2464, at(1136, 2464)},
		{"the phone turned since", pixel, 1280, 576, image.Rectangle{}},
		{"an unknown screen", screen.Size{}, 1080, 2400, at(1080, 2400)},
	} {
		t.Run(c.name, func(t *testing.T) {
			step := gateway.StepView{Target: target, Point: target.Center(), Screen: c.screen}
			tt := mg.NewTester(func(ctx *mg.Context) {
				p := pal(ctx)
				mg.Box(ctx).Size(w, h).Background(hex("#000000")).Draw(func(pt *mg.Painter, r mg.Rect) {
					drawOverlay(pt, r, p, step, stepDone, shotMarks{}, c.pw, c.ph, false)
				})
			}, w, h)
			tt.Frame()
			got := drawnIn(tt.Image())
			for _, d := range []int{got.Min.X - c.want.Min.X, got.Min.Y - c.want.Min.Y, got.Max.X - c.want.Max.X, got.Max.Y - c.want.Max.Y} {
				if d < -2 || d > 2 {
					t.Fatalf("outline at %v, want %v", got, c.want)
				}
			}
		})
	}
}

// A desktop has no element tree, so a step has no Target box; its click point
// still gets a mark in replay and in step thumbnails.
func TestOverlayMarksPointWithoutTarget(t *testing.T) {
	const w, h = 270, 600
	point := screen.Point{X: 540, Y: 1200}
	for _, tile := range []bool{false, true} {
		tt := mg.NewTester(func(ctx *mg.Context) {
			p := pal(ctx)
			mg.Box(ctx).Size(w, h).Background(hex("#000000")).Draw(func(pt *mg.Painter, r mg.Rect) {
				step := gateway.StepView{Point: point, Screen: screen.Size{W: 1080, H: 2400}}
				drawOverlay(pt, r, p, step, stepDone, shotMarks{}, 1080, 2400, tile)
			})
		}, w, h)
		tt.Frame()
		got := drawnIn(tt.Image())
		cx, cy := w/2, h/2
		if got.Empty() || got.Min.X > cx || got.Max.X < cx || got.Min.Y > cy || got.Max.Y < cy {
			t.Fatalf("tile=%v: mark at %v, want around (%d,%d)", tile, got, cx, cy)
		}
	}
}

// drawnIn is the box around what is drawn on a black picture.
func drawnIn(img image.Image) image.Rectangle {
	var out image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA); int(c.R)+int(c.G)+int(c.B) > 60 {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}
