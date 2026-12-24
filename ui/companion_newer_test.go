package ui

import (
	"slices"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// Tests of newer_elsewhere: Pinky on the phone is signed with another key
// and newer than the bundled build, which Android does not replace with an
// older one, so nothing Pinky does replaces it and Pinky removes nothing.
// The person switches by uninstalling it on the phone.

// TestCompanionNewerElsewhereIsLeftToThePerson: the phone's card says how the
// person switches to Pinky's build and offers no Reinstall, Install or
// Update; automatic updates leave the app alone; and an Install or a
// Reinstall that ends at it, as where the state read before was older, asks
// nothing and shows no error, as the card says it all. Pinky on the phone,
// installed as it is, can still do tasks.
func TestCompanionNewerElsewhereIsLeftToThePerson(t *testing.T) {
	ut := newUpdateTest(t, fakeapi.Companion)
	ut.api.SetCompanionSignedElsewhere("pixel-9", driver.CompanionNewerElsewhere)
	tt := mg.NewTester(ut.view, 1280, 820)
	ut.frameUntil(t, tt, "the card", func() bool { return hasText(tt, locales.CompanionNewerElsewhereTitle()) })
	mustHave(t, tt, locales.CompanionNewerElsewhereBody())
	for _, label := range []string{locales.CompanionReinstallLabel("Pixel 9"), locales.CompanionInstallLabel("Pixel 9"), locales.CompanionUpdateLabel("Pixel 9")} {
		if _, ok := tt.Find(label); ok {
			t.Errorf("the card offers %q: %q", label, tt.Texts())
		}
	}
	for _, s := range []string{locales.CompanionReinstallTitle(), locales.CompanionReinstallDeletes(), locales.UpdateCompanionAuto(), locales.CompanionAllowHint()} {
		if hasText(tt, s) {
			t.Errorf("the card says %q: %q", s, tt.Texts())
		}
	}
	if !ut.phoneTasksFor(*ut.device("pixel-9")) {
		t.Error("no tasks on the phone, where Pinky on the phone is installed")
	}

	for range 3 {
		ut.updateTick(time.Now())
		ut.sync()
	}
	ut.updateTick(time.Now().Add(7 * time.Hour))
	ut.sync()
	if ut.companionUpdating("pixel-9") || len(ut.api.CompanionUpdates()) != 0 || len(ut.api.Replaces()) != 0 || len(ut.api.Installs()) != 0 {
		t.Fatalf("Pinky changed the app by itself: updates %v, reinstalls %v, installs %v", ut.api.CompanionUpdates(), ut.api.Replaces(), ut.api.Installs())
	}

	d := *ut.device("pixel-9")
	for name, run := range map[string]func(gateway.DeviceView){"Install": ut.installCompanion, "Reinstall": ut.replaceCompanion} {
		ut.comp.state["pixel-9"] = driver.CompanionOutdated // as read before
		run(d)
		ut.frameUntil(t, tt, name, func() bool { return ut.comp.installing["pixel-9"].IsZero() })
		if got := ut.comp.state["pixel-9"]; got != driver.CompanionNewerElsewhere {
			t.Errorf("%s: state %q, want newer_elsewhere", name, got)
		}
		if ut.comp.confirm != "" || ut.comp.err["pixel-9"] != "" || ut.comp.removed["pixel-9"] || ut.comp.reinstalled["pixel-9"] {
			t.Errorf("%s: asking about %q, error %q, removed %v, reinstalled %v", name, ut.comp.confirm, ut.comp.err["pixel-9"],
				ut.comp.removed["pixel-9"], ut.comp.reinstalled["pixel-9"])
		}
		if slices.Contains(ut.toasts, locales.CompanionOnToast("Pixel 9")) {
			t.Errorf("%s: a ready toast: %q", name, ut.toasts)
		}
		tt.Frame()
		mustHave(t, tt, locales.CompanionNewerElsewhereTitle(), locales.CompanionNewerElsewhereBody())
	}
	if len(ut.api.Replaces()) != 0 || len(ut.api.Installs()) != 0 {
		t.Errorf("reinstalls %v, installs %v", ut.api.Replaces(), ut.api.Installs())
	}
}

// TestCompanionReinstallInPlaceSaysDataKept: a Reinstall the person
// confirmed, which would have deleted the app's data, that updated the app
// in place after all, as its certificate showed the bundled key, says that
// its data is kept, not merely that it is ready. An Install, and a Reinstall
// where no app was installed, still say that it is ready.
func TestCompanionReinstallInPlaceSaysDataKept(t *testing.T) {
	kept, ready := locales.CompanionKeptToast("Pixel 9"), locales.CompanionOnToast("Pixel 9")
	for _, c := range []struct {
		name    string
		cs      driver.CompanionState
		replace bool
		want    string
	}{
		{"Reinstall, in place", driver.CompanionOutdated, true, kept},
		{"Install", driver.CompanionOutdated, false, ready},
		{"Reinstall, none installed", driver.CompanionMissing, true, ready},
	} {
		t.Run(c.name, func(t *testing.T) {
			ta := newTestApp(t, fakeapi.Companion)
			ta.api.SetCompanion("pixel-9", c.cs)
			ta.waitFor(t, "Pixel 9", func() bool { return ta.device("pixel-9") != nil })
			ta.setUpCompanion(*ta.device("pixel-9"), c.replace)
			ta.waitFor(t, "the install", func() bool { return ta.comp.installing["pixel-9"].IsZero() })
			if !slices.Contains(ta.toasts, c.want) {
				t.Errorf("toasts %q, want %q", ta.toasts, c.want)
			}
			if other := map[string]string{kept: ready, ready: kept}[c.want]; slices.Contains(ta.toasts, other) {
				t.Errorf("toasts %q, and %q among them", ta.toasts, other)
			}
			if ta.comp.reinstalled["pixel-9"] || len(ta.api.Replaces()) != 0 || ta.comp.err["pixel-9"] != "" {
				t.Errorf("reinstalled %v, reinstalls %v, error %q", ta.comp.reinstalled["pixel-9"], ta.api.Replaces(), ta.comp.err["pixel-9"])
			}
		})
	}
}

// TestCompanionLineAndCheckupForNewerElsewhere: Settings › Devices and the
// checkup say that the app is a newer build signed with another key, and the
// checkup offers no button, as nothing Pinky does replaces it.
func TestCompanionLineAndCheckupForNewerElsewhere(t *testing.T) {
	const line = "Pinky on the phone is a newer version signed with another key"
	if got := companionLine(driver.CompanionNewerElsewhere); got != line {
		t.Errorf("companionLine = %q, want %q", got, line)
	}
	ta := newTestApp(t, fakeapi.Companion)
	ta.api.SetCompanionSignedElsewhere("pixel-9", driver.CompanionNewerElsewhere)
	ta.sync()
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "the companion state", func() bool { tt.Frame(); return ta.comp.state["pixel-9"] == driver.CompanionNewerElsewhere })
	ta.openCheckup(*ta.device("pixel-9"))
	ta.frameUntil(t, tt, "the checkup", func() bool { r := ta.checkupOf("pixel-9"); return r != nil && r.have && !r.running })
	mustHave(t, tt, locales.CheckCompanionNewerElsewhere())
	for _, b := range []string{locales.CompanionReinstall(), locales.CompanionInstall(), locales.CompanionUpdate(), locales.CompanionTurnOn()} {
		if _, ok := tt.Find(b); ok {
			t.Errorf("the checkup offers %q: %q", b, tt.Texts())
		}
	}
	if hasText(tt, locales.CompanionReinstallDeletes()) {
		t.Errorf("the checkup speaks of a reinstall: %q", tt.Texts())
	}
	ta.page, ta.set.sec = pageSettings, secPhones
	tt.Frame()
	mustHave(t, tt, line)
}
