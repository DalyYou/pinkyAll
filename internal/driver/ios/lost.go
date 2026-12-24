package ios

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os/exec"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/driver/android/mdns"
	"github.com/DIYgod/pinky/internal/driver/ios/netmux"
	goios "github.com/danielpaulus/go-ios/ios"
)

// Phones macOS's usbmuxd lost on Wi-Fi (driver.SetupDeviceService).
//
// usbmuxd lists a phone over the network when mDNSResponder reports the
// phone's _apple-mobdev2._tcp record as new. When its connection to a phone
// on Wi-Fi breaks once (its Wi-Fi turned off and on, a restart), it asks
// mDNSResponder to reconfirm the record, which fails on macOS 27.2 (-65541),
// and lets the phone go; it takes the phone back only when the record is new
// again, which for a phone that keeps it fresh is when it expires, up to about
// 75 minutes later (iphone-wifi-why, 2026-11-08). Meanwhile Finder and Xcode
// do not see the phone either, and `sudo killall usbmuxd` (launchd starts it
// again) brings it back at once.
//
// Pinky cannot get around it on its own: lockdown on the phone did not take a
// connection by the phone's address (port 62078 timed out, the record's port
// refused) while usbmuxd had lost it, and a second way to every service
// besides usbmuxd's would be a large and brittle part of its own. So it
// notices the state and lets the person restart the service: while it uses
// phones over Wi-Fi and one the person uses is missing from usbmuxd's list, it
// looks for _apple-mobdev2._tcp on the network itself (the package mdns, which
// asks and never answers), matches the instances with this computer's pair
// records as netmux.Match does (by the TXT record's tags, which phones on iOS
// 26.4 and later give with a private Wi-Fi address in the instance's name,
// or else by the Wi-Fi address in the name, "<Wi-Fi MAC>@<link-local
// address>-supportsRP-26"), and lists a phone seen there for lostAfter in a
// row with SetupDeviceService. RestartDeviceService restarts usbmuxd through
// macOS's request for an administrator's password when the person asks, or
// without one once the person allowed that (quietrestart.go), which also
// lets the gateway restart it by itself for a phone an agent uses.
//
// A Mac on the iPhone's own Personal Hotspot is another matter (#235,
// 2026-11-26): there usbmuxd matched the phone's record but connected only
// to its IPv6 link-local address, gave up after 75 s and ignored the phone,
// while lockdown answered at the phone's address on the hotspot,
// 172.20.10.1, and restarting usbmuxd did not help. So for a missing phone
// whose records name hotspotPhone while this Mac has an address in
// hotspotNet, Pinky reaches the phone there with a usbmuxd of its own,
// started at once (hotspotMux, netmux.go). Only when that has not reached
// the phone either, the same wait later, counted from then, is the phone
// listed with driver.SetupOwnHotspot, which the gateway never restarts the
// service for: a cable brings it back, or the Mac and the phone on the same
// other Wi-Fi network.

const (
	// lostAfter is how long a missing phone must show up on the network
	// before Pinky says usbmuxd lost it: one that sleeps and wakes comes
	// back by itself within seconds.
	lostAfter = time.Minute
	// lostIdle is how long the search goes on once no phone is missing.
	lostIdle = 5 * time.Minute
	// pairRetry is how soon a pair record that could not be read is read
	// again.
	pairRetry = 10 * time.Minute
	// A search that has not seen any missing phone on the network for
	// lostQuiet pauses for lostPause, so a phone that is away all day
	// (taken out of the house) does not keep Pinky asking the network
	// every few seconds.
	lostQuiet = 10 * time.Minute
	lostPause = 5 * time.Minute

	// A phone whose cable was just pulled is not one that sleeps: usbmuxd
	// lists it over Wi-Fi about 2 s after the pull, when its Wi-Fi
	// connection is on. So for unplugRecent after a pull, one the network
	// shows that usbmuxd still does not list unplugGrace after it is lost
	// (an owner waited 75 s for Lost on Wi-Fi after unplugging, 2026-11-09),
	// and one that neither shows notSeenAfter after it is not seen on Wi-Fi
	// at all: another network, one that keeps devices apart, a VPN, or
	// asleep. Only for phones whose Wi-Fi connection Pinky knows is on.
	unplugGrace  = 8 * time.Second
	notSeenAfter = 15 * time.Second
	unplugRecent = 10 * time.Minute
	// notSeenSearch is how long the search must have run to say a phone
	// is not on the network: answers take a moment to come.
	notSeenSearch = 5 * time.Second
)

