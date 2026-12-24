//go:build !windows

package netmux

import (
	"bytes"
	"math/bits"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	goios "github.com/danielpaulus/go-ios/ios"
	"howett.net/plist"
)

// startMachine is a vphone 3.x machine's usbmuxd at dir/name.sock, as
// vphone-hv serves it: it lists udid on "USB" with DeviceID 1, connects to
// it on any port and echoes with "vm:" in front, keeps no pair records
// (SavePairRecord is a bad command, ReadPairRecord finds none), and
// remembers the last Connect's port.
func startMachine(t *testing.T, dir, name, udid string) (string, *uint16) {
	t.Helper()
	path := filepath.Join(dir, name+".sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var port uint16
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				for {
					h, body, err := readMsg(c)
					if err != nil {
						return
					}
					var req struct {
						MessageType string
						DeviceID    int
						PortNumber  uint16
					}
					if _, err := plist.Unmarshal(body, &req); err != nil {
						return
					}
					switch req.MessageType {
					case "ListDevices":
						_ = writePlist(c, h.Tag, map[string]any{"DeviceList": []map[string]any{{
							"DeviceID": 1, "MessageType": "Attached",
							"Properties": map[string]any{"ConnectionType": "USB", "DeviceID": 1, "SerialNumber": udid, "UDID": udid, "ProductID": 4776},
						}}})
					case "Connect":
						if req.DeviceID != 1 {
							_ = writePlist(c, h.Tag, result{MessageType: "Result", Number: 2})
							continue
						}
						port = bits.ReverseBytes16(req.PortNumber)
						_ = writePlist(c, h.Tag, result{MessageType: "Result", Number: 0})
						echo(c, "vm:")
						return
					case "ReadPairRecord":
						_ = writePlist(c, h.Tag, result{MessageType: "Result", Number: 2})
					default:
						_ = writePlist(c, h.Tag, result{MessageType: "Result", Number: 1})
					}
				}
			}()
		}
	}()
	return path, &port
}

