package ui

import (
	"context"
	"errors"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	mg "github.com/egoist/mygo/ui"
	"rsc.io/qr"

	"github.com/DIYgod/pinky/cmd/pinky/locales"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
)

// Pairing an Android phone over Wi-Fi, by QR code or by pairing code
// (Developer options › Wireless debugging). The gateway's StartPairing
// gives the text of the QR code and waits for the phone; PairWithCode
// pairs with the address and code the phone shows. A phone that paired
// but that Pinky cannot find on the network gets a connect step, which
// takes the address Wireless debugging shows (ConnectWiFi). Connect by IP
// address (addAddress) is that form without a pairing, for a phone whose
// adb already listens on the network.

// pairVia is how a phone was added on the Add phone page: what paired
// says when it fails or succeeds depends on it.
type pairVia int

const (
	viaQR      pairVia = iota // the QR code
	viaCode                   // the pairing-code form
	viaConnect                // the connect step of a phone that paired
	viaAddress                // Connect by IP address, where nothing paired
	viaWDA                    // Connect an iPhone through a WDA URL
	viaWin                    // Connect a remote Windows PC
)

// pairStuckAfter is how long a QR pairing waits for the phone before the
// page says what may be wrong and offers the pairing code instead.
const pairStuckAfter = 30 * time.Second

// pairState is a pairing under way on the Add phone page.
type pairState struct {
	seq    int
	cancel context.CancelFunc
	state  string // "", "starting", "waiting", "failed"
	text   string // what the QR code says
	code   *qr.Code
	err    string
	// errCode: pairing with a code may get past what went wrong, so the
	// failed QR pairing offers it.
	errCode bool
	// noNet: the adb server could not reach the network
	// (driver.ErrPairNoNetwork), so the failed QR pairing offers Restart
	// adb server… (serverRestartAt); formNoNet is the same for formErr.
	noNet bool
	since time.Time // when the code showed
	// progress is the pairing's (driver.PairingReporter); nil when it
	// reports none.
	progress func() driver.PairingProgress
	foundAt  time.Time // when the phone showed up on the network

	// The pairing-code form, and its connect step.
	form      bool
	addr      string
	pin       string
	formBusy  bool
	formErr   string
	formNoNet bool
	connect   bool   // the phone paired; the form asks where to connect to it
	connAddr  string // the address typed in the connect step

	// The two URLs typed to add an iPhone through a WDA server on another
	// machine (the wda step of Add phone).
	wdaBase  string
	wdaMJPEG string

	// The control address, token and screen URLs typed to add a remote Windows
	// PC (the windows step of Add phone). signal is the signaling_server URL
	// for WebRTC mirroring and DataChannel input; signalToken defaults to token.
	winControl    string
	winToken      string
	winMJPEG      string
	winSignal     string
	winSignalToken string
}

// prog returns the pairing's progress, the zero value when it reports
// none, and notes when the phone showed up.
func (st *pairState) prog() driver.PairingProgress {
	if st.progress == nil {
		return driver.PairingProgress{}
	}
	pr := st.progress()
	if pr.Found && st.foundAt.IsZero() {
		st.foundAt = time.Now()
	}
	return pr
}

// startPairing asks the gateway for a QR code and waits for the phone in
// the background, until it pairs or the person leaves the step.
func (a *app) startPairing() {
	st := &a.add.pair
	pr, ok := a.api.(pairer)
	if !ok {
		return
	}
	a.stopPairing()
	st.seq++
	seq := st.seq
	ctx, cancel := context.WithCancel(a.ctx)
	st.cancel = cancel
	st.state, st.err, st.text, st.code, st.noNet = "starting", "", "", nil, false
	go func() {
		pg, err := pr.StartPairing(ctx)
		if err != nil {
			a.post(func() {
				if st.seq == seq {
					st.state, st.err, st.errCode = "failed", pairError(err, true), false
					st.noNet = errors.Is(err, driver.ErrPairNoNetwork)
				}
			})
			return
		}
		defer pg.Close()
		text := pg.QR()
		code, qerr := qr.Encode(text, qr.M)
		a.post(func() {
			if st.seq != seq {
				return
			}
			if qerr != nil {
				st.state, st.err = "failed", locales.PairingQRDrawError(qerr.Error())
				return
			}
			st.state, st.text, st.code, st.since = "waiting", text, code, time.Now()
			st.progress, st.foundAt = nil, time.Time{}
			if r, ok := pg.(driver.PairingReporter); ok {
				st.progress = r.Progress
			}
		})
		if qerr != nil {
			return
		}
		info, err := pg.Wait(ctx)
		if ctx.Err() != nil {
			return // the person left
		}
		a.paired(seq, info, err, viaQR)
	}()
}

