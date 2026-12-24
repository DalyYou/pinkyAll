package ui

import (
	"context"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/screen"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// TestMirrorRightClick checks that a right click on a remote Windows PC's
// mirror injects a real mouse button click at the pointer, while a phone keeps
// the "right click is Back, middle click is Home" convention.
func TestMirrorRightClick(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.sync()
	if _, err := ta.api.ConnectWin(context.Background(), "192.168.2.101:5000", "secret",
		"http://192.168.2.101:9100", "http://192.168.2.101:8080", ""); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the Windows PC", func() bool { return ta.device("192.168.2.101:5000") != nil })
	win := *ta.device("192.168.2.101:5000")
	m := &mirror{a: ta.app, id: win.Info.ID, picW: 1280, picH: 720, boxW: 640, boxH: 360}
	ta.app.mirrorInput(m, win, mg.InputEvent{Kind: mg.InputPointerDown, Button: 1, X: 320, Y: 180})
	ta.waitFor(t, "the right click", func() bool { return len(ta.api.Inputs()) == 1 })

	inputs := ta.api.Inputs()
	in := inputs[0]
	if in.Kind != "mouse_click" || in.Action != driver.TouchAction(driver.MouseRight) ||
		in.Point != (screen.Point{X: 640, Y: 360}) {
		t.Errorf("right click = %+v, want mouse_click right at 640,360", in)
	}

	// Middle click on Windows likewise injects a middle mouse button.
	ta.app.mirrorInput(m, win, mg.InputEvent{Kind: mg.InputPointerDown, Button: 2, X: 160, Y: 90})
	ta.waitFor(t, "the middle click", func() bool { return len(ta.api.Inputs()) == 2 })
	inputs = ta.api.Inputs()
	if inputs[1].Kind != "mouse_click" ||
		inputs[1].Action != driver.TouchAction(driver.MouseMiddle) ||
		inputs[1].Point != (screen.Point{X: 320, Y: 180}) {
		t.Errorf("middle click = %+v", inputs)
	}
}

func TestMirrorRightClickOnPhoneIsBack(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the Pixel", func() bool { return ta.device("pixel-9") != nil })
	ph := *ta.device("pixel-9")
	m := &mirror{a: ta.app, id: ph.Info.ID, picW: 1080, picH: 2400, boxW: 540, boxH: 1200}
	ta.app.mirrorInput(m, ph, mg.InputEvent{Kind: mg.InputPointerDown, Button: 1, X: 270, Y: 600})
	ta.waitFor(t, "the phone back key", func() bool { return len(ta.api.Inputs()) == 1 })
	inputs := ta.api.Inputs()
	if inputs[0].Kind != "key" || inputs[0].Key != driver.KeyBack {
		t.Errorf("phone right click = %+v, want KeyBack", inputs)
	}
	if ph.Info.Platform == driver.Windows {
		t.Fatal("test phone reported as Windows")
	}
	var _ gateway.DeviceView = ph
}