// mobdevService is the service type a phone advertises for Wi-Fi sync.
const mobdevService = "_apple-mobdev2._tcp"

// hotspotNet is the network of an iPhone's Personal Hotspot, where the
// phone is hotspotPhone: netmux's phoneLink, which a phone also makes with
// a computer on its cable.
var (
	hotspotNet   = netip.MustParsePrefix("172.20.10.0/28")
	hotspotPhone = netip.MustParseAddr("172.20.10.1")
)

// lostState is the provider's search for phones usbmuxd lost. Its zero value
// is ready.
type lostState struct {
	mu      sync.Mutex
	src     bonjourSource
	srcErr  error
	started time.Time            // when the search started
	onNet   time.Time            // when it last saw a missing phone on the network
	paused  time.Time            // no search until then
	needed  time.Time            // when a phone was last missing
	pairs   map[string]pairState // by UDID
	seen    map[string]time.Time // by UDID: on the network since, while missing from usbmuxd's list
	names   map[string]driver.Info
	reports map[string]string    // by UDID: the step it was logged as lost with (SetupDeviceService, SetupOwnHotspot)
	cabled  map[string]time.Time // by UDID: when usbmuxd last listed it on a cable
	netted  map[string]time.Time // by UDID: when usbmuxd last listed it over the network
	notSeen map[string]bool      // logged as not seen on Wi-Fi
	hotspot map[string]time.Time // by UDID: on its own Personal Hotspot since, while missing (hotspotMux looks for it there)
	errSaid string               // why the search gets no answers, as last logged
	blocked error                // the system does not let Pinky use the local network (mdns.ErrNotAllowed), as the search last found while Pinky uses phones over Wi-Fi

	// For tests.
	browseFn func() (bonjourSource, error)
	pairFn   func(udid string) (netmux.PairInfo, error)
	localFn  func() []netip.Addr // this Mac's addresses
	anyOS    bool
}

// pairState is what a phone's pair record says to match it on the network,
// or when reading it failed.
type pairState struct {
	info   netmux.PairInfo
	failed time.Time
}

// ok reports whether the record can match the phone.
func (s pairState) ok() bool { return s.info.HostID != "" || s.info.WiFiMAC != "" }

// bonjourSource is a search for DNS-SD services: an *mdns.Browser.
type bonjourSource interface {
	Services() []mdns.Service
	Err() error
	Close() error
}

// remember notes what a listed phone is called, for when usbmuxd loses it.
func (p *Provider) remember(infos []driver.Info) {
	p.lost.mu.Lock()
	defer p.lost.mu.Unlock()
	if p.lost.names == nil {
		p.lost.names = map[string]driver.Info{}
	}
	for _, info := range infos {
		if info.Name != "" {
			p.lost.names[info.ID] = driver.Info{Name: info.Name, Model: info.Model, OSVersion: info.OSVersion}
		}
	}
}