// stopPairing ends a QR pairing the person walked away from.
func (a *app) stopPairing() {
	st := &a.add.pair
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.seq++
	st.state, st.err, st.errCode, st.noNet = "", "", false, false
	st.progress = nil
}

// pairWithCode pairs with the address and code the phone shows under Pair
// device with pairing code.
func (a *app) pairWithCode() {
	st := &a.add.pair
	pr, ok := a.api.(pairer)
	if !ok || st.formBusy {
		return
	}
	st.formNoNet = false
	addr := strings.TrimSpace(st.addr)
	if msg := checkPairAddr(addr); msg != "" {
		st.formErr = msg
		return
	}
	code := keepDigits(st.pin, 6)
	if len(code) != 6 {
		st.formErr = locales.PairingCodeIncomplete()
		return
	}
	st.formBusy, st.formErr = true, ""
	seq := st.seq
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		info, err := pr.PairWithCode(ctx, addr, code)
		a.paired(seq, info, err, viaCode)
	}()
}

// connectWiFi connects at the address typed in the connect step, to a
// phone that paired but that Pinky could not find on the network, or in
// Connect by IP address, where an IP address without a port gets adb's
// 5555, as adb connect gives it.
func (a *app) connectWiFi() {
	st := &a.add.pair
	wc, ok := a.api.(wifiConnector)
	if !ok || st.formBusy {
		return
	}
	st.formNoNet = false
	via := viaConnect
	if a.add.step == "address" {
		via = viaAddress
	}
	addr := strings.TrimSpace(st.connAddr)
	if via == viaAddress {
		addr = withADBPort(addr)
	}
	if msg := checkPairAddr(addr); msg != "" {
		if via == viaAddress {
			msg = locales.AddAndroidAddressInvalid()
		}
		st.formErr = msg
		return
	}
	st.formBusy, st.formErr = true, ""
	seq := st.seq
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		info, err := wc.ConnectWiFi(ctx, addr)
		a.paired(seq, info, err, via)
	}()
}

// connectWDA adds an iPhone through a WebDriverAgent HTTP server on another
// machine. The two URLs are checked by the provider; the device shows up
// once it answers.
func (a *app) connectWDA() {
	st := &a.add.pair
	wc, ok := a.api.(wdaConnector)
	if !ok || st.formBusy {
		return
	}
	base, mjpeg := strings.TrimSpace(st.wdaBase), strings.TrimSpace(st.wdaMJPEG)
	if base == "" || mjpeg == "" {
		st.formErr = locales.AddWDAInvalid()
		return
	}
	st.formBusy, st.formErr = true, ""
	seq := st.seq
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		info, err := wc.ConnectWDA(ctx, base, mjpeg)
		a.paired(seq, info, err, viaWDA)
	}()
}

// connectWin adds a remote Windows PC through its control address, token and
// MJPEG screen URL. The provider checks the addresses, asks the PC for its
// hostname and saves the device so it comes back on restart.
func (a *app) connectWin() {
	st := &a.add.pair
	wc, ok := a.api.(winRemoteConnector)
	if !ok || st.formBusy {
		return
	}
	control, token := strings.TrimSpace(st.winControl), strings.TrimSpace(st.winToken)
	mjpeg := strings.TrimSpace(st.winMJPEG)
	signal := strings.TrimSpace(st.winSignal)
	signalToken := strings.TrimSpace(st.winSignalToken)
	if control == "" || token == "" || (mjpeg == "" && signal == "") {
		st.formErr = locales.AddWindowsInvalid()
		return
	}
	st.formBusy, st.formErr = true, ""
	seq := st.seq
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		info, err := wc.ConnectWin(ctx, control, token, mjpeg, signal, signalToken)
		a.paired(seq, info, err, viaWin)
	}()
}

