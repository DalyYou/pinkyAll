package netmux

import (
	"errors"
	"net"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"howett.net/plist"
)

// Virtual iPhones with a usbmuxd of their own. vphone 3.x runs its guests
// on vphone-hv, whose emulated USB never reaches the Mac's kernel: each
// running machine serves the usbmuxd protocol on a socket in its folder
// (vphone-usbmuxd.sock), and Apple's usbmuxd does not list it. vphone 2.x,
// on Virtualization.framework, put its guests on Apple's usbmuxd, which
// lists them as it lists phones on a cable.
//
// SetMachines gives the Mux those sockets. ListDevices then adds the
// iPhones each of them lists, as phones on a cable with a DeviceID of the
// Mux's own (from firstMachineID on), and Connect to one of them goes to
// its machine's usbmuxd with the DeviceID that usbmuxd gave it. A phone
// that the upstream lists itself stays the upstream's.
//
// A machine's usbmuxd keeps no pair records (vphone-hv answers
// SavePairRecord with BADCOMMAND and ReadPairRecord with no record), so
// these phones' records stay with the upstream, like every other phone's:
// it takes one for a phone that is not attached to it. That also keeps one
// record when vphone (since 3.3.0) moves a running guest to Apple's usbmuxd
// over USB/IP, or back. With a record on each side, the guest asked to
// trust the Mac again at every move.

// firstMachineID is the first DeviceID a phone on a machine's usbmuxd
// gets: above the ones usbmuxd gives phones on a cable, below those of
// phones on the network (firstNetworkID).
const firstMachineID = 1 << 27

// machineListTimeout bounds asking a machine's usbmuxd for its list, from
// dialing to the answer. It is on this computer and answers in milliseconds;
// a machine that stopped leaves its socket behind, which refuses at once.
// One that takes the connection and says nothing holds up every
// ListDevices, real iPhones' too, for this long.
const machineListTimeout = 500 * time.Millisecond

// machineKeep is how long a machine that does not answer in time keeps the
// phones it listed last. A missing answer says nothing about them, as on a
// busy Mac, and Pinky ends the session of a phone that one list lacks.
var machineKeep = 15 * time.Second

// machinePhone is a phone a machine's usbmuxd lists.
type machinePhone struct {
	socket string // the machine's usbmuxd
	upID   int    // the DeviceID that usbmuxd gave it
	udid   string
	id     int            // the DeviceID the Mux gives it
	props  map[string]any // its Properties, as that usbmuxd lists them
	seen   time.Time      // when that usbmuxd last listed it
}

// machineKey identifies a phone's attach on a machine's usbmuxd.
type machineKey struct {
	socket string
	upID   int
	udid   string
}

// SetMachines sets the sockets of the usbmuxds of the virtual iPhones'
// machines (vphone-usbmuxd.sock), as paths.
func (m *Mux) SetMachines(sockets []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.machines = append([]string(nil), sockets...)
	sort.Strings(m.machines)
}

// Machines returns the sockets SetMachines set.
func (m *Mux) Machines() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.machines...)
}

// OnMachine reports whether the phone was on a machine's usbmuxd as of
// the last ListDevices: that usbmuxd never asks the phone to trust this
// computer, so whoever uses the phone pairs with it.
func (m *Mux) OnMachine(udid string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.mudid[udid]
	return ok
}