// lostPhones returns the phones the person uses that usbmuxd does not list
// though they have shown up on the network for lostAfter (unplugGrace after
// a pull), and those not seen on Wi-Fi at all a moment after a pull: listed
// are the UDIDs usbmuxd lists now, cabled those it lists on a cable, netted
// those it lists over the network. A phone usbmuxd listed over the network
// after its pull came through it, and may be asleep now: the slow rule. It
// starts and stops the search as needed.
//
// Not virtual iPhones: vphone's have no Wi-Fi of their own, and all give the
// same text for a Wi-Fi address ("macaddr/wifiaddr,syscfg/WMac/6"). One that
// left Apple's usbmuxd is off, or back on its machine's (vphone.go).
//
// A phone whose own Personal Hotspot this Mac is on (ownHotspot) goes to
// Pinky's own usbmuxd at once (hotspotMux), and is listed with
// driver.SetupOwnHotspot only once that has not reached it for the same
// wait, counted from when it was first seen there.
func (p *Provider) lostPhones(listed, cabled, netted map[string]bool) []driver.Info {
	w := &p.lost
	if runtime.GOOS != "darwin" && !w.anyOS {
		return nil // the macOS usbmuxd's bug; others not seen
	}
	p.mu.Lock()
	on := p.wifi.on
	var missing []string
	connOn := map[string]bool{} // Pinky knows its Wi-Fi connection is on (wifiallow.go)
	for id := range p.wifi.use {
		if !listed[id] && !p.wifi.forgot[id] && !vphoneUDID(id) {
			missing = append(missing, id)
			r := p.wifi.allowed[id].result
			connOn[id] = r == driver.WiFiConnectionsOn || r == driver.WiFiConnectionsTurnedOn
		}
	}
	now := p.clock()
	p.mu.Unlock()
	w.mu.Lock()
	if w.cabled == nil {
		w.cabled, w.netted = map[string]time.Time{}, map[string]time.Time{}
	}
	for id := range cabled {
		w.cabled[id] = now
	}
	for id := range netted {
		w.netted[id] = now
	}
	w.mu.Unlock()
	if !on {
		w.mu.Lock()
		w.stopLocked()
		w.seen = map[string]time.Time{}
		w.blocked = nil
		w.mu.Unlock()
		return nil
	}
	sort.Strings(missing)

	// What matches the missing phones on the network, from this computer's
	// pair records (read through usbmuxd; Android phones have none).
	w.mu.Lock()
	if w.pairs == nil {
		w.pairs = map[string]pairState{}
		w.seen = map[string]time.Time{}
		w.reports = map[string]string{}
	}
	if w.notSeen == nil {
		w.notSeen = map[string]bool{}
	}
	if w.hotspot == nil {
		w.hotspot = map[string]time.Time{}
	}
	var toRead []string
	for _, id := range missing {
		m, ok := w.pairs[id]
		if !ok || (!m.ok() && now.Sub(m.failed) >= pairRetry) {
			toRead = append(toRead, id)
		}
	}
	read := w.pairFn
	w.mu.Unlock()
	if read == nil {
		read = readPairInfo
	}
	for _, id := range toRead {
		info, err := read(id)
		info.WiFiMAC = strings.ToLower(info.WiFiMAC)
		w.mu.Lock()
		if s := (pairState{info: info}); err != nil || !s.ok() {
			w.pairs[id] = pairState{failed: now}
		} else {
			w.pairs[id] = s
		}
		w.mu.Unlock()
	}

	// The phones on their own Personal Hotspot go to Pinky's own usbmuxd
	// once w.mu is released, and so do those no record names while this
	// Mac is on a hotspot (unseen): their records may never come (#331).
	var onHotspot, unseen []string
	var hotspotAt, unseenAt netip.Addr
	defer func() {
		p.hotspotMux(onHotspot, hotspotAt, false)
		p.hotspotMux(unseen, unseenAt, true)
	}()
	w.mu.Lock()
	defer w.mu.Unlock()
	var wanted []string
	for _, id := range missing {
		if w.pairs[id].ok() {
			wanted = append(wanted, id)
		}
	}
	if on && len(wanted) > 0 {
		w.needed = now
	}
	if !on || now.Sub(w.needed) >= lostIdle || now.Before(w.paused) {
		w.stopLocked()
		w.seen = map[string]time.Time{}
		return nil
	}
	if w.src != nil && now.Sub(w.started) >= lostQuiet && now.Sub(w.onNet) >= lostQuiet {
		// None of them came by for a while: away, not lost.
		w.stopLocked()
		w.seen = map[string]time.Time{}
		w.paused = now.Add(lostPause)
		return nil
	}
	if w.src == nil {
		browse := w.browseFn
		if browse == nil {
			browse = func() (bonjourSource, error) { return mdns.Browse([]string{mobdevService}, mdns.Options{}) }
		}
		w.src, w.srcErr = browse()
		w.started = now
		if w.srcErr != nil {
			p.logger().Warn("iphone: cannot look for phones on the network", "err", w.srcErr)
			return nil
		}
		p.logger().Info("iphone: looking on the network for phones usbmuxd does not list", "phones", len(wanted))
	}
	searched := now.Sub(w.started) >= notSeenSearch
	if searched {
		w.noteErrLocked(p.logger(), w.src.Err())
	}
	var local netip.Addr // this Mac's address on a Personal Hotspot, read once needed
	localRead := false
	pairs := map[string]netmux.PairInfo{}
	for _, id := range wanted {
		pairs[id] = w.pairs[id].info
	}
	found := map[string][]mdns.Service{} // by UDID: its records on the network
	for _, s := range w.src.Services() {
		if id := netmux.Match(s, pairs); id != "" {
			found[id] = append(found[id], s)
		}
	}
	var out []driver.Info
	for _, id := range missing {
		paired := w.pairs[id].ok()
		mac := w.pairs[id].info.WiFiMAC
		pulled := w.cabled[id]
		recent := connOn[id] && !pulled.IsZero() && now.Sub(pulled) < unplugRecent && !w.netted[id].After(pulled)
		if !paired || len(found[id]) == 0 {
			delete(w.seen, id)
			delete(w.reports, id)
			delete(w.hotspot, id)
			if paired && searched {
				if !localRead {
					local, localRead = w.hotspotLocal(), true
				}
				if local.IsValid() {
					unseen, unseenAt = append(unseen, id), local
				}
			}
			if paired && recent && now.Sub(pulled) >= notSeenAfter && now.Sub(w.started) >= notSeenSearch {
				if !w.notSeen[id] {
					w.notSeen[id] = true
					p.logger().Warn("iphone: not seen on Wi-Fi since its cable was pulled: usbmuxd does not list it, and the network does not show it", "device", id, "wifi_mac", mac, "pulled", pulled)
				}
				info := w.names[id]
				info.ID, info.Platform, info.Connection, info.Backend = id, driver.IOS, "wifi", backendCoreDevice
				info.State, info.Setup, info.Detail = driver.StateOffline, driver.SetupNotOnWiFi, notSeenDetail
				out = append(out, info)
			}
			continue
		}
		delete(w.notSeen, id)
		w.onNet = now
		since, ok := w.seen[id]
		if !ok {
			w.seen[id], since = now, now
		}
		// On its own Personal Hotspot: Pinky's own usbmuxd looks for it
		// there from now on, and it is out of reach only once that has not
		// reached it either.
		local, hotspot := w.ownHotspot(found[id])
		at := since
		if hotspot {
			onHotspot, hotspotAt = append(onHotspot, id), local
			if t, had := w.hotspot[id]; had && !t.Before(since) {
				at = t
			} else {
				w.hotspot[id], at = now, now
			}
		} else {
			delete(w.hotspot, id)
			// Its records name no IPv4 address (yet), so none on this
			// Mac's hotspot either: lockdown there is asked which phone
			// it is.
			if searched && !slices.ContainsFunc(found[id], func(s mdns.Service) bool { return slices.ContainsFunc(s.Addrs, netip.Addr.Is4) }) {
				if !localRead {
					local, localRead = w.hotspotLocal(), true
				}
				if local.IsValid() {
					unseen, unseenAt = append(unseen, id), local
				}
			}
		}
		wait := lostAfter
		if recent {
			// Just unplugged: usbmuxd lists a phone over Wi-Fi within
			// seconds, or has lost it.
			if now.Sub(pulled) < unplugGrace {
				continue
			}
			wait = 0
		}
		switch {
		case hotspot:
			// Pinky's own usbmuxd gets a moment, also right after a pull.
			if now.Sub(at) < max(wait, unplugGrace) {
				continue
			}
		case now.Sub(since) < wait || (!recent && !ok):
			continue
		}
		setup, detail := driver.SetupDeviceService, lostDetail
		if hotspot {
			setup, detail = driver.SetupOwnHotspot, ownHotspotDetail
		}
		if w.reports[id] != setup {
			w.reports[id] = setup
			if hotspot {
				p.logger().Warn("iphone: usbmuxd does not list the phone, which is on the network: this Mac is on the phone's own Personal Hotspot, where usbmuxd does not reach it",
					"device", id, "wifi_mac", mac, "addr", hotspotPhone, "local", local, "since", since)
			} else {
				p.logger().Warn("iphone: usbmuxd lost the phone on Wi-Fi; it is on the network", "device", id, "wifi_mac", mac, "since", since)
			}
		}
		info := w.names[id]
		info.ID, info.Platform, info.Connection, info.Backend = id, driver.IOS, "wifi", backendCoreDevice
		info.State, info.Setup, info.Detail = driver.StateNeedsSetup, setup, detail
		out = append(out, info)
	}
	for id := range w.seen {
		if listed[id] {
			delete(w.seen, id)
			delete(w.reports, id)
		}
	}
	for id := range w.notSeen {
		if listed[id] {
			delete(w.notSeen, id)
		}
	}
	for id := range w.hotspot {
		if listed[id] {
			delete(w.hotspot, id)
		}
	}
	return out
}