// withADBPort adds adb's port, 5555, to an IP address typed without one.
func withADBPort(addr string) string {
	if net.ParseIP(addr) == nil {
		return addr
	}
	return net.JoinHostPort(addr, "5555")
}

// paired finishes a pairing, or a connection by address: on success it
// reads the devices again and shows the new phone. A phone that paired but
// did not show up on the network gets the connect step.
func (a *app) paired(seq int, info driver.Info, err error, via pairVia) {
	var devs []gateway.DeviceView
	if err == nil {
		devs = a.api.Devices()
	}
	form := via != viaQR
	a.post(func() {
		st := &a.add.pair
		if form {
			st.formBusy = false
		}
		if errors.Is(err, driver.ErrPairedNotFound) && via != viaAddress && (form || st.seq == seq) {
			if _, ok := a.api.(wifiConnector); ok {
				if !form {
					a.stopPairing()
				}
				st.form, st.connect, st.formErr = true, true, ""
				return
			}
		}
		if err != nil {
			noNet := errors.Is(err, driver.ErrPairNoNetwork)
			switch {
			case via == viaWDA:
				st.formErr, st.formNoNet = locales.AddWDAInvalid(), false
			case via == viaWin:
				st.formErr, st.formNoNet = locales.AddWindowsInvalid(), false
			case via == viaAddress:
				st.formErr, st.formNoNet = connectError(err, true), noNet
			case via == viaConnect:
				st.formErr, st.formNoNet = connectError(err, false), noNet
			case form:
				st.formErr, st.formNoNet = pairError(err, false), noNet
			case st.seq == seq:
				st.state, st.err, st.errCode = "failed", pairError(err, true), pairCodeHelps(err)
				st.noNet = noNet
			}
			return
		}
		a.devices = devs
		id := info.ID
		if a.device(id) == nil {
			platform := driver.Android
			switch via {
			case viaWDA:
				platform = driver.IOS
			case viaWin:
				platform = driver.Windows
			}
			if d := a.add.fresh(a, platform); d != nil {
				id = d.Info.ID
			}
		}
		a.stopPairing()
		st.form, st.addr, st.pin, st.connect, st.connAddr = false, "", "", false, ""
		st.wdaBase, st.wdaMJPEG = "", ""
		st.winControl, st.winToken, st.winMJPEG = "", "", ""
		st.winSignal, st.winSignalToken = "", ""
		a.add.step = ""
		a.selectPhone(id)
		name := info.Name
		if d := a.device(id); d != nil {
			name = d.Info.Name
			// The last step of adding a phone: its checkup.
			a.openCheckup(*d)
		}
		a.toasts = append(a.toasts, pairedToast(via, name))
		a.afterRefresh(false)
	})
}

// pairedToast is the notice once a phone paired, or connected by its
// address, where nothing paired. name is "" when it is unknown.
func pairedToast(via pairVia, name string) string {
	switch {
	case via == viaWDA && name != "":
		return locales.AddWDAConnectDone(name)
	case via == viaWDA:
		return locales.AddWDAConnectDonePhone()
	case via == viaWin && name != "":
		return locales.AddWindowsConnectDone(name)
	case via == viaWin:
		return locales.AddWindowsConnectDonePC()
	case via == viaAddress && name != "":
		return locales.AddAndroidAddressDone(name)
	case via == viaAddress:
		return locales.AddAndroidAddressDonePhone()
	case name != "":
		return locales.PairingPaired(name)
	}
	return locales.PairingPairedPhone()
}

