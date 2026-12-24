package ui

import (
	"strings"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
)

// addWDA is the Add phone step for an iPhone reached through a WebDriverAgent
// HTTP server on another machine. WDA's port (8100) and its MJPEG screen port
// (9100) are forwarded there; Pinky drives it as a plain HTTP client.
func (a *app) addWDA(c *mg.Context) {
	p := pal(c)
	st := &a.add.pair
	heading(c, locales.AddWDAConnectTitle(), locales.AddWDAConnectDetail())
	mg.Column(c).Gap(12).Children(func() {
		var base, mjpeg mg.Element
		mg.Column(c).Gap(6).Children(func() {
			mg.Text(c, locales.AddWDAFieldBase()).FontSize(fsSmall).FontWeight(fwSemibold)
			base = mg.TextInput(c.Key("wda-base"), &st.wdaBase).
				Placeholder("http://192.168.2.101:8100").
				Label(locales.AddWDAFieldBase()).AutoFocus()
		})
		mg.Column(c).Gap(6).Children(func() {
			mg.Text(c, locales.AddWDAFieldMJPEG()).FontSize(fsSmall).FontWeight(fwSemibold)
			mjpeg = mg.TextInput(c.Key("wda-mjpeg"), &st.wdaMJPEG).
				Placeholder("http://192.168.2.101:9100").
				Label(locales.AddWDAFieldMJPEG())
		})
		mg.Row(c).Gap(10).AlignItems(mg.Center).Children(func() {
			connect := button(c, locales.AddWDAConnect(), btnOpt{kind: btnPrimary}).
				Disabled(st.formBusy || strings.TrimSpace(st.wdaBase) == "" || strings.TrimSpace(st.wdaMJPEG) == "")
			if (connect.Clicked() || mjpeg.Submitted() || base.Submitted()) && !st.formBusy &&
				strings.TrimSpace(st.wdaBase) != "" && strings.TrimSpace(st.wdaMJPEG) != "" {
				a.connectWDA()
			}
			if st.formBusy {
				spinner(c)
				mg.Text(c, locales.AddWDAConnectBusy()).FontSize(fsSmall).TextColor(p.ink2)
			}
		})
		if st.formErr != "" {
			mg.Text(c, st.formErr).FontSize(fsBody).TextColor(p.red).Role(mg.RoleStatus)
		}
		mg.Text(c, locales.AddWDANote()).FontSize(fsSmall).LineHeight(1.4).TextColor(p.ink2)
	})
}
