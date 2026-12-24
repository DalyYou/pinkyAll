package ios

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"howett.net/plist"
)

// Virtual iPhones that vphone 3.x runs. Its guests run on vphone-hv, whose
// emulated USB never reaches the Mac's kernel, so Apple's usbmuxd does not
// list them: each running machine serves a usbmuxd of its own on
// vphone-usbmuxd.sock in its folder. vphone 2.x, on Virtualization.framework,
// put its guests on Apple's usbmuxd, and Pinky finds those as it finds a
// phone on a cable; they need nothing here.
//
// List looks for those sockets in vphone's machine libraries (vphoneRoots)
// each time. When it finds one, the provider runs its usbmuxd of its own
// (netmux.go) in front of Apple's, even without a Personal Hotspot, and
// hands it the sockets: the usbmuxd adds the iPhones on them to Apple's
// list and carries their connections, so real iPhones, vphone 2.x guests
// and vphone 3.x guests are all listed at once (netmux/machine.go). A
// machine's usbmuxd never asks its iPhone to trust this computer, so Pinky
// does, as on Windows (askTrust), and Apple's usbmuxd keeps the record. A
// guest that vphone connects to the Mac over USB/IP moves to Apple's usbmuxd
// and stays the same phone in Pinky, with the same record.

// vphoneSocket is the name of a running machine's usbmuxd socket in its
// folder.
const vphoneSocket = "vphone-usbmuxd.sock"

// vphoneRoots returns the folders vphone keeps machines in: the one
// VPHONE_LIBRARY_ROOT names, the default ~/.vphone/machines, and the one
// vphone-launchpad uses (its preferences' VPhoneLaunchpadLastLibraryRoot).
func vphoneRoots() []string {
	var roots []string
	if r := os.Getenv("VPHONE_LIBRARY_ROOT"); r != "" {
		roots = append(roots, r)
	}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, ".vphone", "machines"))
		if r := launchpadRoot(filepath.Join(home, "Library", "Preferences", "com.vphone.launchpad.plist")); r != "" {
			roots = append(roots, r)
		}
	}
	out := roots[:0]
	for _, r := range roots {
		r = filepath.Clean(r)
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out
}

// launchpadRoot reads the machine library vphone-launchpad last used from
// its preferences at path; "" when there is none.
func launchpadRoot(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var prefs struct {
		Root string `plist:"VPhoneLaunchpadLastLibraryRoot"`
	}
	if _, err := plist.Unmarshal(data, &prefs); err != nil {
		return ""
	}
	return prefs.Root
}

// vphoneSockets returns the usbmuxd sockets of the machines in roots:
// those of running machines, and those that stopped machines may have
// left, which the usbmuxd of its own skips when they refuse.
func vphoneSockets(roots []string) []string {
	var out []string
	for _, root := range roots {
		matches, _ := filepath.Glob(filepath.Join(root, "*", vphoneSocket))
		for _, m := range matches {
			if fi, err := os.Lstat(m); err == nil && fi.Mode().Type() == fs.ModeSocket && !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
	}
	sort.Strings(out)
	return out
}

// vphoneMux finds vphone 3.x machines and hands their usbmuxd sockets to
// the usbmuxd of its own, which it starts the first time it finds one. On
// macOS only, where vphone runs, and only for the app's provider (WiFiMux),
// which may point go-ios at a usbmuxd of its own.
func (p *Provider) vphoneMux() {
	if !p.WiFiMux {
		return
	}
	m := &p.nmux
	find := m.vphoneFn
	if find == nil {
		if runtime.GOOS != "darwin" || m.dir != "" {
			return // a test's usbmuxd (dir) looks at no real machine
		}
		find = func() []string { return vphoneSockets(vphoneRoots()) }
	}
	sockets := find()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(sockets) == 0 && m.mux == nil {
		return
	}
	if m.mux == nil && !m.skipped {
		p.startMuxLocked()
	}
	if m.mux == nil {
		if !m.vphoneSkipped {
			m.vphoneSkipped = true
			p.logger().Warn("iphone: found vphone virtual iPhones, which have a usbmuxd of their own, but Pinky runs no usbmuxd of its own to add them", "sockets", sockets)
		}
		return
	}
	if !slices.Equal(sockets, m.mux.Machines()) {
		if len(sockets) > 0 {
			p.logger().Info("iphone: adding the virtual iPhones of vphone machines, which have a usbmuxd of their own", "sockets", sockets)
		}
		m.mux.SetMachines(sockets)
	}
}

// vresearchChip is the ChipID of Apple's Virtual Research platform, which
// vphone's guests run on.
const vresearchChip = 0xfe01

// vphoneUDID reports whether a UDID is a virtual iPhone's: it begins with
// the chip's id, and theirs is the Virtual Research platform's
// (vresearchChip).
func vphoneUDID(udid string) bool {
	return strings.HasPrefix(udid, fmt.Sprintf("%08X-", vresearchChip))
}

// onVphone reports whether the phone is on a vphone machine's usbmuxd of
// its own, as of the last list: that usbmuxd never asks the phone to trust
// this computer.
func (p *Provider) onVphone(udid string) bool {
	m := &p.nmux
	m.mu.Lock()
	mux := m.mux
	m.mu.Unlock()
	return mux != nil && mux.OnMachine(udid)
}
