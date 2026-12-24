package ui

import (
	"context"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// TestMirrorWheelOnWindowsScrolls: a wheel on a remote Windows PC's mirror
// injects a wheel gesture at the pointer, never the TouchUp left click that
// would hit a button or switch apps. Devices keep the finger scroll.
func TestMirrorWheelOnWindowsScrolls(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.sync()
	if _, err := ta.api.ConnectWin(context.Background(), "192.168.2.101:5000", "secret",
		"http://192.168.2.101:9100", "http://192.168.2.101:8080", ""); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the Windows PC", func() bool { return ta.device("192.168.2.101:5000") != nil })
	win := *ta.device("192.168.2.101:5000")
	m := &mirror{a: ta.app, id: win.Info.ID, picW: 1280, picH: 720, boxW: 640, boxH: 360}

	// One notch down (99 DIPs on Windows) scrolls down at the pointer.
	ta.app.mirrorInput(m, win, mg.InputEvent{Kind: mg.InputScroll, DY: 99, X: 320, Y: 180})
	ta.waitFor(t, "the wheel down", func() bool { return len(ta.api.Inputs()) == 1 })
	in := ta.api.Inputs()[0]
	if in.Kind != "mouse_scroll" || in.DY != 99 || in.Point != (screen.Point{X: 640, Y: 360}) {
		t.Errorf("wheel down = %+v, want mouse_scroll dy=99 at 640,360", in)
	}

	// One notch up scrolls up.
	ta.app.mirrorInput(m, win, mg.InputEvent{Kind: mg.InputScroll, DY: -99, X: 160, Y: 90})
	ta.waitFor(t, "the wheel up", func() bool { return len(ta.api.Inputs()) == 2 })
	in = ta.api.Inputs()[1]
	if in.Kind != "mouse_scroll" || in.DY != -99 || in.Point != (screen.Point{X: 320, Y: 180}) {
		t.Errorf("wheel up = %+v, want mouse_scroll dy=-99 at 320,180", in)
	}

	// A touchpad's small increments accumulate into one wheel notch.
	for i := 0; i < 3; i++ {
		ta.app.mirrorInput(m, win, mg.InputEvent{Kind: mg.InputScroll, DY: 33, Precise: true, X: 320, Y: 180})
	}
	ta.waitFor(t, "the accumulated wheel", func() bool { return len(ta.api.Inputs()) == 3 })
	in = ta.api.Inputs()[2]
	if in.Kind != "mouse_scroll" || in.DY != 99 {
		t.Errorf("accumulated wheel = %+v, want mouse_scroll dy=99", in)
	}
	for _, in := range ta.api.Inputs() {
		if in.Kind == "touch" || in.Kind == "mouse_click" {
			t.Errorf("unexpected %+v on the Windows wheel", in)
		}
	}
	if len(ta.api.Inputs()) != 3 {
		t.Errorf("%d inputs, want 3 wheel events only", len(ta.api.Inputs()))
	}
}

func TestMirrorWheelOnPhoneStillScrollsByTouch(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the Pixel", func() bool { return ta.device("pixel-9") != nil })
	ph := *ta.device("pixel-9")
	m := &mirror{a: ta.app, id: ph.Info.ID, picW: 1080, picH: 2400, boxW: 540, boxH: 1200}
	ta.app.mirrorInput(m, ph, mg.InputEvent{Kind: mg.InputScroll, DY: 99, X: 270, Y: 600})
	ta.waitFor(t, "the finger scroll", func() bool { return len(ta.api.Inputs()) > 0 })
	in := ta.api.Inputs()[0]
	if in.Kind != "touch" || in.Action != driver.TouchDown {
		t.Errorf("phone wheel = %+v, want a touch down", in)
	}
}
