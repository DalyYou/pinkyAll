package ui

import (
	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
)

// resolutionMenu is the Stream resolution row of the ⋯ menu under the mirror,
// for a remote Windows PC whose screen comes over WebRTC. It offers the same
// output-size presets as the reference web viewer and sends the chosen one to
// screen_agent.py over its control DataChannel.
func (a *app) resolutionMenu(c *mg.Context, d gateway.DeviceView) {
	if !d.Features.Resolution {
		return
	}
	sr, ok := a.api.(streamResolutionSetter)
	if !ok {
		return
	}
	p := pal(c)
	id := d.Info.ID
	cur := sr.StreamResolution(id)
	if cur == "" {
		cur = "native"
	}
	labels := streamResolutionLabels()
	choice := cur
	for i, preset := range driver.StreamResolutionPresets {
		if preset == cur && i < len(labels) {
			choice = labels[i]
		}
	}
	mg.Column(c.Key("res-menu-"+id)).Gap(sp2).Padding(sp2, 10).Children(func() {
		menuText(c, icMonitor, locales.PhoneStreamResolution(), locales.PhoneStreamResolutionDesc(), p.ink)
		mg.Row(c).Margin(0, 0, 0, menuIndent).Children(func() {
			if mg.Select(c.Key("res-"+id), &choice, labels).Label(locales.PhoneStreamResolution()).Changed() {
				for i, label := range labels {
					if label == choice && i < len(driver.StreamResolutionPresets) {
						preset := driver.StreamResolutionPresets[i]
						a.call(id, locales.PhoneStreamResolutionCall(), func() error {
							return sr.SetStreamResolution(id, preset)
						})
						break
					}
				}
			}
		})
	})
}

func streamResolutionLabels() []string {
	labels := make([]string, len(driver.StreamResolutionPresets))
	labels[0] = locales.PhoneStreamResolutionNative()
	copy(labels[1:], driver.StreamResolutionPresets[1:])
	return labels
}
