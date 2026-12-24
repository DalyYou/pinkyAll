package ui

import (
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// newPhoneApp is a client with adding new phones automatically off and an
// Android phone Pinky has not used plugged in.
func newPhoneApp(t *testing.T) (*testApp, string) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50})
	ta.api.SetAutoAdd(false)
	id := ta.api.PlugInNew("Lab Pixel")
	ta.waitFor(t, "the new phone", func() bool { return ta.device(id) != nil })
	return ta, id
}

// TestNewPhonePage: the page of a new phone says why Pinky waits; Use
// connects it.
func TestNewPhonePage(t *testing.T) {
	ta, id := newPhoneApp(t)
	ta.sel = id
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	mustHave(t, tt, locales.NewPhoneTitle("Lab Pixel"), locales.NewPhoneDetail(), locales.NewPhoneUseNote(),
		locales.NewPhoneIgnoreNote(), "New phone") // the sidebar's status line
	if hasText(tt, "See what's wrong") || hasText(tt, "Show the steps") || hasText(tt, locales.FoundIgnoreNote()) {
		t.Errorf("a new phone's page offers the setup steps or Wi-Fi's notes: %q", tt.Texts())
	}
	if err := tt.Click("Use Lab Pixel"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the phone online", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })
	tt.Frame()
	if hasText(tt, locales.NewPhoneTitle("Lab Pixel")) {
		t.Error("the page still asks after Use")
	}
}

// TestNewPhoneIgnore: Ignore in Settings › Devices takes the phone off the
// list without removing it, and says how to use it after all.
func TestNewPhoneIgnore(t *testing.T) {
	ta, id := newPhoneApp(t)
	ta.page, ta.set.sec = pageSettings, secPhones
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	mustHave(t, tt, "Lab Pixel", locales.SettingsPhonesNew())
	if err := tt.Click("Ignore Lab Pixel"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the phone gone", func() bool { return ta.device(id) == nil && !ta.foundBusy(id) })
	if got := ta.api.Removals(); len(got) != 0 {
		t.Errorf("Ignore removed the phone: %+v", got)
	}
	if !slices.Contains(ta.toasts, locales.NewPhoneIgnored("Lab Pixel")) {
		t.Errorf("toasts %q", ta.toasts)
	}
}

// TestSettingsAutoAddSwitch: Settings › Devices turns adding new phones
// automatically off and on again, in the gateway too.
func TestSettingsAutoAddSwitch(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50})
	ta.page, ta.set.sec = pageSettings, secPhones
	tt := mg.NewTester(ta.view, 1280, 1600)
	tt.Frame()
	mustHave(t, tt, locales.SettingsPhonesAutoAdd(), locales.SettingsPhonesAutoAddDesc())
	if !ta.settings.AutoAddPhones {
		t.Fatal("adding new phones automatically is off by default")
	}
	if err := tt.Click(locales.SettingsPhonesAutoAdd()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "off in the gateway", func() bool { return !ta.api.AutoAdd() })
	if ta.settings.AutoAddPhones {
		t.Error("the setting stayed on")
	}
	tt.Frame()
	if err := tt.Click(locales.SettingsPhonesAutoAdd()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "on again", func() bool { return ta.api.AutoAdd() })
}

// TestAddAndroidNewPhone: Add device › Android offers Use for a new phone
// plugged in while adding new phones automatically is off.
func TestAddAndroidNewPhone(t *testing.T) {
	ta, id := newPhoneApp(t)
	d := ta.device(id)
	tt := mg.NewTester(func(c *mg.Context) { ta.plugStatus(c, d) }, 900, 600)
	tt.Frame()
	mustHave(t, tt, locales.AddAndroidFoundNew("Lab Pixel"))
	if err := tt.Click("Use Lab Pixel"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the phone online", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })
}