// stopLocked ends the search. The caller holds w.mu.
func (w *lostState) stopLocked() {
	if w.src != nil {
		w.src.Close()
		w.src = nil
	}
	w.errSaid = ""
}

// noteErrLocked logs why the search gets no answers (bonjourSource.Err)
// when that changes, and keeps whether the system does not let Pinky use
// the local network, which CheckHost says. The caller holds w.mu.
func (w *lostState) noteErrLocked(log *slog.Logger, err error) {
	said := ""
	if err != nil {
		said = err.Error()
	}
	if said != w.errSaid {
		if err != nil {
			log.Warn("iphone: the search for phones usbmuxd does not list gets no answers on the network", "err", err)
		} else {
			log.Info("iphone: the search for phones on the network gets answers again")
		}
		w.errSaid = said
	}
	w.blocked = nil
	if errors.Is(err, mdns.ErrNotAllowed) {
		w.blocked = err
	}
}

// localNetworkBlocked returns why the system does not let Pinky look for
// phones on the local network, as the search for phones usbmuxd does not
// list found, or nil.
func (p *Provider) localNetworkBlocked() error {
	p.lost.mu.Lock()
	defer p.lost.mu.Unlock()
	return p.lost.blocked
}

// ownHotspot returns this Mac's address on a missing phone's own Personal
// Hotspot: when the phone's records (svcs) name its address there,
// hotspotPhone, and this Mac has an address in hotspotNet. A phone that is
// only a client of a hotspot has another address there. The caller holds
// w.mu.
func (w *lostState) ownHotspot(svcs []mdns.Service) (netip.Addr, bool) {
	if !slices.ContainsFunc(svcs, func(s mdns.Service) bool { return slices.Contains(s.Addrs, hotspotPhone) }) {
		return netip.Addr{}, false
	}
	local := w.hotspotLocal()
	return local, local.IsValid()
}