// machineList asks the machines' usbmuxds for their lists, all at once, and
// returns the phones on them, the ones the upstream lists (upstream) left
// out. A phone keeps its DeviceID while it stays attached to its machine,
// also while the machine does not answer in time (machineKeep).
func (m *Mux) machineList(upstream map[string]bool) []machinePhone {
	sockets := m.Machines()
	type found struct {
		key   machineKey
		props map[string]any
	}
	lists := make([][]map[string]any, len(sockets))
	late := make([]bool, len(sockets))
	var wg sync.WaitGroup
	for i, s := range sockets {
		wg.Go(func() {
			// None from a machine that stopped or is starting.
			var err error
			lists[i], err = listAt(s)
			var ne net.Error
			late[i] = errors.As(err, &ne) && ne.Timeout()
		})
	}
	wg.Wait()
	var all []found
	for i, s := range sockets {
		for _, d := range lists[i] {
			props, _ := d["Properties"].(map[string]any)
			udid, _ := props["SerialNumber"].(string)
			udid = dashedUDID(udid)
			if udid == "" || upstream[udid] {
				continue
			}
			all = append(all, found{machineKey{s, intOf(d["DeviceID"]), udid}, props})
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	next := map[machineKey]machinePhone{}
	byUDID := map[string]machinePhone{}
	for _, f := range all {
		if _, dup := byUDID[f.key.udid]; dup {
			continue // the same phone on two machines' usbmuxds: the first
		}
		p, ok := m.mphones[f.key]
		if !ok {
			p = machinePhone{socket: f.key.socket, upID: f.key.upID, udid: f.key.udid, id: m.nextMachine}
			m.nextMachine++
		}
		p.props, p.seen = f.props, now
		next[f.key] = p
		byUDID[f.key.udid] = p
	}
	for key, p := range m.mphones {
		i := slices.Index(sockets, key.socket)
		if _, listed := byUDID[key.udid]; listed || upstream[key.udid] || i < 0 || !late[i] || now.Sub(p.seen) >= machineKeep {
			continue
		}
		next[key] = p
		byUDID[key.udid] = p
	}
	m.mphones, m.mudid = next, byUDID
	out := make([]machinePhone, 0, len(next))
	for _, p := range next {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// machineEntry is the entry ListDevices gives a phone on a machine.
func machineEntry(p machinePhone) map[string]any {
	props := map[string]any{}
	for k, v := range p.props {
		props[k] = v
	}
	props["DeviceID"] = p.id
	props["ConnectionType"] = "USB"
	props["SerialNumber"] = p.udid
	if _, ok := props["UDID"]; ok {
		props["UDID"] = p.udid
	}
	return map[string]any{"DeviceID": p.id, "MessageType": "Attached", "Properties": props}
}

// machineByID returns the phone on a machine the Mux gave id.
func (m *Mux) machineByID(id int) (machinePhone, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.mphones {
		if p.id == id {
			return p, true
		}
	}
	return machinePhone{}, false
}

// listAt asks the usbmuxd at socket for its list.
func listAt(socket string) ([]map[string]any, error) {
	deadline := time.Now().Add(machineListTimeout)
	c, err := net.DialTimeout("unix", socket, machineListTimeout)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(deadline)
	body, err := plist.Marshal(map[string]any{"MessageType": "ListDevices", "ProgName": "pinky", "ClientVersionString": "pinky"}, plist.XMLFormat)
	if err != nil {
		return nil, err
	}
	if err := writeMsg(c, header{Version: 1, Request: 8, Tag: 1}, body); err != nil {
		return nil, err
	}
	_, rbody, err := readMsg(c)
	if err != nil {
		return nil, err
	}
	var list struct{ DeviceList []map[string]any }
	if _, err := plist.Unmarshal(rbody, &list); err != nil {
		return nil, err
	}
	return list.DeviceList, nil
}

// connectMachine connects the client to port on a phone on a machine,
// through its machine's usbmuxd, and then passes the bytes both ways. port
// is as the client sent it, in network byte order.
func (m *Mux) connectMachine(c net.Conn, tag uint32, p machinePhone, port uint16) {
	up, err := net.DialTimeout("unix", p.socket, 5*time.Second)
	if err != nil {
		m.log.Debug("netmux: cannot reach the machine's usbmuxd", "device", p.udid, "socket", p.socket, "err", err)
		_ = writePlist(c, tag, result{MessageType: "Result", Number: resultBadDevice})
		return
	}
	defer up.Close()
	body, err := plist.Marshal(map[string]any{
		"MessageType": "Connect", "DeviceID": p.upID, "PortNumber": int(port),
		"ProgName": "pinky", "ClientVersionString": "pinky",
	}, plist.XMLFormat)
	if err != nil {
		return
	}
	_ = up.SetDeadline(time.Now().Add(10 * time.Second))
	if err := writeMsg(up, header{Version: 1, Request: 8, Tag: tag}, body); err != nil {
		return
	}
	rh, rbody, err := readMsg(up)
	if err != nil {
		return
	}
	_ = up.SetDeadline(time.Time{})
	if err := writeMsg(c, rh, rbody); err != nil {
		return
	}
	var r result
	if _, err := plist.Unmarshal(rbody, &r); err == nil && r.MessageType == "Result" && r.Number == resultOK {
		pipe(c, up)
	}
}

// dashedUDID writes a UDID as Apple's usbmuxd does. vphone-hv lists a guest
// by its USB serial number, 24 hex digits; Apple's usbmuxd lists the same
// guest, once vphone connects it to the Mac over USB/IP, with a hyphen
// after the first eight, as every iPhone since the XS. Other names stay.
func dashedUDID(udid string) string {
	if len(udid) != 24 {
		return udid
	}
	for _, r := range udid {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return udid
		}
	}
	return udid[:8] + "-" + udid[8:]
}

// intOf reads a plist integer.
func intOf(v any) int {
	switch n := v.(type) {
	case uint64:
		return int(n)
	case int64:
		return int(n)
	case int:
		return n
	}
	return 0
}
