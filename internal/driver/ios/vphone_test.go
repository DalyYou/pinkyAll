//go:build !windows

package ios

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"

	goios "github.com/danielpaulus/go-ios/ios"
	"howett.net/plist"
)

// TestVphoneSockets finds the usbmuxd sockets of the machines in vphone's
// libraries, and only sockets.
func TestVphoneSockets(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "pinkyvp") // short: socket paths are limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	for _, d := range []string{"duo", "old", "plain"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	l, err := net.Listen("unix", filepath.Join(root, "duo", vphoneSocket))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	os.WriteFile(filepath.Join(root, "plain", vphoneSocket), nil, 0o644) // not a socket
	got := vphoneSockets([]string{root, filepath.Join(root, "missing"), root})
	if want := []string{filepath.Join(root, "duo", vphoneSocket)}; !slices.Equal(got, want) {
		t.Errorf("sockets = %v, want %v", got, want)
	}

	prefs := filepath.Join(t.TempDir(), "com.vphone.launchpad.plist")
	data, _ := plist.Marshal(map[string]any{"VPhoneLaunchpadLastLibraryRoot": "/Volumes/vphone/machines", "VPhoneLaunchpadShowsInMenuBar": true}, plist.BinaryFormat)
	os.WriteFile(prefs, data, 0o600)
	if r := launchpadRoot(prefs); r != "/Volumes/vphone/machines" {
		t.Errorf("launchpad root = %q", r)
	}
	if r := launchpadRoot(filepath.Join(t.TempDir(), "none.plist")); r != "" {
		t.Errorf("launchpad root without preferences = %q", r)
	}
}

// fakeMachine serves a vphone 3.x machine's usbmuxd at path, listing udid.
func fakeMachine(t *testing.T, path, udid string) {
	t.Helper()
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var h [4]uint32
				if binary.Read(c, binary.LittleEndian, &h) != nil || h[0] < 16 {
					return
				}
				if _, err := io.CopyN(io.Discard, c, int64(h[0]-16)); err != nil {
					return
				}
				body, _ := plist.Marshal(map[string]any{"DeviceList": []map[string]any{{
					"DeviceID": 1, "MessageType": "Attached",
					"Properties": map[string]any{"ConnectionType": "USB", "DeviceID": 1, "SerialNumber": udid},
				}}}, plist.XMLFormat)
				var buf bytes.Buffer
				binary.Write(&buf, binary.LittleEndian, [4]uint32{uint32(16 + len(body)), 1, 8, h[3]})
				buf.Write(body)
				c.Write(buf.Bytes())
			}()
		}
	}()
}

// newVphoneTest is the app's provider on macOS with Apple's usbmuxd
// answering nothing, its own usbmuxd in /tmp, and vphone machines as
// sockets returns them.
func newVphoneTest(t *testing.T, sockets func() []string) (*Provider, string) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pinkyvp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("USBMUXD_SOCKET_ADDRESS", "")
	t.Setenv(ownMuxVar, "") // both restored after the test: the provider sets them
	p := NewProvider()
	p.WiFiMux = true
	p.nmux.macOS = true
	p.nmux.dir = dir
	p.nmux.upstream = "unix://" + dir + "/none" // not this computer's usbmuxd
	p.nmux.vphoneFn = sockets
	return p, dir
}

// TestVphoneMux: once a vphone 3.x machine runs, the provider starts its
// own usbmuxd on macOS, with no Personal Hotspot, and the machine's
// iPhone is listed through it, as one Pinky pairs with itself.
func TestVphoneMux(t *testing.T) {
	var sockets []string
	p, dir := newVphoneTest(t, func() []string { return sockets })
	p.vphoneMux()
	if p.nmux.mux != nil || os.Getenv("USBMUXD_SOCKET_ADDRESS") != "" {
		t.Fatalf("started a usbmuxd of its own without a vphone machine: %q", os.Getenv("USBMUXD_SOCKET_ADDRESS"))
	}

	sock := filepath.Join(dir, "duo.sock")
	fakeMachine(t, sock, "0000FE010011223344556677")
	sockets = []string{sock}
	p.vphoneMux()
	if p.nmux.mux == nil || os.Getenv("USBMUXD_SOCKET_ADDRESS") != "unix://"+filepath.Join(dir, "usbmuxd") {
		t.Fatalf("no usbmuxd of its own for the vphone machine: %q", os.Getenv("USBMUXD_SOCKET_ADDRESS"))
	}
	list, err := goios.ListDevices()
	if err != nil || len(list.DeviceList) != 1 || list.DeviceList[0].Properties.SerialNumber != "0000FE01-0011223344556677" {
		t.Fatalf("devices = %+v, %v", list.DeviceList, err)
	}
	if !p.onVphone("0000FE01-0011223344556677") || !p.prep.pairsHere("0000FE01-0011223344556677") || p.onVphone("00008110-001E30C9262A801E") {
		t.Error("the virtual iPhone is not one Pinky pairs with itself, or a real one is")
	}

	// The machine stops: its iPhone leaves the list, the usbmuxd stays.
	sockets = nil
	p.vphoneMux()
	if _, err := goios.ListDevices(); err == nil || p.onVphone("0000FE01-0011223344556677") {
		t.Errorf("the stopped machine's iPhone is still listed (err %v)", err)
	}
}

// TestVphoneMuxLeavesAGivenUsbmuxd: with USBMUXD_SOCKET_ADDRESS set by the
// person, Pinky starts no usbmuxd of its own for vphone machines either.
func TestVphoneMuxLeavesAGivenUsbmuxd(t *testing.T) {
	const given = "unix:///tmp/pinky-test-given.sock"
	p, dir := newVphoneTest(t, nil)
	sock := filepath.Join(dir, "duo.sock")
	fakeMachine(t, sock, "VM")
	p.nmux.vphoneFn = func() []string { return []string{sock} }
	t.Setenv("USBMUXD_SOCKET_ADDRESS", given)
	p.vphoneMux()
	p.vphoneMux()
	if p.nmux.mux != nil || os.Getenv("USBMUXD_SOCKET_ADDRESS") != given || !p.nmux.vphoneSkipped {
		t.Errorf("started its own usbmuxd in place of the one given: %q", os.Getenv("USBMUXD_SOCKET_ADDRESS"))
	}
}

// TestVphoneUDID: a virtual iPhone's UDID begins with its platform's chip.
func TestVphoneUDID(t *testing.T) {
	for id, want := range map[string]bool{
		"0000FE01-0123456789ABCDEF": true,
		"00008150-0123456789ABCDEF": false,
		"":                          false,
	} {
		if got := vphoneUDID(id); got != want {
			t.Errorf("vphoneUDID(%q) = %v", id, got)
		}
	}
}