// hotspotLocal returns this Mac's address in hotspotNet, or none when it
// has none.
func (w *lostState) hotspotLocal() netip.Addr {
	local := w.localFn
	if local == nil {
		local = localAddrs
	}
	for _, a := range local() {
		if hotspotNet.Contains(a) {
			return a
		}
	}
	return netip.Addr{}
}

// localAddrs returns this computer's addresses.
func localAddrs() []netip.Addr {
	ifAddrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, a := range ifAddrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out
}

// notSeenDetail is the Detail of a phone not seen on Wi-Fi since its cable
// was pulled, which the gateway's status line shows.
const notSeenDetail = "Not seen on Wi-Fi"

// lostDetail says what is wrong with a phone usbmuxd lost.
const lostDetail = "This Mac's device service (usbmuxd) lost the iPhone on Wi-Fi: the iPhone is on the network, but the service no longer lists it, and may not for up to an hour. Restarting the service brings it back."

// ownHotspotDetail says what is wrong with a phone usbmuxd does not list
// while this Mac is on the phone's own Personal Hotspot, and that Pinky's
// own usbmuxd did not reach there either.
const ownHotspotDetail = "This Mac is on the iPhone's own Personal Hotspot, where macOS's device service (usbmuxd) does not reach the iPhone over the network, " +
	"and the iPhone does not answer Pinky over the hotspot either. " +
	"A cable brings it back, or the Mac and the iPhone on the same other Wi-Fi network. Restarting the service does not help."

