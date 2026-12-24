package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
)

// addWindows is the Add phone step for a remote Windows PC. server.py on the
// PC (default port 5000) answers TCP JSON-lines commands that run winapp ui.
// For the screen, signaling_server.py + screen_agent.py provide WebRTC VP8
// video and a DataChannel for pointer/keyboard input; the MJPEG URL on
// screen_agent.py is an optional fallback. Pinky is a plain client on the LAN.
func (a *app) addWindows(c *mg.Context) {
	p := pal(c)
	st := &a.add.pair
	heading(c, locales.AddWindowsConnectTitle(), locales.AddWindowsConnectDetail())
	mg.Column(c).Gap(12).Children(func() {
		var control, token, mjpeg, signal, signalToken mg.Element
		mg.Column(c).Gap(6).Children(func() {
			mg.Text(c, locales.AddWindowsFieldControl()).FontSize(fsSmall).FontWeight(fwSemibold)
			control = mg.TextInput(c.Key("win-control"), &st.winControl).
				Placeholder("192.168.2.101:5000").
				Label(locales.AddWindowsFieldControl()).AutoFocus()
		})
		mg.Column(c).Gap(6).Children(func() {
			mg.Text(c, locales.AddWindowsFieldToken()).FontSize(fsSmall).FontWeight(fwSemibold)
			token = mg.TextInput(c.Key("win-token"), &st.winToken).
				Label(locales.AddWindowsFieldToken())
		})
		mg.Column(c).Gap(6).Children(func() {
			mg.Text(c, locales.AddWindowsFieldSignal()).FontSize(fsSmall).FontWeight(fwSemibold)
			signal = mg.TextInput(c.Key("win-signal"), &st.winSignal).
				Placeholder("http://192.168.2.101:8080").
				Label(locales.AddWindowsFieldSignal())
		})
		mg.Column(c).Gap(6).Children(func() {
			mg.Text(c, locales.AddWindowsFieldSignalToken()).FontSize(fsSmall).FontWeight(fwSemibold)
			signalToken = mg.TextInput(c.Key("win-signal-token"), &st.winSignalToken).
				Label(locales.AddWindowsFieldSignalToken())
		})
		mg.Column(c).Gap(6).Children(func() {
			mg.Text(c, locales.AddWindowsFieldMJPEG()).FontSize(fsSmall).FontWeight(fwSemibold)
			mjpeg = mg.TextInput(c.Key("win-mjpeg"), &st.winMJPEG).
				Placeholder("http://192.168.2.101:9100").
				Label(locales.AddWindowsFieldMJPEG())
		})
		ready := strings.TrimSpace(st.winControl) != "" && strings.TrimSpace(st.winToken) != "" &&
			(strings.TrimSpace(st.winSignal) != "" || strings.TrimSpace(st.winMJPEG) != "")
		mg.Row(c).Gap(10).AlignItems(mg.Center).Children(func() {
			connect := button(c, locales.AddWindowsConnect(), btnOpt{kind: btnPrimary}).
				Disabled(st.formBusy || !ready)
			if (connect.Clicked() || control.Submitted() || token.Submitted() ||
				signal.Submitted() || signalToken.Submitted() || mjpeg.Submitted()) && !st.formBusy && ready {
				a.connectWin()
			}
			if st.formBusy {
				spinner(c)
				mg.Text(c, locales.AddWindowsConnectBusy()).FontSize(fsSmall).TextColor(p.ink2)
			}
		})
		if st.formErr != "" {
			mg.Text(c, st.formErr).FontSize(fsBody).TextColor(p.red).Role(mg.RoleStatus)
		}
		mg.Text(c, locales.AddWindowsNote()).FontSize(fsSmall).LineHeight(1.4).TextColor(p.ink2)
	})
}
