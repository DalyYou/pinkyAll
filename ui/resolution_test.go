package ui

import (
	"context"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// TestStreamResolutionMenu adds a remote Windows PC, opens ⋯ under its mirror,
// picks a higher resolution from the Stream resolution dropdown, and checks
// the fake gateway received the preset. The menu is only offered for Windows
// PCs whose screen comes over WebRTC, not for phones.
func TestStreamResolutionMenu(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.sync()
	_, err := ta.api.ConnectWin(context.Background(), "192.168.2.101:5000", "secret",
		"http://192.168.2.101:9100", "http://192.168.2.101:8080", "")
	if err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the Windows PC", func() bool { return ta.device("192.168.2.101:5000") != nil })
	ta.page = pagePhones
	d := *ta.device("192.168.2.101:5000")
	if !d.Features.Resolution {
		t.Fatal("Windows PC has no Resolution feature")
	}
	ta.sel = d.Info.ID
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if err := tt.Click(locales.PhoneMoreControls()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mustHave(t, tt, locales.PhoneStreamResolution(), locales.PhoneStreamResolutionDesc(),
		locales.PhoneStreamResolutionNative())
	if err := tt.Click(locales.PhoneStreamResolutionNative()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("1920x1080"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the resolution choice", func() bool {
		return ta.api.StreamResolutions()[d.Info.ID] == "1920x1080"
	})
}

// TestStreamResolutionNotOnPhones checks that the resolution row stays out of
// ⋯ for a phone, whose driver has no StreamResolutionSetter.
func TestStreamResolutionNotOnPhones(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the Pixel", func() bool { return ta.device("pixel-9") != nil })
	if ta.device("pixel-9").Features.Resolution {
		t.Fatal("a phone has the Resolution feature")
	}
	ta.sel = "pixel-9"
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if err := tt.Click(locales.PhoneMoreControls()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if hasText(tt, locales.PhoneStreamResolution()) {
		t.Error("the resolution row appeared on a phone")
	}
}