// ask sends one request to the usbmuxd go-ios uses and returns the answer.
func ask(t *testing.T, req map[string]any) map[string]any {
	t.Helper()
	c, err := net.Dial("unix", strings.TrimPrefix(os.Getenv("USBMUXD_SOCKET_ADDRESS"), "unix://"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := writePlist(c, 7, req); err != nil {
		t.Fatal(err)
	}
	_, body, err := readMsg(c)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if _, err := plist.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestMuxMachines: the iPhones of vphone 3.x machines, each on a usbmuxd of
// its own, are listed with the upstream's phones and connect through their
// machine's usbmuxd.
func TestMuxMachines(t *testing.T) {
	dir := shortDir(t)
	up := startUpstream(t, dir)
	m := startMux(t, dir, up)
	vm1, port1 := startMachine(t, dir, "vm1", "VM-ONE")
	vm2, _ := startMachine(t, dir, "vm2", "VM-TWO")
	// A machine whose phone the upstream lists itself (vphone 2.x puts
	// its guests on Apple's usbmuxd): the upstream's.
	dup, _ := startMachine(t, dir, "dup", "USB-PHONE")
	// A machine that stopped and left its socket behind.
	stale := filepath.Join(dir, "stale.sock")
	l, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	m.SetMachines([]string{vm1, vm2, dup, stale})

	list, err := goios.ListDevices()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int{}
	var got []string
	for _, d := range list.DeviceList {
		got = append(got, d.Properties.SerialNumber+" "+d.Properties.ConnectionType)
		ids[d.Properties.SerialNumber] = d.DeviceID
		if d.Properties.DeviceID != d.DeviceID {
			t.Errorf("%s: properties' DeviceID %d, entry's %d", d.Properties.SerialNumber, d.Properties.DeviceID, d.DeviceID)
		}
	}
	if strings.Join(got, ", ") != "USB-PHONE USB, VM-ONE USB, VM-TWO USB" {
		t.Fatalf("devices = %v", got)
	}
	if ids["USB-PHONE"] != 5 || ids["VM-ONE"] < firstMachineID || ids["VM-TWO"] < firstMachineID || ids["VM-ONE"] == ids["VM-TWO"] {
		t.Fatalf("DeviceIDs = %v", ids)
	}
	if !m.OnMachine("VM-ONE") || m.OnMachine("USB-PHONE") {
		t.Errorf("OnMachine: VM-ONE %v, USB-PHONE %v", m.OnMachine("VM-ONE"), m.OnMachine("USB-PHONE"))
	}

	// Listed again, a phone keeps its DeviceID.
	again, _ := goios.ListDevices()
	for _, d := range again.DeviceList {
		if ids[d.Properties.SerialNumber] != d.DeviceID {
			t.Errorf("%s: DeviceID %d, then %d", d.Properties.SerialNumber, ids[d.Properties.SerialNumber], d.DeviceID)
		}
	}

	// A connection goes to the phone's machine, with the DeviceID and the
	// port its usbmuxd knows.
	if answer, err := talk(t, ids["VM-ONE"], 62078); err != nil || answer != "vm:hi" || *port1 != 62078 {
		t.Errorf("to the virtual iPhone: %q, %v, port %d", answer, err, *port1)
	}
	if answer, err := talk(t, 5, 62078); err != nil || answer != "usb:hi" {
		t.Errorf("on the cable: %q, %v", answer, err)
	}

	// A machine that stops leaves the list; without the upstream, the
	// phones on machines are listed alone.
	m.SetMachines([]string{vm2})
	up.l.Close()
	list, err = goios.ListDevices()
	if err != nil || len(list.DeviceList) != 1 || list.DeviceList[0].Properties.SerialNumber != "VM-TWO" {
		t.Errorf("without the upstream: %+v, %v", list.DeviceList, err)
	}
	if m.OnMachine("VM-ONE") {
		t.Error("VM-ONE still on a machine")
	}
}

// TestMachinePairRecordIsTheUpstreams: the pair record of a phone on a
// machine is the upstream's, where vphone moves the phone when it connects
// it to the Mac: a pairing on either side is the other's too.
func TestMachinePairRecordIsTheUpstreams(t *testing.T) {
	const listed, id = "0000FE010123456789ABCDEF", "0000FE01-0123456789ABCDEF"
	dir := shortDir(t)
	up := startUpstream(t, dir)
	m := startMux(t, dir, up)
	vm, _ := startMachine(t, dir, "vm", listed)
	m.SetMachines([]string{vm})
	list, err := goios.ListDevices()
	if err != nil || len(list.DeviceList) != 2 || list.DeviceList[1].Properties.SerialNumber != id {
		t.Fatalf("devices = %+v, %v; want %s", list.DeviceList, err, id)
	}
	if _, err := goios.ReadPairRecord(id); err == nil {
		t.Error("a pair record before pairing")
	}
	record := func(host string) []byte {
		data, _ := plist.Marshal(map[string]any{"HostID": host, "SystemBUID": "BUID"}, plist.XMLFormat)
		return data
	}

	// Pinky pairs with it on its machine: the upstream has the record.
	if r := ask(t, map[string]any{"MessageType": "SavePairRecord", "PairRecordID": id, "PairRecordData": record("PINKY")}); intOf(r["Number"]) != resultOK {
		t.Fatalf("SavePairRecord = %v", r)
	}
	if !bytes.Equal(up.record(id), record("PINKY")) {
		t.Errorf("the upstream's record = %q", up.record(id))
	}

	// The Mac pairs with it over USB/IP: Pinky reads that record.
	up.setRecord(id, record("MAC"))
	if got, err := goios.ReadPairRecord(id); err != nil || got.HostID != "MAC" {
		t.Errorf("host id %q, %v; want the Mac's", got.HostID, err)
	}
}

// TestSilentMachines: machines that take the connection and never answer
// hold up the list once, together, and the other phones are still listed.
func TestSilentMachines(t *testing.T) {
	dir := shortDir(t)
	m := startMux(t, dir, startUpstream(t, dir))
	vm, _ := startMachine(t, dir, "vm", "VM-ONE")
	sockets := []string{vm}
	for _, name := range []string{"a", "b", "c", "d"} {
		path := filepath.Join(dir, name+".sock")
		l, err := net.Listen("unix", path) // connects, and is never accepted
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		sockets = append(sockets, path)
	}
	m.SetMachines(sockets)
	start := time.Now()
	list, err := goios.ListDevices()
	if err != nil || len(list.DeviceList) != 2 {
		t.Fatalf("devices = %+v, %v; want the upstream's and VM-ONE", list.DeviceList, err)
	}
	if took := time.Since(start); took > 3*machineListTimeout {
		t.Errorf("four silent machines held up the list for %v", took)
	}
}

// TestMachineSilentForAWhile: a machine that listed its phone and then does
// not answer in time, as on a busy Mac, keeps the phone, with its DeviceID,
// for machineKeep. One whose socket refuses has stopped, and one that
// answers without the phone no longer has it.
func TestMachineSilentForAWhile(t *testing.T) {
	keep := machineKeep
	t.Cleanup(func() { machineKeep = keep })
	machineKeep = time.Minute
	dir := shortDir(t)
	path := filepath.Join(dir, "vm.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	t.Cleanup(func() { l.Close() })
	var silent, empty atomic.Bool
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				h, _, err := readMsg(c)
				if err != nil {
					return
				}
				if silent.Load() {
					_, _ = c.Read(make([]byte, 1)) // until the client gives up
					return
				}
				list := []map[string]any{}
				if !empty.Load() {
					list = append(list, map[string]any{"DeviceID": 1, "MessageType": "Attached",
						"Properties": map[string]any{"ConnectionType": "USB", "DeviceID": 1, "SerialNumber": "VM-ONE"}})
				}
				_ = writePlist(c, h.Tag, map[string]any{"DeviceList": list})
			}()
		}
	}()
	m := New("unix://"+filepath.Join(dir, "none.sock"), nil)
	m.SetMachines([]string{path})
	first := m.machineList(nil)
	if len(first) != 1 {
		t.Fatalf("listed %+v", first)
	}
	same := func(what string) {
		t.Helper()
		if got := m.machineList(nil); len(got) != 1 || got[0].id != first[0].id || !m.OnMachine("VM-ONE") {
			t.Errorf("%s: listed %+v, want DeviceID %d", what, got, first[0].id)
		}
	}
	gone := func(what string) {
		t.Helper()
		if got := m.machineList(nil); len(got) != 0 || m.OnMachine("VM-ONE") {
			t.Errorf("%s: still listed: %+v", what, got)
		}
	}
	silent.Store(true)
	same("silent")
	same("silent again")
	if got := m.machineList(map[string]bool{"VM-ONE": true}); len(got) != 0 {
		t.Errorf("moved to the upstream while its machine is silent: %+v", got)
	}
	silent.Store(false)
	first = m.machineList(nil)
	same("answering")
	empty.Store(true)
	gone("answers without it")
	empty.Store(false)
	first = m.machineList(nil)
	silent.Store(true)
	machineKeep = 0
	gone("silent for too long")
	machineKeep = time.Minute
	silent.Store(false)
	first = m.machineList(nil)
	same("back")
	l.Close()
	gone("stopped")
}

// TestMachineListedByBoth: a phone the upstream lists with the hyphen is
// the one its machine lists without, and stays the upstream's.
func TestMachineListedByBoth(t *testing.T) {
	dir := shortDir(t)
	m := New("unix://"+filepath.Join(dir, "none.sock"), nil)
	vm, _ := startMachine(t, dir, "vm", "0000FE010123456789ABCDEF")
	m.SetMachines([]string{vm})
	if got := m.machineList(map[string]bool{"0000FE01-0123456789ABCDEF": true}); len(got) != 0 {
		t.Errorf("listed twice: %+v", got)
	}
	if got := m.machineList(nil); len(got) != 1 || machineEntry(got[0])["Properties"].(map[string]any)["UDID"] != "0000FE01-0123456789ABCDEF" {
		t.Errorf("on its machine: %+v", got)
	}
}

func TestDashedUDID(t *testing.T) {
	for in, want := range map[string]string{
		"0000FE010123456789ABCDEF":                 "0000FE01-0123456789ABCDEF",
		"0000FE01-0123456789ABCDEF":                "0000FE01-0123456789ABCDEF",
		"0123456789abcdef0123456789abcdef01234567": "0123456789abcdef0123456789abcdef01234567", // before the XS
		"NOT-A-UDID-OF-24-LETTERS":                 "NOT-A-UDID-OF-24-LETTERS",
		"":                                         "",
	} {
		if got := dashedUDID(in); got != want {
			t.Errorf("dashedUDID(%q) = %q, want %q", in, got, want)
		}
	}
}
