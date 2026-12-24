package ui

import (
	"slices"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// TestUnlockWithoutPIN: a phone whose lock screen asks for nothing gets a
// plain Unlock on every card, with no word of a PIN or of confirming, even
// where the system cannot keep PINs or the phone once refused one.
// Settings › Safety › Unlock from this computer still switches it off.
func TestUnlockWithoutPIN(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.waitFor(t, "the phones and the keychain probe", func() bool { return ta.pin.ready && len(ta.devices) > 0 })
	d := ta.devices[0]
	id := d.Info.ID
	d.Status, d.Features.Unlock, d.LockOpen = gateway.DeviceLocked, true, true
	ta.devices[0], ta.needs, ta.sel, ta.page = d, nil, id, pagePhones
	ta.settings.UnlockFromComputer = true
	ta.unlocks = map[string]bool{id: true}
	confirm, keep := unlockWords()

	unlock := gateway.NeedView{ID: "unlock:" + id, Kind: gateway.NeedUnlock, DeviceID: id, Agent: "Pinky"}
	handoff := gateway.NeedView{ID: "handoff-1", Kind: gateway.NeedHandoff, DeviceID: id, Agent: "Claude Code",
		Title: "Unlock the phone", EndsOnUnlock: true}
	cards := map[string]func(c *mg.Context){
		"the phone's page": func(c *mg.Context) { ta.lockCard(c, ta.devices[0]) },
		"the unlock card":  func(c *mg.Context) { ta.unlockControls(c, unlock) },
		"a handoff":        func(c *mg.Context) { ta.handoffControls(c, handoff) },
	}
	show := func(card func(c *mg.Context)) *mg.Tester {
		tt := mg.NewTester(card, 420, 400)
		tt.Frame()
		return tt
	}
	for name, card := range cards {
		for _, c := range []struct {
			what string
			set  func()
		}{
			{"", func() { ta.pin.supported, ta.pin.wrong[id] = true, false }},
			{", no keychain", func() { ta.pin.supported = false }},
			{", a refused PIN", func() { ta.pin.supported, ta.pin.saved[id], ta.pin.wrong[id] = true, true, true }},
		} {
			c.set()
			tt := show(card)
			if !slices.Contains(tt.Texts(), "Unlock") {
				t.Errorf("%s%s: no Unlock: %q", name, c.what, tt.Texts())
			}
			for _, no := range []string{confirm, keep, "PIN", "Try again"} {
				if hasText(tt, no) {
					t.Errorf("%s%s: says %q: %q", name, c.what, no, tt.Texts())
				}
			}
			ta.pin.supported, ta.pin.saved[id], ta.pin.wrong[id] = true, false, false
		}
		ta.settings.UnlockFromComputer = false
		if tt := show(card); slices.Contains(tt.Texts(), "Unlock") {
			t.Errorf("%s: Unlock while the setting is off: %q", name, tt.Texts())
		}
		ta.settings.UnlockFromComputer = true
	}

	// The same phone with a PIN set asks for it.
	ta.devices[0].LockOpen = false
	if tt := show(cards["the phone's page"]); !hasText(tt, "Save PIN…") {
		t.Errorf("a phone with a PIN: %q", tt.Texts())
	}
	ta.devices[0].LockOpen = true
	tt := show(cards["the phone's page"])
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the unlock", func() bool { return !ta.pin.unlocking[id] })
}
