package ui

import (
	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
)

// deviceGroup is one section of a grouped device list, in the fixed order
// Android, iOS, Windows. Virtual devices follow their platform.
type deviceGroup struct {
	name  string
	title string
	devs  []gateway.DeviceView
}

// platformGroup is a device's group index: Android=0, iOS=1, Windows=2.
func platformGroup(p driver.Platform) int {
	switch p {
	case driver.IOS:
		return 1
	case driver.Windows:
		return 2
	}
	return 0
}

var groupTitles = []func() string{
	locales.GroupAndroid,
	locales.GroupIOS,
	locales.GroupWindows,
}

var groupNames = []string{"android", "ios", "windows"}

// deviceGroups splits devs into Android, iOS and Windows sections, preserving
// the order within each section and omitting empty groups.
func deviceGroups(devs []gateway.DeviceView) []deviceGroup {
	buckets := [3][]gateway.DeviceView{}
	for _, d := range devs {
		i := platformGroup(d.Info.Platform)
		buckets[i] = append(buckets[i], d)
	}
	var out []deviceGroup
	for i, b := range buckets {
		if len(b) == 0 {
			continue
		}
		out = append(out, deviceGroup{name: groupNames[i], title: groupTitles[i](), devs: b})
	}
	return out
}
