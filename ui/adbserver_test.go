package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// cutOffApp is the three phones with the Galaxy on the network, where the
// computer's adb server cannot reach it though Pinky can.
func cutOffApp(t *testing.T) (*testApp, string) {
	t.Helper()
	const id = "galaxy-s25"
	ta := newTestApp(t, fakeapi.ThreePhones)
	ta.api.CutOffServer(id)
	ta.waitFor(t, "the Galaxy cut off", func() bool { d := ta.device(id); return d != nil && serverCutOff(*d) })
	return ta, id
}

// TestServerCutOffPage: the page of an Android phone on the network that
// the computer's adb server cannot reach, though Pinky can (the Mi 10 Pro
// on 2026-12-06), says why in the person's language and offers Restart adb
// server… instead of Reconnect; the sidebar's status line says it too. The
// restart asks first, saying that every phone and program on the server
// disconnects, and nothing restarts until the person confirms; then a
// notice says the phone is coming back, and it is. One that fails says why.
func TestServerCutOffPage(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			ta, id := cutOffApp(t)
			ta.sel = id
			tt := mg.NewTester(ta.view, 1280, 820)
			inLanguage(t, lang, tt)
			tt.Frame()
			mustHave(t, tt, locales.PhoneServerNoNetwork("Galaxy S25"), locales.PhoneServerRestart(),
				locales.GwStatusServerNoNetwork()) // the sidebar's status line
			if hasText(tt, locales.PhoneReconnect()) {
				t.Errorf("Reconnect for a phone the adb server cannot reach: %q", tt.Texts())
			}
			if !hasText(tt, locales.PhoneCheckup()) {
				t.Errorf("no Checkup: %q", tt.Texts())
			}

			// Asked, and cancelled: nothing restarts.
			if err := tt.Click(locales.PhoneServerRestart()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			mustHave(t, tt, locales.PhoneServerRestartTitle(), locales.PhoneServerRestartMessage())
			if err := tt.Click(locales.SettingsCancel()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if hasText(tt, locales.PhoneServerRestartTitle()) || len(ta.api.ServerRestarts()) != 0 {
				t.Fatalf("after Cancel: restarts %q, %q", ta.api.ServerRestarts(), tt.Texts())
			}

			// Asked, and confirmed.
			if err := tt.Click(locales.PhoneServerRestart()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(ta.api.ServerRestarts()) != 0 {
				t.Fatal("restarted before the person confirmed")
			}
			if err := tt.Click(locales.PhoneServerRestartConfirm()); err != nil {
				t.Fatal(err)
			}
			ta.waitFor(t, "the restart", func() bool { return len(ta.api.ServerRestarts()) == 1 && !ta.srv.restarting })
			if got := ta.api.ServerRestarts(); got[0] != id {
				t.Errorf("restarted for %q", got)
			}
			if want := locales.PhoneServerRestarted("Galaxy S25"); !slices.Contains(ta.toasts, want) {
				t.Errorf("toasts %q, want %q", ta.toasts, want)
			}
			ta.waitFor(t, "the Galaxy back", func() bool { d := ta.device(id); return d != nil && d.Info.State == driver.StateOnline })

			// One that fails says why.
			err := errors.New("adb kill-server: exit status 1")
			ta.api.SetServerRestartError(err)
			ta.api.CutOffServer(id)
			ta.waitFor(t, "cut off again", func() bool { d := ta.device(id); return d != nil && serverCutOff(*d) })
			ta.toasts = nil
			tt.Frame()
			if err := tt.Click(locales.PhoneServerRestart()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if err := tt.Click(locales.PhoneServerRestartConfirm()); err != nil {
				t.Fatal(err)
			}
			ta.waitFor(t, "the failed restart", func() bool { return len(ta.api.ServerRestarts()) == 2 && !ta.srv.restarting })
			if want := locales.PhoneServerRestartFailed(errText(err)); !slices.Equal(ta.toasts, []string{want}) {
				t.Errorf("toasts %q, want %q", ta.toasts, want)
			}
			tt.Frame()
			if d := ta.device(id); d == nil || !serverCutOff(*d) || !hasText(tt, locales.PhoneServerRestart()) {
				t.Errorf("after a failed restart: %+v, %q", d, tt.Texts())
			}
		})
	}
}

// TestServerCutOffCheckup: while the adb server cannot reach a phone on the
// network, the checkup's item for the computer offers Restart adb server…
// too, which asks first: in the checkup of the phone it cannot reach, and
// in that of a phone on a cable, which disconnects for a moment as well.
func TestServerCutOffCheckup(t *testing.T) {
	ta, id := cutOffApp(t)
	ta.sel = id
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if err := tt.Click(locales.PhoneCheckup()); err != nil {
		t.Fatal(err)
	}
	ta.frameUntil(t, tt, "the checkup", func() bool { r := ta.checkupOf(id); return r != nil && r.have })
	mustHave(t, tt, locales.CheckHostADBNoNetwork(), locales.PhoneServerRestart())
	if err := tt.Click(locales.PhoneServerRestart()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mustHave(t, tt, locales.PhoneServerRestartTitle(), locales.PhoneServerRestartMessage())
	if len(ta.api.ServerRestarts()) != 0 {
		t.Fatal("restarted before the person confirmed")
	}
	if err := tt.Click(locales.PhoneServerRestartConfirm()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the restart", func() bool { return len(ta.api.ServerRestarts()) == 1 && !ta.srv.restarting })

	// A phone on a cable, while the server cannot reach the Galaxy.
	ta.api.CutOffServer(id)
	ta.waitFor(t, "cut off again", func() bool { d := ta.device(id); return d != nil && serverCutOff(*d) })
	pixel := ta.device("pixel-9")
	if pixel == nil || pixel.Info.Connection != "usb" {
		t.Fatalf("the Pixel: %+v", pixel)
	}
	ta.openCheckup(*pixel)
	ta.frameUntil(t, tt, "the Pixel's checkup", func() bool { r := ta.checkupOf("pixel-9"); return r != nil && r.have })
	mustHave(t, tt, locales.CheckHostADBNoNetwork(), locales.PhoneServerRestart())
	if err := tt.Click(locales.PhoneServerRestart()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.PhoneServerRestartConfirm()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the Pixel's restart", func() bool { return len(ta.api.ServerRestarts()) == 2 && !ta.srv.restarting })
	if got := ta.api.ServerRestarts(); got[1] != "pixel-9" {
		t.Errorf("restarted for %q", got)
	}
}

// TestNoServerRestartWithoutGateway: without the gateway's restart (a
// client of a gateway that has none), the page of a phone the server cannot
// reach still says why, with Reconnect as for any offline phone.
func TestNoServerRestartWithoutGateway(t *testing.T) {
	ta, id := cutOffApp(t)
	ta.app.api = noServerRestart{ta.api}
	ta.sel = id
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	mustHave(t, tt, locales.PhoneServerNoNetwork("Galaxy S25"), locales.PhoneReconnect(), locales.PhoneCheckup())
	if hasText(tt, locales.PhoneServerRestart()) {
		t.Errorf("Restart adb server… without the gateway's restart: %q", tt.Texts())
	}
}

// noServerRestart is the fake without its restart of the adb server.
type noServerRestart struct{ *fakeapi.API }

func (noServerRestart) RestartServer() {} // not serverRestarter's

// pairCutOff is Add device › Android's QR step while the computer's adb
// server cannot reach the network, though Pinky can, as one another
// program started without Local Network access.
func pairCutOff(t *testing.T) *testApp {
	t.Helper()
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.api.CutOffServerNetwork()
	ta.page = pageAddPhone
	ta.add.reset(ta.app)
	ta.add.step = "qr"
	return ta
}

// restartAt clicks Restart adb server… under an error on Add device ›
// Android, cancels the question, then asks again and confirms. Nothing
// restarts until the person confirms; it waits for the n-th restart, for
// Android, to end.
func restartAt(t *testing.T, ta *testApp, tt *mg.Tester, n int) {
	t.Helper()
	if err := tt.Click(locales.PhoneServerRestart()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	mustHave(t, tt, locales.PhoneServerRestartTitle(), locales.PhoneServerRestartMessage())
	if err := tt.Click(locales.SettingsCancel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if hasText(tt, locales.PhoneServerRestartTitle()) || len(ta.api.ServerRestartsFor()) != n-1 {
		t.Fatalf("after Cancel: restarts %q, %q", ta.api.ServerRestartsFor(), tt.Texts())
	}
	if err := tt.Click(locales.PhoneServerRestart()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(ta.api.ServerRestartsFor()) != n-1 {
		t.Fatal("restarted before the person confirmed")
	}
	if err := tt.Click(locales.PhoneServerRestartConfirm()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the restart", func() bool { return len(ta.api.ServerRestartsFor()) == n && !ta.srv.restarting })
	if got := ta.api.ServerRestartsFor(); got[n-1] != driver.Android || len(ta.api.ServerRestarts()) != 0 {
		t.Errorf("restarted for %q, and for the phones %q", got, ta.api.ServerRestarts())
	}
}

// hasRestartButton reports whether the frame shows Restart adb server…,
// not only the error's words that mention it.
func hasRestartButton(tt *mg.Tester) bool {
	_, ok := tt.Find(locales.PhoneServerRestart())
	return ok
}

// restartAtFails restarts the adb server from under the error, whose words
// are words, with a restart that fails (the first): a notice says why, and
// the error and the button stay for another try.
func restartAtFails(t *testing.T, ta *testApp, tt *mg.Tester, words string) {
	t.Helper()
	err := errors.New("adb kill-server: exit status 1")
	ta.api.SetServerRestartError(err)
	ta.toasts = nil
	restartAt(t, ta, tt, 1)
	if want := locales.PhoneServerRestartFailed(errText(err)); !slices.Equal(ta.toasts, []string{want}) {
		t.Errorf("toasts %q, want %q", ta.toasts, want)
	}
	tt.Frame()
	if !hasText(tt, words) || !hasRestartButton(tt) {
		t.Errorf("after a failed restart: %q", tt.Texts())
	}
	ta.api.SetServerRestartError(nil)
}

// restartAtWorks restarts the adb server from under the error, whose words
// are words (the second restart): a notice says to try again, and the
// error and the button go at the next frame.
func restartAtWorks(t *testing.T, ta *testApp, tt *mg.Tester, words string) {
	t.Helper()
	ta.toasts = nil
	restartAt(t, ta, tt, 2)
	if want := locales.PairingServerRestarted(); !slices.Equal(ta.toasts, []string{want}) {
		t.Errorf("toasts %q, want %q", ta.toasts, want)
	}
	tt.Frame()
	if hasText(tt, words) || hasRestartButton(tt) {
		t.Errorf("the error stays after the restart: %q", tt.Texts())
	}
}

// pairedOverWiFi reports whether the phone that paired over Wi-Fi shows.
func pairedOverWiFi(ta *testApp) bool {
	d := ta.device(ta.sel)
	return ta.page == pagePhones && d != nil && d.Info.Name == "Pixel 8a" && d.Info.Connection == "wifi"
}

// TestPairQRServerNoNetwork: a QR pairing that fails because the computer's
// adb server cannot reach the network, though Pinky can, says so in the
// person's language and offers Restart adb server… under the error, as an
// offline phone's page does (TestServerCutOffPage). It asks first, and
// Cancel restarts nothing; a restart that fails says why and keeps the
// error and the button; one that works says to try again, and the step
// shows a new code, which pairs.
func TestPairQRServerNoNetwork(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			ta := pairCutOff(t)
			tt := mg.NewTester(ta.view, 1280, 820)
			inLanguage(t, lang, tt)
			st := &ta.add.pair
			ta.frameUntil(t, tt, "the QR code", func() bool { return st.code != nil && st.state == "waiting" })
			ta.api.ScanPairing()
			ta.frameUntil(t, tt, "the failure", func() bool { return st.state == "failed" })
			if st.err != locales.PairingErrNoNetwork() {
				t.Fatalf("error %q", st.err)
			}
			mustHave(t, tt, locales.PairingErrNoNetwork(), locales.AddPhoneTryAgain())
			if !hasRestartButton(tt) {
				t.Fatalf("no Restart adb server…: %q", tt.Texts())
			}

			restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
			if st.state != "failed" {
				t.Errorf("after a failed restart: %q", st.state)
			}
			old := st.text
			restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
			ta.frameUntil(t, tt, "a new QR code", func() bool { return st.code != nil && st.state == "waiting" })
			if st.text == old {
				t.Errorf("the same QR code %q", st.text)
			}
			ta.api.ScanPairing()
			ta.waitFor(t, "the paired phone", func() bool { return pairedOverWiFi(ta) })
		})
	}
}

// TestPairCodeServerNoNetwork: pairing with a code says so too when the adb
// server cannot reach the network, with Restart adb server… under the
// error; once it restarted, the error goes, what was typed stays, and Pair
// pairs the phone.
func TestPairCodeServerNoNetwork(t *testing.T) {
	ta := pairCutOff(t)
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if err := tt.Click(locales.PairingUseCode()); err != nil {
		t.Fatal(err)
	}
	ta.sync()
	st := &ta.add.pair
	st.addr, st.pin = "192.168.1.20:37123", "123456"
	tt.Frame()
	if err := tt.Click(locales.PairingPair()); err != nil {
		t.Fatal(err)
	}
	ta.frameUntil(t, tt, "the error", func() bool { return !st.formBusy && st.formErr != "" })
	if st.formErr != locales.PairingErrNoNetwork() {
		t.Fatalf("error %q", st.formErr)
	}
	if !hasText(tt, locales.PairingErrNoNetwork()) || !hasRestartButton(tt) {
		t.Fatalf("no error with Restart adb server…: %q", tt.Texts())
	}

	restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
	restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
	if st.formErr != "" || !st.form || st.addr != "192.168.1.20:37123" || st.pin != "123456" {
		t.Errorf("after the restart: error %q, form %v, address %q, code %q", st.formErr, st.form, st.addr, st.pin)
	}
	if err := tt.Click(locales.PairingPair()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the paired phone", func() bool { return pairedOverWiFi(ta) })
}

// TestPairConnectServerNoNetwork: so does connecting, after pairing with a
// code, at the address Wireless debugging shows; once the adb server
// restarted, Connect connects the phone.
func TestPairConnectServerNoNetwork(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.page = pageAddPhone
	ta.add.reset(ta.app)
	ta.add.step = "qr"
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if err := tt.Click(locales.PairingUseCode()); err != nil {
		t.Fatal(err)
	}
	ta.sync()
	st := &ta.add.pair
	st.addr, st.pin = "192.168.1.20:2", "123456" // pairs, but does not show up on the network
	tt.Frame()
	if err := tt.Click(locales.PairingPair()); err != nil {
		t.Fatal(err)
	}
	ta.frameUntil(t, tt, "the connect step", func() bool { return st.connect && !st.formBusy })
	ta.api.CutOffServerNetwork()
	st.connAddr = "192.168.1.20:41234"
	tt.Frame()
	if err := tt.Click(locales.PairingConnect()); err != nil {
		t.Fatal(err)
	}
	ta.frameUntil(t, tt, "the error", func() bool { return !st.formBusy && st.formErr != "" })
	if st.formErr != locales.PairingErrNoNetwork() {
		t.Fatalf("error %q", st.formErr)
	}
	if !hasText(tt, locales.PairingErrNoNetwork()) || !hasRestartButton(tt) {
		t.Fatalf("no error with Restart adb server…: %q", tt.Texts())
	}

	restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
	restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
	if st.formErr != "" || !st.connect || st.connAddr != "192.168.1.20:41234" {
		t.Errorf("after the restart: error %q, connect step %v, address %q", st.formErr, st.connect, st.connAddr)
	}
	if err := tt.Click(locales.PairingConnect()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the connected phone", func() bool { return pairedOverWiFi(ta) })
}

// TestAddressServerNoNetwork: so does Connect by IP address, where nothing
// pairs (GitHub DIYgod/pinky#296); once the adb server restarted, the error
// goes, the address stays, and Connect connects the phone.
func TestAddressServerNoNetwork(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.OnePhone, Speed: 50, PairDelay: -1})
	ta.sync()
	ta.page = pageAddPhone
	ta.add.reset(ta.app)
	ta.add.step = "android"
	// Tall enough for the steps of every system, so the link is in view.
	tt := mg.NewTester(ta.view, 1280, 1700)
	tt.Frame()
	if err := tt.Click(locales.AddAndroidAddress()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.add.step != "address" {
		t.Fatalf("step %q: %q", ta.add.step, tt.Texts())
	}
	ta.api.CutOffServerNetwork()
	st := &ta.add.pair
	st.connAddr = "192.168.1.20"
	tt.Frame()
	if err := tt.Click(locales.PairingConnect()); err != nil {
		t.Fatal(err)
	}
	ta.frameUntil(t, tt, "the error", func() bool { return !st.formBusy && st.formErr != "" })
	if st.formErr != locales.PairingErrNoNetwork() {
		t.Fatalf("error %q", st.formErr)
	}
	if !hasText(tt, locales.PairingErrNoNetwork()) || !hasRestartButton(tt) {
		t.Fatalf("no error with Restart adb server…: %q", tt.Texts())
	}

	restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
	restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
	if st.formErr != "" || ta.add.step != "address" || st.connAddr != "192.168.1.20" {
		t.Errorf("after the restart: error %q, step %q, address %q", st.formErr, ta.add.step, st.connAddr)
	}
	if err := tt.Click(locales.PairingConnect()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the connected phone", func() bool { return pairedOverWiFi(ta) })
}

// TestTailnetServerNoNetwork: connecting to a phone through Tailscale says
// so too when the adb server cannot reach the network, in the person's
// language, with Restart adb server… under the error; once the server
// restarted, the error goes, and Connect gets through to the phone, whose
// adb then says it does not listen yet, and connects at the port Wireless
// debugging shows.
func TestTailnetServerNoNetwork(t *testing.T) {
	const addr = "100.101.2.2"
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			ta := pairCutOff(t)
			ta.add.step = "tailnet"
			tt := mg.NewTester(ta.view, 1280, 1000)
			inLanguage(t, lang, tt)
			s := &ta.tn
			ta.frameUntil(t, tt, "the tailnet", func() bool { return s.have })
			if err := tt.Click(locales.TailnetConnect()); err != nil {
				t.Fatal(err)
			}
			ta.frameUntil(t, tt, "the error", func() bool { return !s.connecting[addr] && s.connErr[addr] != "" })
			if !s.noNet[addr] || s.refused[addr] || s.connErr[addr] != locales.PairingErrNoNetwork() {
				t.Fatalf("no network %v, refused %v, error %q", s.noNet[addr], s.refused[addr], s.connErr[addr])
			}
			if !hasText(tt, locales.PairingErrNoNetwork()) || !hasRestartButton(tt) {
				t.Fatalf("no error with Restart adb server…: %q", tt.Texts())
			}

			restartAtFails(t, ta, tt, locales.PairingErrNoNetwork())
			restartAtWorks(t, ta, tt, locales.PairingErrNoNetwork())
			if s.connErr[addr] != "" || s.noNet[addr] {
				t.Errorf("after the restart: error %q, no network %v", s.connErr[addr], s.noNet[addr])
			}
			if err := tt.Click(locales.TailnetConnect()); err != nil {
				t.Fatal(err)
			}
			ta.frameUntil(t, tt, "the phone's answer", func() bool { return !s.connecting[addr] && s.connErr[addr] != "" })
			if !s.refused[addr] {
				t.Fatalf("Connect after the restart: %q", s.connErr[addr])
			}
			s.port[addr] = "37123"
			tt.Frame()
			if err := tt.Click(locales.TailnetConnectPort()); err != nil {
				t.Fatal(err)
			}
			ta.waitFor(t, "the phone", func() bool { return ta.page == pagePhones && strings.HasPrefix(ta.sel, "pixel-8a-tailnet-") })
		})
	}
}

// addAndroidCutOff is Add device › Android's main step while the computer's
// adb server cannot reach the Galaxy on the network, though Pinky can: the
// gateway's host check says so (adb_no_network), as the Android driver's
// does once it met such a phone.
func addAndroidCutOff(t *testing.T) *testApp {
	t.Helper()
	ta, _ := cutOffApp(t)
	ta.page = pageAddPhone
	ta.add.reset(ta.app)
	ta.add.step = "android"
	return ta
}

// TestAddAndroidServerNoNetwork: while the computer's adb server cannot
// reach phones on the network, though Pinky can, Add device › Android's
// main step says so in the person's language, with Restart adb server…
// under it. It asks first, and Cancel restarts nothing; a restart that
// fails says why and keeps the problem and the button; one that works
// says to try again, and the problem goes at once, without waiting for
// the step's next look at the computer, which it takes at once too.
func TestAddAndroidServerNoNetwork(t *testing.T) {
	for _, lang := range testLanguages() {
		t.Run(lang, func(t *testing.T) {
			ta := addAndroidCutOff(t)
			tt := mg.NewTester(ta.view, 1280, 1000)
			inLanguage(t, lang, tt)
			ta.frameUntil(t, tt, "the problem", func() bool { return ta.droid.host.Missing == "adb_no_network" })
			words := locales.CheckHostADBNoNetwork()
			if !hasText(tt, words) || !hasRestartButton(tt) {
				t.Fatalf("no problem with Restart adb server…: %q", tt.Texts())
			}

			restartAtFails(t, ta, tt, words)
			// As if the step had just looked at the computer: only the
			// restart has it look again within 2 s.
			ta.waitFor(t, "the step's look at the computer", func() bool { return !ta.droid.hostBusy })
			ta.droid.hostAt = time.Now().Add(time.Hour)
			restartAtWorks(t, ta, tt, words)
			if !ta.droid.hostBusy {
				t.Error("the step did not look at the computer again after the restart")
			}
			ta.frameUntil(t, tt, "the step's next look", func() bool { return !ta.droid.hostBusy })
			if hasText(tt, words) || hasRestartButton(tt) {
				t.Errorf("the problem came back after the restart: %q", tt.Texts())
			}
		})
	}
}

// lateHost is the fake with a host check that answers what the test sends,
// when it sends it, as a gateway slow to answer.
type lateHost struct {
	*fakeapi.API
	answers chan map[driver.Platform]driver.HostCheck
}

func (h lateHost) HostChecks() map[driver.Platform]driver.HostCheck { return <-h.answers }

// answer answers the host check that Add device › Android asked for.
func (h lateHost) answer(t *testing.T, m map[driver.Platform]driver.HostCheck) {
	t.Helper()
	select {
	case h.answers <- m:
	case <-time.After(10 * time.Second):
		t.Fatal("Add device › Android did not ask the host check")
	}
}

// TestAddAndroidLateHostAnswer: an answer of the host check that Add device
// › Android's main step asked for before the adb server restarted, and
// that comes after the restart, does not bring the problem back: the step
// asks again.
func TestAddAndroidLateHostAnswer(t *testing.T) {
	ta := newTestAppWith(t, fakeapi.Options{Scenario: fakeapi.NoPhones, Speed: 50, HoldSetup: true})
	h := lateHost{ta.api, make(chan map[driver.Platform]driver.HostCheck)}
	t.Cleanup(func() { close(h.answers) }) // a look still under way ends
	ta.app.api = h
	ta.sync()
	ta.page = pageAddPhone
	ta.add.reset(ta.app)
	ta.add.step = "android"
	tt := mg.NewTester(ta.view, 1280, 1000)
	cutOff := map[driver.Platform]driver.HostCheck{driver.Android: {Missing: "adb_no_network", Detail: "no route to 192.168.1.42:41000"}}
	tt.Frame()
	h.answer(t, cutOff)
	ta.frameUntil(t, tt, "the problem", func() bool { return hasRestartButton(tt) })

	// The step asks again, and the server restarts before the answer comes.
	ta.droid.hostAt = time.Time{}
	tt.Frame()
	restartAt(t, ta, tt, 1)
	tt.Frame()
	words := locales.CheckHostADBNoNetwork()
	if hasText(tt, words) {
		t.Fatalf("the problem stays after the restart: %q", tt.Texts())
	}
	h.answer(t, cutOff) // asked for before the restart
	ta.waitFor(t, "the late answer", func() bool { return !ta.droid.hostBusy })
	tt.Frame()
	if hasText(tt, words) || hasRestartButton(tt) {
		t.Fatalf("the late answer brought the problem back: %q", tt.Texts())
	}

	// That frame asked again: the server reaches the network now.
	h.answer(t, map[driver.Platform]driver.HostCheck{})
	ta.frameUntil(t, tt, "the next answer", func() bool { return !ta.droid.hostBusy && !ta.droid.hostAt.IsZero() })
	if hasText(tt, words) || hasRestartButton(tt) {
		t.Errorf("after the next answer: %q", tt.Texts())
	}
}

// TestNoRestartAtWithoutGateway: without the gateway's restart where there
// is no phone yet (a client of a gateway that has none), a QR pairing and a
// connection through Tailscale that failed so still say why, and so does
// the main step's problem with the computer, without Restart adb server….
func TestNoRestartAtWithoutGateway(t *testing.T) {
	ta := pairCutOff(t)
	ta.app.api = noPlatformRestart{ta.api}
	tt := mg.NewTester(ta.view, 1280, 1000)
	st := &ta.add.pair
	ta.frameUntil(t, tt, "the QR code", func() bool { return st.code != nil && st.state == "waiting" })
	ta.api.ScanPairing()
	ta.frameUntil(t, tt, "the failure", func() bool { return st.state == "failed" })
	mustHave(t, tt, locales.PairingErrNoNetwork(), locales.AddPhoneTryAgain())
	if hasRestartButton(tt) {
		t.Errorf("Restart adb server… under the QR code's error: %q", tt.Texts())
	}

	const addr = "100.101.2.2"
	ta.add.step = "tailnet"
	ta.frameUntil(t, tt, "the tailnet", func() bool { return ta.tn.have })
	if err := tt.Click(locales.TailnetConnect()); err != nil {
		t.Fatal(err)
	}
	ta.frameUntil(t, tt, "the error", func() bool { return !ta.tn.connecting[addr] && ta.tn.connErr[addr] != "" })
	mustHave(t, tt, locales.PairingErrNoNetwork())
	if hasRestartButton(tt) {
		t.Errorf("Restart adb server… under Tailscale's error: %q", tt.Texts())
	}

	// The main step, while the server cannot reach the Pixel on the network.
	ta.api.CutOffServer("pixel-9")
	ta.add.step = "android"
	ta.frameUntil(t, tt, "the main step's problem", func() bool { return ta.droid.host.Missing == "adb_no_network" })
	mustHave(t, tt, locales.CheckHostADBNoNetwork())
	if hasRestartButton(tt) {
		t.Errorf("Restart adb server… under the main step's problem: %q", tt.Texts())
	}
}

// noPlatformRestart is the fake without its restart of the adb server
// where there is no phone yet.
type noPlatformRestart struct{ *fakeapi.API }

func (noPlatformRestart) RestartServerFor() {} // not platformServerRestarter's