// checkPairAddr says what is wrong with an address typed for pairing, or
// "" when it is an IP address (or name) and port.
func checkPairAddr(addr string) string {
	want := locales.PairingAddrInvalid()
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return want
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return want
	}
	return ""
}

// pairError says in plain words why pairing failed, by QR code (qr) or by
// pairing code, from the reason the driver gives (driver.ErrPairRejected
// and the rest). A QR pairing never blames a code: Pinky made it.
func pairError(err error, qr bool) string {
	msg := strings.ToLower(err.Error())
	pick := func(code, scan string) string {
		if qr {
			return scan
		}
		return code
	}
	switch {
	case errors.Is(err, gateway.ErrNoPairing) || strings.Contains(msg, "adb server not running"):
		return locales.PairingErrNoAdb()
	case errors.Is(err, driver.ErrPairOldTool):
		return locales.CheckHostADBOld()
	case errors.Is(err, driver.ErrPairNoNetwork):
		return locales.PairingErrNoNetwork()
	case errors.Is(err, driver.ErrPairRejected):
		return pick(locales.PairingErrRejected(), locales.PairingErrQRRejected())
	case errors.Is(err, driver.ErrPairNotListening):
		return pick(locales.PairingErrNotListening(), locales.PairingErrQRNotListening())
	case errors.Is(err, driver.ErrPairUnreachable):
		return pick(locales.PairingErrUnreachable(), locales.PairingErrQRUnreachable())
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out"):
		return locales.PairingErrTimeout()
	case errors.Is(err, driver.ErrUnsupported):
		return locales.PairingErrUnsupported()
	case strings.Contains(msg, "refused") || strings.Contains(msg, "unreachable") || strings.Contains(msg, "no route"):
		return pick(locales.PairingErrUnreachable(), locales.PairingErrQRUnreachable())
	}
	return locales.PairingErrOther(err.Error())
}

// pairCodeHelps reports whether pairing with a code may succeed where a
// QR pairing failed: not when adb cannot pair at all, nor when the network
// keeps the phone out of reach, which a code does not change.
func pairCodeHelps(err error) bool {
	switch {
	case errors.Is(err, gateway.ErrNoPairing), errors.Is(err, driver.ErrPairOldTool),
		errors.Is(err, driver.ErrPairUnreachable), errors.Is(err, driver.ErrUnsupported),
		errors.Is(err, driver.ErrPairNoNetwork):
		return false
	}
	return true
}

// connectError says in plain words why connecting at an address failed:
// in the connect step of a phone that paired, or, direct, in Connect by IP
// address, where the address is not the one Wireless debugging shows and
// a wait that runs out means nothing answered there.
func connectError(err error, direct bool) string {
	msg := strings.ToLower(err.Error())
	unreachable := locales.PairingConnectErrUnreachable()
	if direct {
		unreachable = locales.AddAndroidAddressErrUnreachable()
	}
	switch {
	case errors.Is(err, gateway.ErrNoPairing) || strings.Contains(msg, "adb server not running"):
		return locales.PairingErrNoAdb()
	case errors.Is(err, driver.ErrPairNoNetwork):
		return locales.PairingErrNoNetwork()
	case errors.Is(err, driver.ErrOffline):
		// adb connected, but the phone did not come online: most often it
		// waits for the person to allow this computer, whose adb key an
		// Android 10 phone switched to Wi-Fi elsewhere does not know.
		return locales.PairingConnectErrOffline()
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "timeout") || strings.Contains(msg, "timed out"):
		if direct {
			return unreachable
		}
		return locales.PairingErrTimeout()
	case strings.Contains(msg, "refused") || strings.Contains(msg, "unreachable") || strings.Contains(msg, "no route") ||
		strings.Contains(msg, "failed to connect") || strings.Contains(msg, "reset"):
		return unreachable
	}
	return locales.PairingConnectErrOther(err.Error())
}

// localNetworkSettings is System Settings › Privacy & Security › Local
// Network.
const localNetworkSettings = "x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork"

