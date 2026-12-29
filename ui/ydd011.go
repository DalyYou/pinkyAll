package ui

import (
	"image"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/video"
)

// The YDD011's logical display is landscape at rotation zero. Its legacy
// compositor can put a clockwise portrait copy between black bars inside
// an otherwise landscape scrcpy frame. This is not a device rotation:
// scrcpy input, accessibility and native screenshots still use the full
// logical rectangle. Never put this correction into m.turn or picW/picH.
func yddPanel(info driver.Info, background bool, turn int, pic *video.YUV) image.Rectangle {
	if info.Platform != driver.Android || info.Model != "YDD011" || background || turn != 0 {
		return image.Rectangle{}
	}
	w, h := pic.Width, pic.Height
	if w < 320 || h < 180 || w > 1280 || w*9 < h*16-64 || w*9 > h*16+64 {
		return image.Rectangle{}
	}
	// Fit the transposed rectangle to the encoder height, including when
	// the encoder reduces the stream size. Do not crop an upright stream.
	width := (h*h + w/2) / w
	left := (w - width + 1) / 2
	stride, y := pic.Strides[0], pic.Planes[0]
	if stride < w || len(y) < (h-1)*stride+w {
		return image.Rectangle{}
	}
	// Leave a margin at the transitions for codec ringing. Check both
	// bars throughout their width, not just the often dark outer edge.
	for row := h / 32; row < h; row += h / 16 {
		for x := left / 24; x < left-12; x += left / 12 {
			if y[row*stride+x] > 28 || y[row*stride+w-1-x] > 28 {
				return image.Rectangle{}
			}
		}
	}
	return image.Rect(left, 0, left+width, h)
}

func (m *mirror) drawPicture(pt *mg.Painter, r mg.Rect) {
	if p := m.panel; !p.Empty() {
		// Sample only the active pixels, from the full-resolution bitmap.
		// The entire upright view now maps to the original touch bounds.
		src := mg.Rect{X: float32(p.Min.X), Y: float32(p.Min.Y), W: float32(p.Dx()), H: float32(p.Dy())}
		drawTurned(pt, m.bitmap, src, r, 3)
		return
	}
	bm, src := m.halves.pictureFor(m.bitmap, m.turn, r, pt.Scale())
	drawTurned(pt, bm, src, r, m.turn)
}

func mirrorImage(img *image.RGBA, panel image.Rectangle, turn int) *image.RGBA {
	if !panel.Empty() {
		return turnRGBA(img.SubImage(panel).(*image.RGBA), 3)
	}
	return turnRGBA(img, turn)
}