// readPairInfo reads what matches the phone on the network from this
// computer's pair record, through usbmuxd. It does not contact the phone.
func readPairInfo(udid string) (netmux.PairInfo, error) {
	r, err := goios.ReadPairRecord(udid)
	if err != nil {
		return netmux.PairInfo{}, err
	}
	return netmux.PairInfo{HostID: r.HostID, WiFiMAC: r.WiFiMACAddress}, nil
}

// RestartDeviceService implements driver.DeviceServiceRestarter on macOS:
// it quits usbmuxd, which launchd starts again. While the person allows it
// without a password (quietrestart.go), it does so through sudo, asking
// nobody; otherwise, or when sudo refuses, through macOS's request for an
// administrator's password (osascript's "with administrator privileges"),
// with reason in it. Every iPhone and iPad drops for a second or two, on a
// cable too.
func (p *Provider) RestartDeviceService(ctx context.Context, reason string) error {
	if runtime.GOOS != "darwin" && p.restartFn == nil {
		return fmt.Errorf("restarting the device service: %w", driver.ErrUnsupported)
	}
	if p.quiet.installed() {
		err := p.restartQuietly(ctx)
		if err == nil {
			p.logger().Info("iphone: restarted usbmuxd at the person's request, without a password")
			p.afterRestart()
			return nil
		}
		if !errors.Is(err, errNeedsPassword) {
			return err
		}
		p.logger().Warn("iphone: sudo refused to restart usbmuxd without a password; asking for it", "err", err)
	}
	p.logger().Info("iphone: restarting usbmuxd at the person's request")
	if err := p.runAdmin(ctx, restartCommand, reason); err != nil {
		return fmt.Errorf("restarting the device service: %w", err)
	}
	p.afterRestart()
	return nil
}

// afterRestart forgets what usbmuxd listed before it restarted: every phone
// reattaches.
func (p *Provider) afterRestart() {
	p.mu.Lock()
	for id := range p.known {
		delete(p.known, id)
	}
	p.mu.Unlock()
	p.lost.mu.Lock()
	p.lost.seen = map[string]time.Time{}
	p.lost.mu.Unlock()
}

// runAsAdmin runs a shell command as root through macOS's request for an
// administrator's password, showing reason in it. It returns
// driver.ErrCanceled when the person declines.
func runAsAdmin(ctx context.Context, command, reason string) error {
	script := fmt.Sprintf("do shell script %s with administrator privileges with prompt %s", appleScriptString(command), appleScriptString(reason))
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", script).CombinedOutput()
	if err == nil {
		return nil
	}
	if strings.Contains(string(out), "-128") || strings.Contains(strings.ToLower(string(out)), "user canceled") {
		return driver.ErrCanceled
	}
	return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
}

// appleScriptString quotes s as an AppleScript string literal.
func appleScriptString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

var _ driver.DeviceServiceRestarter = (*Provider)(nil)
