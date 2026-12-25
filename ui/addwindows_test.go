package ui

import (
	"strings"
	"testing"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// TestAddWindows walks the Add device steps for a remote Windows PC, checks
// that the fake gateway adds it as a Windows device, and that the client
// gives it a desktop bezel and a Windows label rather than a phone shell.
func TestAddWindows(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.sync()
	ta.page = pageAddPhone
	ta.add.reset(ta.app)
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if err := tt.Click(locales.AddPhoneChooseWindows()); err != nil {
		t.Fatal(err)
	}
	if ta.add.step != "windows" {
		t.Fatalf("step = %q, want windows", ta.add.step)
	}
	st := &ta.add.pair
	st.winControl, st.winToken, st.winMJPEG = "192.168.2.101:5000", "secret", "http://192.168.2.101:9100"
	st.winSignal, st.winSignalToken = "http://192.168.2.101:8080", ""
	tt.Frame()
	if err := tt.Click(locales.AddWindowsConnect()); err != nil {
		t.Fatal(err)
	}
	ta.waitFor(t, "the Windows PC", func() bool { return ta.device("192.168.2.101:5000") != nil })
	d := *ta.device("192.168.2.101:5000")
	if d.Info.Platform != driver.Windows || d.Info.Connection != "remote" {
		t.Errorf("platform/connection = %q/%q", d.Info.Platform, d.Info.Connection)
	}
	if bezelOf(d) != bezelDesktop {
		t.Errorf("bezel = %v, want desktop", bezelOf(d))
	}
	if r, inner := bezelRadius(bezelDesktop, 600, 340, 9); r != 0 || inner != 0 {
		t.Errorf("desktop bezel radius = %v/%v, want 0/0", r, inner)
	}
	if got := connectionLine(d); !strings.Contains(got, "Windows") || strings.Contains(got, "WDA") {
		t.Errorf("connectionLine = %q", got)
	}
	if got := osLine(d); !strings.Contains(got, "Windows") {
		t.Errorf("osLine = %q", got)
	}
	if ta.add.step != "" || st.winControl != "" || st.winToken != "" || st.winMJPEG != "" || st.winSignal != "" || st.winSignalToken != "" {
		t.Errorf("add state not reset: step %q, fields %q/%q/%q/%q/%q", ta.add.step,
			st.winControl, st.winToken, st.winMJPEG, st.winSignal, st.winSignalToken)
	}
}

// TestAddChooseCards checks that the four ways to add a device are all cards
// with their own titles and descriptions, and that the two extra cards enter
// the WDA and Windows steps.
func TestAddChooseCards(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.sync()
	ta.page = pageAddPhone
	ta.add.reset(ta.app)
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	// All four card titles and descriptions are visible on the choose page.
	for _, txt := range []string{
		"Android", locales.AddPhoneChooseAndroid(),
		"iPhone / iPad", locales.AddPhoneChooseIPhone(),
		locales.AddPhoneChooseWDA(), locales.AddPhoneChooseWDADesc(),
		locales.AddPhoneChooseWindows(), locales.AddPhoneChooseWindowsDesc(),
	} {
		if !tt.HasText(txt) {
			t.Fatalf("choose page does not show %q; texts: %v", txt, tt.Texts())
		}
	}
	if err := tt.Click(locales.AddPhoneChooseWDA()); err != nil {
		t.Fatal(err)
	}
	if ta.add.step != "wda" {
		t.Fatalf("step = %q, want wda", ta.add.step)
	}
}

// TestAddWindowsInvalid checks that a bad control address is reported on the
// form and keeps the fields for the person to fix.
func TestAddWindowsInvalid(t *testing.T) {
	ta := newTestApp(t, fakeapi.NoPhones)
	ta.sync()
	ta.page = pageAddPhone
	ta.add.reset(ta.app)
	ta.add.step = "windows"
	st := &ta.add.pair
	st.winControl, st.winToken, st.winMJPEG = "192.168.2.101:1", "secret", "http://192.168.2.101:9100"
	tt := mg.NewTester(ta.view, 1280, 820)
	tt.Frame()
	if err := tt.Click(locales.AddWindowsConnect()); err != nil {
		t.Fatal(err)
	}
	ta.frameUntil(t, tt, "the error", func() bool { return !st.formBusy && st.formErr != "" })
	if st.formErr != locales.AddWindowsInvalid() {
		t.Errorf("error = %q", st.formErr)
	}
	if st.winControl != "192.168.2.101:1" {
		t.Errorf("the control address was cleared")
	}
}
