package gateway

import (
	"testing"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
)

// A phone adb lists as offline or waiting to be allowed cannot say its
// name, so its driver has only what the connection says. The phone keeps
// the name Pinky knows it by, the newest one, in this run and after a
// restart.
func TestUnreadPhoneKeepsItsName(t *testing.T) {
	dir := t.TempDir()
	const id = "3e8be48e"
	p := &stepProvider{dev: demo.NewDevice(id, "Mia's phone", driver.Android)}
	online := driver.Info{ID: id, Platform: driver.Android, Name: "Mia's phone", Model: "2211133C", OSVersion: "15",
		Connection: "wifi", Backend: "scrcpy", State: driver.StateOnline}
	away := driver.Info{ID: id, Platform: driver.Android, Name: "2211133C", Model: "2211133C",
		Connection: "wifi", Backend: "scrcpy", State: driver.StateOffline, Unread: true}
	allow := driver.Info{ID: id, Platform: driver.Android, Name: id,
		Connection: "usb", Backend: "scrcpy", State: driver.StateUnauthorized, Unread: true}
	offline := func(v DeviceView) bool { return v.Info.State == driver.StateOffline }
	waits := func(v DeviceView) bool { return v.Info.State == driver.StateUnauthorized }
	check := func(when string, v DeviceView, name string) {
		t.Helper()
		if v.Info.Name != name || v.Info.Model != "2211133C" || v.Info.OSVersion != "15" {
			t.Errorf("%s: %q, a %q with Android %q; want %q, a 2211133C with Android 15", when, v.Info.Name, v.Info.Model, v.Info.OSVersion, name)
		}
	}

	p.list(&online)
	g := twoPhones(t, dir, p)
	waitOpen(t, g, id)
	p.list(&away)
	check("dropped off", viewUntil(t, g, id, "dropped off", offline), "Mia's phone")
	p.list(&allow)
	check("waiting to be allowed", viewUntil(t, g, id, "waiting to be allowed", waits), "Mia's phone")
	g.Flush()
	g.Close()

	g = twoPhones(t, dir, p)
	check("waiting to be allowed after a restart", viewUntil(t, g, id, "waiting to be allowed after a restart", waits), "Mia's phone")
	renamed := online
	renamed.Name = "Mia's old phone"
	p.list(&renamed)
	waitOpen(t, g, id)
	p.list(&away)
	check("renamed, then dropped off", viewUntil(t, g, id, "renamed, then dropped off", offline), "Mia's old phone")
}

// A phone Pinky has never read has no other name, and an emulator's id
// names a port, where another one may run by now: both show what the
// driver says.
func TestUnreadPhoneNobodyKnows(t *testing.T) {
	p := &stepProvider{dev: demo.NewDevice("3e8be48e", "Mi 10 Pro", driver.Android)}
	p.list(&driver.Info{ID: "3e8be48e", Platform: driver.Android, Name: "3e8be48e", Connection: "usb",
		State: driver.StateUnauthorized, Unread: true})
	g := stepGateway(t, p)
	v := viewUntil(t, g, "3e8be48e", "never read", func(v DeviceView) bool { return v.Info.State == driver.StateUnauthorized })
	if v.Info.Name != "3e8be48e" {
		t.Errorf("never read: %q", v.Info.Name)
	}

	const emu = "emulator-5554"
	p = &stepProvider{dev: demo.NewDevice(emu, "Pixel 9 API 35", driver.Android)}
	p.list(&driver.Info{ID: emu, Platform: driver.Android, Name: "Pixel 9 API 35", Connection: "usb",
		State: driver.StateOnline, Virtual: true})
	g = stepGateway(t, p)
	waitOnline(t, g, emu)
	p.list(&driver.Info{ID: emu, Platform: driver.Android, Name: emu, Connection: "usb",
		State: driver.StateOffline, Virtual: true, Unread: true})
	v = viewUntil(t, g, emu, "another emulator", func(v DeviceView) bool { return v.Info.State == driver.StateOffline })
	if v.Info.Name != emu {
		t.Errorf("another emulator on the port: %q", v.Info.Name)
	}
}
