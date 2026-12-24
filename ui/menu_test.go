package ui

import (
	"runtime"
	"testing"

	"github.com/egoist/mygo"
	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/ui/fakeapi"
)

// The app's own menu quits Pinky, with the system's keys for it. A Linux
// desktop may show no tray icons, as GNOME without an extension, and closing
// the window only hides it: the menu is then the one way to quit in the app.
func TestMenuQuits(t *testing.T) {
	keys := map[string]string{"darwin": "Cmd+Q", "linux": "Ctrl+Q"}[runtime.GOOS]
	if keys == "" {
		t.Skip("the tray icon, always there on Windows, has Exit")
	}
	a := newTestApp(t, fakeapi.OnePhone).app
	a.setMenu()
	var quit []*mygo.MenuItem
	var walk func([]*mygo.MenuItem)
	walk = func(items []*mygo.MenuItem) {
		for _, it := range items {
			if it.Role == mygo.RoleQuit {
				quit = append(quit, it)
			}
			walk(it.Submenu)
		}
	}
	walk(mygo.App.Menu().Items())
	if len(quit) != 1 {
		t.Fatalf("the app's menu has %d items that quit, want 1", len(quit))
	}
	if quit[0].Accelerator != keys {
		t.Errorf("the item's keys are %q, want %q", quit[0].Accelerator, keys)
	}
}

// On Linux Ctrl+Q reaches the window's content, not the menu: the main
// window and a phone's own window quit on it.
func TestQuitKey(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the menu takes the key on macOS, and Windows has none")
	}
	ta := newTestApp(t, fakeapi.OnePhone)
	quits := 0
	ta.quit = func() { quits++ }
	ta.waitFor(t, "the phone", func() bool { return len(ta.devices) > 0 })
	press := func(window string, wt *mg.Tester) {
		t.Helper()
		quits = 0
		wt.Frame()
		wt.Key(mg.Cmd, mg.KeyQ)
		wt.Frame()
		if quits != 1 {
			t.Errorf("Ctrl+Q in %s quit %d times, want once", window, quits)
		}
	}
	press("the main window", mg.NewTester(ta.view, 1280, 820))
	img, _ := fakeCheckout(t, 360, 800, 3, false)
	stillMirror(ta, "pixel-9", img)
	ta.openPhoneWindow("pixel-9")
	press("a phone's window", windowTester(ta, "pixel-9", 300, 640))
}
