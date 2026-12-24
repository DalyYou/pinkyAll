package ui

import (
	"testing"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
)

func dev(name string, p driver.Platform) gateway.DeviceView {
	return gateway.DeviceView{Info: driver.Info{ID: name, Name: name, Platform: p}}
}

// TestPhoneGroups: devices are grouped Android, iOS (iPhone and iPad
// together), Windows, with empty groups omitted and the order within each
// group kept.
func TestPhoneGroups(t *testing.T) {
	devs := []gateway.DeviceView{
		dev("Surface", driver.Windows),
		dev("iPhone 17", driver.IOS),
		dev("Pixel 9", driver.Android),
		dev("iPad Pro", driver.IOS),
		dev("Galaxy S25", driver.Android),
		dev("DESKTOP-1", driver.Windows),
	}
	groups := deviceGroups(devs)
	if len(groups) != 3 {
		t.Fatalf("%d groups, want 3", len(groups))
	}
	want := []struct {
		title string
		names []string
	}{
		{locales.GroupAndroid(), []string{"Pixel 9", "Galaxy S25"}},
		{locales.GroupIOS(), []string{"iPhone 17", "iPad Pro"}},
		{locales.GroupWindows(), []string{"Surface", "DESKTOP-1"}},
	}
	for i, w := range want {
		g := groups[i]
		if g.title != w.title {
			t.Errorf("group %d title %q, want %q", i, g.title, w.title)
		}
		if len(g.devs) != len(w.names) {
			t.Errorf("group %d has %d devices, want %d", i, len(g.devs), len(w.names))
			continue
		}
		for j, n := range w.names {
			if g.devs[j].Info.Name != n {
				t.Errorf("group %d[%d] = %q, want %q", i, j, g.devs[j].Info.Name, n)
			}
		}
	}

	// Empty groups are omitted, and one platform still shows its heading.
	only := deviceGroups([]gateway.DeviceView{dev("iPad", driver.IOS)})
	if len(only) != 1 || only[0].title != locales.GroupIOS() {
		t.Fatalf("one platform: %v", only)
	}
	if len(deviceGroups(nil)) != 0 {
		t.Fatal("no devices: want no groups")
	}
}