// pairStuck says, once a QR pairing has waited long, what may be wrong
// and what to do next, with buttons for the pairing code and, on a Mac
// that keeps Pinky off the local network, its settings. It reports
// whether it showed.
func (a *app) pairStuck(c *mg.Context) bool {
	p := pal(c)
	st := &a.add.pair
	if st.state != "waiting" || st.since.IsZero() {
		return false
	}
	c.After(time.Second)
	pr := st.prog()
	var title, text string
	settings := false
	switch {
	case pr.Paired:
		return false // connecting ends by itself, in 30 s at most
	case pr.Found:
		if st.foundAt.IsZero() || time.Since(st.foundAt) < pairStuckAfter/2 {
			return false
		}
		title, text = locales.PairingStuckPairingTitle(), locales.PairingStuckPairing()
	case time.Since(st.since) < pairStuckAfter:
		return false
	case pr.NotAllowed:
		title, text = locales.PairingStuckNotAllowedTitle(), locales.PairingStuckNotAllowed()
		if runtime.GOOS == "darwin" {
			text, settings = locales.PairingStuckNotAllowedMac(), true
		}
	case pr.SearchErr != "":
		title, text = locales.PairingStuckNoSearchTitle(), locales.PairingStuckNoSearch(pr.SearchErr)
	default:
		title, text = locales.PairingStuckNotSeenTitle(), locales.PairingStuckNotSeen()
	}
	mg.Column(c).Padding(sp4, 18).Radius(rCard).Background(p.amberTint).Border(1, p.amberLine).Gap(10).Role(mg.RoleStatus).Children(func() {
		mg.Text(c, title).FontSize(fsHeadline).FontWeight(fwSemibold)
		mg.Text(c, text).FontSize(fsBody).LineHeight(1.45)
		mg.Row(c).Gap(10).Wrap().Children(func() {
			// Allowing Pinky is the fix there; the code goes around it.
			if settings && button(c, locales.PairingOpenLocalNetwork(), btnOpt{small: true, kind: btnPrimary}).Clicked() {
				openURL(c, localNetworkSettings, func(error) {})
			}
			if button(c, locales.PairingUseCode(), btnOpt{small: true}).Clicked() {
				a.stopPairing()
				st.form, st.formErr = true, ""
			}
		})
	})
	return true
}

// qrGeometry places a QR code of size modules in r, with 4 modules of
// quiet zone around it: where its first module starts and how wide each
// is, in whole pixels at scale s, so the code stays sharp.
func qrGeometry(r mg.Rect, s float32, size int) (ox, oy, cell float32) {
	if s <= 0 {
		s = 1
	}
	n := size + 8
	px := float32(int(min(r.W, r.H) * s / float32(n)))
	if px < 1 {
		px = 1
	}
	cell = px / s
	ox = float32(int((r.X+(r.W-cell*float32(n))/2)*s+0.5))/s + 4*cell
	oy = float32(int((r.Y+(r.H-cell*float32(n))/2)*s+0.5))/s + 4*cell
	return ox, oy, cell
}

// qrView draws a QR code with its quiet zone, its modules snapped to whole
// pixels so the code stays sharp at any scale.
func qrView(c *mg.Context, code *qr.Code, size float32) mg.Element {
	box := mg.Box(c).Size(size, size).Radius(12).Background(hex("#ffffff")).Shrink(0).Role(mg.RoleImage).
		Label(locales.PairingQRLabel())
	box.Draw(func(pt *mg.Painter, r mg.Rect) {
		if code == nil {
			return
		}
		ox, oy, cell := qrGeometry(r, pt.Scale(), code.Size)
		black := hex("#000000")
		for y := 0; y < code.Size; y++ {
			// One rectangle per run of dark modules, so no seams show.
			for x := 0; x < code.Size; {
				if !code.Black(x, y) {
					x++
					continue
				}
				x0 := x
				for x < code.Size && code.Black(x, y) {
					x++
				}
				pt.Fill(mg.Rect{X: ox + float32(x0)*cell, Y: oy + float32(y)*cell, W: float32(x-x0) * cell, H: cell}, black, 0)
			}
		}
	})
	return box
}
