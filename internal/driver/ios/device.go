package ios

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/ocr"
	"github.com/DIYgod/pinky/internal/screen"
	goios "github.com/danielpaulus/go-ios/ios"
	"github.com/danielpaulus/go-ios/ios/xpc"
)

// inputSettle is how long the device needs after a stream starts before it
// routes HID input from this host to the screen; input sent earlier lands on
// a surface that is not authenticated yet and is dropped. pymobiledevice3
// measured 0.1 s to 0.4 s depending on the model.
const inputSettle = 500 * time.Millisecond

// Device is an open session with one iPhone. It keeps one tunnel for its
// whole life, and one video stream with an HID connection on it while
// anyone watches or Pinky sends input (see idle.go).
type Device struct {
	info driver.Info
	log  *slog.Logger

	// l is the tunnel and the services on it; read it through link, which
	// wakes a resting phone, or cur (rest.go). lmu guards l, resting and
	// wakeLost; wakeMu serializes resting and waking.
	lmu      sync.Mutex
	l        *link
	resting  bool
	wakeLost error // why the last wake failed; the phone is gone then
	wakeMu   sync.Mutex
	working  atomic.Bool  // an agent works on the phone (AgentWorking)
	usedAt   atomic.Int64 // unix nanos of the last use of the tunnel
	openedAt time.Time    // guarded by mu
	// redial opens a new link for a wake (tests); nil: dialLink.
	redial func(context.Context) (*link, error)
	// reconnect connects again, after a wake, what the device connects as
	// it opens; nil: nothing.
	reconnect func()
	// hasInfo is set once the display info service answered (iOS 27).
	hasInfo bool

	mu      sync.Mutex // guards the fields below
	m       *media
	hid     *hidSession
	scr     screenInfo // as the phone last described it (screen gives it upright)
	scrAt   time.Time  // when scr was read
	inputAt time.Time  // when input starts to work
	// doubt is set while scr is believed a quarter turn off, from the app in
	// front (turndoubt.go); readFail follows the reads of the display info
	// that failed in a row.
	doubt    *turnDoubt
	readFail readFails
	// windowPID is the app of the last read when its frame is smaller than
	// the screen, else 0, and window what placeWindow made of it
	// (axwindow.go).
	windowPID int
	window    windowState

	// A phone with several displays (a foldable) shows one at a time; see
	// display_info.go. two says the model has two screens, whatever its
	// replies list. dinfo is the last read of them all, and want the key of
	// the display in use there (chooseDisplay), wantID its id (0: none
	// named) and wantLit whether it is lit (as displayEntry.Lit); streamFor
	// is what want was when the running stream started, and streamOn the
	// id the stream asked for, another than wantID when that one gave no
	// picture or the reply names none, and streamShows the key of the
	// listed display its picture shows ("": not known). good remembers, by
	// key, the id whose stream last brought a display's picture, for the
	// next start. scr describes the display the stream shows.
	two         bool
	dinfo       displayInfo
	want        string
	wantID      int
	wantLit     int
	streamFor   string
	streamOn    int
	streamShows string
	good        map[string]int
	noVideo     *noVideoError         // why the last stream start got no picture; nil once one did
	echo        map[string]*echoCount // what input did on each display, by key (multiinput.go)
	hidProbed   bool                  // the HID services were asked for once (probeHIDServices)

	// hinge folds a foldable (fold.go, fold_device.go). foldable says the
	// phone said it has one, foldKnown that it answered either way, and
	// foldAsked when it was last asked (unix nanos). running says run
	// started what an open device runs, and watchOnce starts following the
	// displays once (watchDisplays).
	hinge     hinge
	foldable  atomic.Bool
	foldKnown atomic.Bool
	foldAsked atomic.Int64
	foldFirst chan struct{} // closed once the first question ended
	foldOnce  sync.Once
	running   bool
	watchOnce sync.Once

	// cdTurnable says the phone turns over CoreDevice (turn.go),
	// cdTurnKnown that it answered either way, and cdTurnAsked when it was
	// last asked (unix nanos).
	cdTurnable  atomic.Bool
	cdTurnKnown atomic.Bool
	cdTurnAsked atomic.Int64

	lastInput  atomic.Int64 // unix nanos of the last input or launch Pinky sent
	lastLaunch atomic.Int64 // unix nanos of when the phone last answered a launch Pinky sent (markLaunched)
	lastShot   atomic.Int64 // unix nanos of the last screenshot the phone gave

	// stuck follows reads that find the accessibility daemon not answering
	// (axstuck.go), the same for every connection of the phone.
	stuck *axStuck

	// Whether the last read remoteAXService answered showed web content,
	// in which app, and whether Pinky took that app away since, for the
	// reads it fails for (observe.go, "The inspector walk and web pages").
	// Under svcMu.
	readWeb webRead

	lastFront   screen.App // the home screen app the last read found in front (appid.go)
	lastFrontAt time.Time
	// The app the last read that could tell named, and when that read
	// began, for reads that cannot (knownfront.go).
	knownApp  screen.App
	knownAt   time.Time
	closed    bool
	done      chan struct{} // closed by Close
	watchers  int           // stream views open (see idle.go)
	watchedAt time.Time     // when one last opened or closed

	inputMu   sync.Mutex // serializes gestures and raw touches
	restartMu sync.Mutex // one stream restart at a time; guards the two below

	restartFailedAt time.Time
	restartErr      error

	// startFn starts a stream of display id (tests); nil: startMedia.
	startFn func(ctx context.Context, l *link, id int) (*media, error)
	// hidFn opens the HID session on a stream (tests); nil: newHIDSession.
	hidFn func(goios.DeviceEntry) (*hidSession, error)
	// axDial dials the inspector's session (tests); nil: dialAX.
	axDial func(context.Context, goios.DeviceEntry) (*axSession, error)
	// lang keeps the languages OCR reads the screen in (ocr.go); nil reads
	// in ocr.Languages.
	lang *ocr.Phone
	// For tests: the inspector session (nil: axReady's), the lock state
	// (nil: lockdown's), screenshots (nil: the phone's) and OCR (nil:
	// recognizeText).
	inspect   inspector
	lockedFn  func(context.Context) (bool, error)
	shotFn    func(context.Context) ([]byte, error)
	recognize func([]byte) ([]ocrLine, error)
	// For tests: reads of the display info (nil: the phone's, readInfoNow)
	// and of the frontmost app's frame (nil: remoteAXService's, frontFrame).
	readInfo   func(ctx context.Context, keep string) (displayInfo, error)
	appFrameFn func(context.Context) (raxElement, error)
	// probeStrikes counts the streams in a row that a probe found broken
	// young (probeYoung): the next waits longer before a probe may fail
	// it (probeHold). Guarded by mu.
	probeStrikes int

	// appMu guards apps, the app catalog, which guards its own list: not
	// svcMu, which a dial holds for seconds, since the catalog serves the
	// list it has at once (catalogNow, AppsNow).
	appMu sync.Mutex
	apps  *appCatalog

	// shotMu guards the screenshot services and what screenshotPNG learned
	// about them. A screenshot holds it until the picture arrives, up to
	// 30 s a service over Wi-Fi (shotTimeouts), so nothing else takes it:
	// the steps that need none of these services go on meanwhile.
	//
	// shotMu is never held with svcMu or axMu, except by restIfIdle, which
	// takes svcMu, shotMu and axMu in turn with TryLock and so waits for
	// none of them. Under shotMu or svcMu, link may wake the phone: wakeUp
	// takes none of these locks.
	shotMu sync.Mutex
	shot   *cdService // screencapture
	inst   *instShot
	// preferCapture is set when the screen capture service answered and the
	// instruments one did not.
	preferCapture bool
	// shotUIDOff is set when the capture service failed a screenshot of
	// one display by its uniqueId: later ones take the main display.
	shotUIDOff bool

	// axMu guards the accessibility sessions, the inspector's and
	// remoteAXService's, and what raxReady keeps of a failed dial. Settling
	// after each action and typing look at them (settleView, pictureMoved,
	// raxNow), so they are not under svcMu, which the inspector's dial holds
	// for seconds. Nothing waits for the phone under axMu: a dial publishes
	// its session under it once it ends (axReady's under svcMu, raxReady's
	// under raxDialMu), and a session is closed after it.
	//
	// Lock order: svcMu or raxDialMu, then axMu, then mu.
	axMu        sync.Mutex
	ax          *axSession
	rax         *raxSession
	raxErr      error // why rax could not connect, held for raxRecheckFailures or less (retryDial)
	raxFailedAt time.Time

	raxDialMu sync.Mutex // one remoteAXService dial at a time (raxReady)
	padReadMu sync.Mutex // one read of a screenshot for the passcode pad at a time (padshot.go)
	// svcMu guards the services below and what reads keep between them.
	// Its long holders are the dials made under it: the inspector's
	// (axReady) and the display info service's (infoService).
	svcMu      sync.Mutex
	info2      *cdService // deviceinfo
	pidApps    map[uint64]driver.App
	pidMiss    map[uint64]time.Time          // processes that are no app, and when that was found
	web        webCache                      // which processes of a walk are WebKit's web content
	foreground func(context.Context) []axApp // for tests: the app states the inspector reported
	sb         springBoardWatch
	at         assistiveTouchWatch // AssistiveTouch's button and menu (assistivetouch.go)
	capture    captureMarks        // what screenshots did not show (capture.go)
	pb         *pbConn

	procs  procConn  // the connection the process list is read on (apps.go)
	plists procLists // the lists read apart from their callers (apps.go)
	// For tests: the app list (nil: the phone's) and the process list (nil:
	// the phone's, through procs).
	browseFn func() (appList, error)
	procsFn  func(context.Context) (map[uint64]string, error)
	// For tests: how launches (startApp, launchLocale) connect to the app
	// service (nil: over the tunnel, dialXPCConn).
	appDial func(goios.DeviceEntry, string) (*xpc.Connection, error)

	logs appLogs // the apps whose logs a task reads (logs.go)

	// typing is the Type call in progress, nil outside one: typeText sets
	// and clears it under inputMu, and only that call's steps use it
	// (typecall.go).
	typing *typeCall
	// raxDialFn dials remoteAXService for raxReady; nil: dialRAX over the
	// link. For tests.
	raxDialFn func(ctx context.Context, wait time.Duration) (*raxSession, error)
	// pressFn takes the strokes pressKeys would send; nil: the phone's
	// virtual keyboard. For tests.
	pressFn func(strokes []keyStroke) error

	typeStats   TypeStats // guarded by mu
	inputNote   string    // for the agent, about the last Type (TakeInputNote); guarded by mu
	keysOnly    bool      // Type skips the pasteboard (TypeByKeys); guarded by mu
	framesAfter time.Time // no frames of the video for pictures until then (capture.go); guarded by mu
	sampledAt   time.Time // when noteRead last logged a quicker read (sampleNow); guarded by mu
	// pacedLogged says noteRead logged a paced read since the last read that
	// asked the phone, and pacedSkipped counts the paced reads it left out
	// since (notePaced); guarded by mu.
	pacedLogged  bool
	pacedSkipped int

	imageDir string // Pinky's folder for developer disk images (checkup.go)

	// closes counts Close under way for the provider, which waits for it
	// as Pinky quits (Provider.Close); nil when the device is not its.
	closes *inFlight
}

// countCloses has Close count itself in c while it runs.
func (d *Device) countCloses(c *inFlight) { d.closes = c }

// Open connects to a device: its tunnel and the services on it. It goes
// over USB when it can, and over Wi-Fi when info.Connection is "wifi". It
// does not start the video stream and its HID session: the first view or
// input does (live). While the stream runs, iOS takes the camera and
// microphone from the phone's apps (idle.go), and the gateway opens a
// phone whenever it shows up, with nobody using Pinky.
func Open(ctx context.Context, info driver.Info) (*Device, error) {
	return open(ctx, info, nil)
}

// open is Open with a logger for what the stream does (nil: none).
func open(ctx context.Context, info driver.Info, log *slog.Logger) (*Device, error) {
	d, err := dialDevice(ctx, info, log)
	if err != nil {
		return nil, err
	}
	if err := d.prepare(ctx); err != nil {
		d.l.Close()
		return nil, err
	}
	d.run()
	return d, nil
}

// dialDevice opens the tunnel to the phone, for prepare to read its
// displays through.
func dialDevice(ctx context.Context, info driver.Info, log *slog.Logger) (*Device, error) {
	l, err := dialLink(ctx, info.ID, info.Connection == "wifi")
	if err != nil {
		return nil, err
	}
	return newDevice(info, l, log), nil
}

// newDevice is a Device for the phone info names, over l.
func newDevice(info driver.Info, l *link, log *slog.Logger) *Device {
	d := &Device{info: info, l: l, log: logTo(log), done: make(chan struct{}), two: twoScreens(info.Model),
		stuck: stuckRunOf(info.ID)}
	d.lang = d.newLanguages()
	d.initHinge()
	return d
}

// run starts what an open device runs beside its stream.
func (d *Device) run() {
	d.mu.Lock()
	d.openedAt = time.Now()
	d.mu.Unlock()
	d.reconnect = d.reconnectCore
	go d.idleLoop()
	go d.orientLoop()
	d.startWatch()
	// An agent's reads come with OCR, and a program's first recognition
	// waits while macOS compiles the recognizer's models: 28 s of a first
	// phone_connect's 29 on a Mac mini (2026-11-15). Read the phone's
	// language now and load the models for it, in the background, so that
	// the agent's first read finds them ready.
	d.lang.Refresh()
	// Connect the accessibility service now (the phone answers its first
	// requests slowly while it builds the first tree it pushes), and the
	// pasteboard service, whose handshake would otherwise slow the first
	// Type by half a second.
	go func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		d.raxReady(c)
		if pb := d.pasteboard(); pb != nil {
			pb.connect()
		}
		// The first read names its app through the catalog, and the
		// inspector session follows apps coming to the foreground from now
		// on (appid.go).
		d.catalog(c)
		d.axReady(c)
	}()
}

// prepare reads the phone's displays, which the stream starts on once a
// view or input needs it (live); it starts no stream (coreSession).
func (d *Device) prepare(ctx context.Context) error {
	return d.readDisplays(ctx)
}

// readDisplays connects the display info service and reads the phone's
// displays, which the stream starts on.
func (d *Device) readDisplays(ctx context.Context) error {
	e := d.link().entry
	svc, err := dialCoreDevice(e, deviceInfoService)
	if err != nil {
		return err
	}
	di, err := readDisplayInfo(ctx, svc, "")
	if err != nil {
		svc.Close()
		return err
	}
	d.svcMu.Lock()
	d.info2, d.hasInfo = svc, true
	d.svcMu.Unlock()
	if mayFold(d.info.Model, d.info.OSVersion) && d.foldAsked.CompareAndSwap(0, time.Now().UnixNano()) {
		d.askHingeLater(e)
	}
	d.cdTurnAsked.Store(time.Now().UnixNano())
	go d.askTurn()
	d.noteDisplays(di)
	return nil
}

// opened runs the device once its tunnel is up and its displays read
// (coreSession).
func (d *Device) opened() driver.Device {
	d.run()
	return d
}

// restartTimeout bounds a stream restart. A restart runs detached from the
// call that noticed the dead stream: one cancelled tap must not abort a
// restart that the next call would only start again.
const restartTimeout = 20 * time.Second

// restartBackoff spaces out failed restarts: restarting streams often can
// wedge the phone's media daemon.
const restartBackoff = 5 * time.Second

// readyWait is how long a stream start waits for its first key frame.
const readyWait = 8 * time.Second

// nextDisplayWait is what each further display a restart tries adds to
// restartTimeout: a start and readyWait.
const nextDisplayWait = 12 * time.Second

// restartMedia (re)starts the video stream and the HID session on it. It
// asks for the display Pinky shows; on a phone with several displays, one
// that brings no picture (no key frame within readyWait) or that the phone
// refuses to stream is followed by the others (streamDisplays), the one
// that last brought this display's picture first.
func (d *Device) restartMedia(ctx context.Context) error {
	err := d.startStream(ctx)
	var nv *noVideoError
	if err != nil && (!errors.As(err, &nv) || mediaInUse(err)) {
		// An app holding the camera or microphone is no phone that sends
		// no picture: the checkup keeps what it knew.
		return err
	}
	d.mu.Lock()
	d.noVideo = nv // for the checkup
	d.mu.Unlock()
	return err
}

// startStream stops the running stream, if any, and starts one, trying the
// displays restartMedia says.
func (d *Device) startStream(ctx context.Context) error {
	d.mu.Lock()
	want, ids := d.streamPlanLocked()
	ds, multi := d.dinfo.Displays, d.multiLocked()
	d.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restartTimeout+time.Duration(len(ids)-1)*nextDisplayWait)
	defer cancel()
	stop := func(m *media) {
		c, cc := context.WithTimeout(context.Background(), 5*time.Second)
		m.stop(c)
		cc()
	}
	d.mu.Lock()
	old, oldHID := d.m, d.hid
	d.m, d.hid = nil, nil
	if old != nil {
		var pe *probeError
		if errors.As(old.Err(), &pe) && pe.age < probeYoung {
			d.probeStrikes++
		} else {
			d.probeStrikes = 0
		}
	}
	hold := probeHold(d.probeStrikes)
	d.mu.Unlock()
	if oldHID != nil {
		oldHID.Close()
	}
	if old != nil {
		stop(old)
	}
	sd := streamDisplay{
		start: func(ctx context.Context, id int) (*media, error) {
			start := startMedia
			if d.startFn != nil {
				start = d.startFn
			}
			m, err := start(ctx, d.link(), id)
			if m != nil {
				m.setLog(d.log)
				m.setProbe(&d.lastInput, hold, d.screenOffNow)
			}
			return m, err
		},
		stop:   stop,
		gone:   d.linkGone,
		wait:   readyWait,
		log:    d.log,
		device: d.info.ID,
	}
	m, _, err := sd.try(ctx, ids, ds)
	if err != nil {
		return err
	}
	newHID := newHIDSession
	if d.hidFn != nil {
		newHID = d.hidFn
	}
	h, err := newHID(d.link().entry)
	if err != nil {
		stop(m)
		return err
	}
	pw, ph := m.size()
	d.mu.Lock()
	if d.closed {
		// Close ran while this restart was under way; it waits on restartMu,
		// so it is this restart's job to stop what it started.
		d.mu.Unlock()
		h.Close()
		stop(m)
		return fmt.Errorf("device closed: %w", driver.ErrOffline)
	}
	d.m, d.hid = m, h
	if d.working.Load() {
		m.gradePictures(true)
	}
	d.inputAt = m.started.Add(inputSettle)
	d.streamedLocked(want, m.display, pw, ph)
	m.setTurn(d.scr.turn())
	shows := d.streamShows
	probe := multi && !d.hidProbed
	d.hidProbed = d.hidProbed || multi
	d.mu.Unlock()
	if multi {
		d.log.Info("iphone: streaming display", "device", d.info.ID, "display", m.display, "tried", ids,
			"wanted", want, "shows", shows, "picture", fmt.Sprintf("%dx%d", pw, ph), "displays", describeDisplays(ds),
			"touch_service", surfaceTouchscreen)
	}
	if probe {
		go d.logHIDServices()
	}
	return nil
}

// logHIDServices logs which HID services the phone lists, once a session
// on a phone with several displays (probeHIDServices).
func (d *Device) logHIDServices() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reply, err := probeHIDServices(ctx, d.l.entry)
	d.log.Info("iphone: the phone's HID services", "device", d.info.ID, "reply", reply, "err", errString(err))
}

// streamPlanLocked returns what a stream start is for (the key of the
// display in use) and the display ids it tries, best first: the one whose
// stream last brought that display's picture, then streamDisplays', three
// at most. Callers hold mu.
func (d *Device) streamPlanLocked() (string, []int) {
	want := d.want
	ids := streamDisplays(d.dinfo.Displays, d.wantID, d.two)
	if id := d.good[want]; d.multiLocked() && want != "" && id > 0 {
		ids = preferDisplay(ids, id)
	}
	if len(ids) > 3 {
		ids = ids[:3]
	}
	return want, ids
}

// streamedLocked notes that a stream started for the display with key want
// streams display id, with a picture of pw x ph (0: not known), and
// remembers that pair for the next start. Callers hold mu.
func (d *Device) streamedLocked(want string, id, pw, ph int) {
	d.streamFor, d.streamOn, d.streamShows = want, id, ""
	if !d.multiLocked() {
		return
	}
	if d.good == nil {
		d.good = map[string]int{}
	}
	if want != "" {
		d.good[want] = id
	}
	// The listed display the picture shows: the one of its shape, else,
	// when each display has an id of its own, the one with the id asked
	// for. Touches and the picture's size go by it, also when it is
	// another than the one Pinky meant.
	ds := d.dinfo.Displays
	if e, ok := pictureOf(ds, pw, ph); ok {
		d.streamShows = e.key()
	} else if idsKnown(ds) {
		for _, e := range ds {
			if e.own() && e.ID == id {
				d.streamShows = e.key()
			}
		}
	}
	if si, ok := d.dinfo.screenOfKey(d.streamShows); ok {
		d.scr = si
		if d.streamShows != want {
			d.good[d.streamShows] = id // the id shows that display, too
		}
	}
}

// streamDisplay starts streams display by display (try); tests give it
// fake streams.
type streamDisplay struct {
	start  func(ctx context.Context, id int) (*media, error)
	stop   func(m *media)
	gone   func() bool   // the link went down: no other display can do better
	wait   time.Duration // how long a display has for its first picture
	log    *slog.Logger
	device string
}

// try starts a stream for each display of ids in turn until one brings a
// picture, and returns that stream and what the displays before it got
// (nil when the first one worked). It moves on to the next display when
// the phone refused one (otherDisplayMayStart) or streamed it without a
// picture; any other failure, the last display's or a lost link ends it.
// The error is then a *noVideoError when any display got that far, else
// the start's own error.
func (s streamDisplay) try(ctx context.Context, ids []int, ds []displayEntry) (*media, *noVideoError, error) {
	var nv *noVideoError
	for i, id := range ids {
		last := i == len(ids)-1
		m, err := s.start(ctx, id)
		if err != nil {
			if last || !otherDisplayMayStart(err) || s.gone() {
				return nil, nil, nv.add(err, id, ds)
			}
			s.log.Warn("iphone: the phone did not stream a display", "device", s.device, "display", id, "displays", describeDisplays(ds), "err", err)
			nv = nv.with(noVideoTry{Display: id, Err: err}, err, ds)
			continue
		}
		rctx, rcancel := context.WithTimeout(ctx, s.wait)
		err = m.waitReady(rctx)
		rcancel()
		if err == nil {
			return m, nv, nil
		}
		s.stop(m)
		var e *noVideoError
		if !errors.As(err, &e) {
			return nil, nil, nv.add(err, id, ds)
		}
		for _, t := range e.tries {
			s.log.Warn("iphone: no video from the phone", "device", s.device, "display", t.Display,
				"displays", describeDisplays(ds), "answer", t.Answer, "config", t.Config, "wire", t.Wire,
				"tunnel", t.Tunnel, "err", e.cause)
			nv = nv.with(t, e.cause, ds)
		}
		if last || s.gone() {
			return nil, nil, nv
		}
	}
	return nil, nil, errors.New("no display to stream")
}

// preferDisplay moves id to the front of ids.
func preferDisplay(ids []int, id int) []int {
	out := []int{id}
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

// otherDisplayMayStart reports whether a stream start that failed with err
// may work for another display: the phone refused the display, not the
// stream (an app holding the camera, which no display changes) or the
// connection.
func otherDisplayMayStart(err error) bool {
	var ce *CoreDeviceError
	return errors.As(err, &ce) && ce.Code != errMediaInUse
}

// linkGone reports whether the tunnel the device was opened over stopped.
func (d *Device) linkGone() bool {
	d.lmu.Lock()
	l, resting, lost := d.l, d.resting, d.wakeLost
	d.lmu.Unlock()
	if lost != nil {
		return true
	}
	if resting || l == nil || l.tunnel == nil {
		return false
	}
	select {
	case <-l.tunnel.Done():
		return true
	default:
		return false
	}
}

// multiLocked reports whether the phone has several displays of its own:
// its reply lists them, or its model has two screens. Callers hold mu.
func (d *Device) multiLocked() bool {
	return d.two || several(d.dinfo.Displays)
}

// displayMovedLocked reports whether a phone with several displays now
// shows another one than the running stream was started for: it was folded
// or unfolded, and the stream must start again on the display now in use.
// A display that says it is off is not moved to: the phone is asleep, and
// its stream starts again when one lights up. Callers hold mu.
func (d *Device) displayMovedLocked() bool {
	return d.m != nil && d.multiLocked() && d.want != "" && d.streamFor != "" && d.want != d.streamFor && d.wantLit >= 0
}

// displayMoved is displayMovedLocked for callers that do not hold mu.
func (d *Device) displayMoved() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.displayMovedLocked()
}

// live returns the running stream and HID session. It starts the stream
// when none runs (the first view or input since the device opened or the
// stream went idle, or the phone stopped it) and reconnects HID if that
// connection dropped. A start fails for restartBackoff after one failed;
// one the phone refused because an app uses the camera or microphone fails
// with the driver.SetupMediaInUse step (mediainuse.go).
func (d *Device) live(ctx context.Context) (*media, *hidSession, error) {
	d.mu.Lock()
	closed, m, h, moved := d.closed, d.m, d.hid, d.displayMovedLocked()
	d.mu.Unlock()
	if closed {
		return nil, nil, fmt.Errorf("device closed: %w", driver.ErrOffline)
	}
	l := d.link() // wakes a resting phone
	if l.tunnel != nil {
		select {
		case <-l.tunnel.Done():
			if d.linkGone() {
				return nil, nil, fmt.Errorf("%v: %w", l.tunnel.Err(), driver.ErrOffline)
			}
			return nil, nil, fmt.Errorf("%v", l.tunnel.Err())
		default:
		}
	}
	if m != nil && !m.stopped.Load() && h != nil && h.alive() && !moved {
		return m, h, nil
	}
	d.restartMu.Lock()
	defer d.restartMu.Unlock()
	d.mu.Lock()
	closed, m, h, moved = d.closed, d.m, d.hid, d.displayMovedLocked()
	from, to, toID := d.streamOn, d.want, d.wantID
	d.mu.Unlock()
	if closed {
		return nil, nil, fmt.Errorf("device closed: %w", driver.ErrOffline)
	}
	if moved {
		d.log.Info("iphone: the phone switched displays", "device", d.info.ID, "from", from, "to", to, "toID", toID)
	} else if m != nil && !m.stopped.Load() {
		if h != nil && h.alive() {
			return m, h, nil // another caller fixed it
		}
		// The stream runs but the HID connection dropped: reconnect it.
		nh, err := newHIDSession(d.link().entry)
		if err != nil {
			return nil, nil, err
		}
		d.mu.Lock()
		d.hid = nh
		d.mu.Unlock()
		if h != nil {
			h.Close()
		}
		return m, nh, nil
	}
	if time.Since(d.restartFailedAt) < restartBackoff {
		return nil, nil, fmt.Errorf("video stream: %w", d.restartErr)
	}
	if err := d.restartMedia(ctx); err != nil {
		err = mediaInUseStep(err)
		d.restartFailedAt, d.restartErr = time.Now(), err
		return nil, nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.m, d.hid, nil
}

// Info implements driver.Device.
func (d *Device) Info() driver.Info { return d.info }

// gone wraps err as driver.ErrOffline once the connection the device was
// opened over is gone: its tunnel stopped, as it does when the cable is
// pulled or the phone leaves the network. Calls then fail in many ways (a
// lockdown connection refused, a service that does not answer); the
// gateway reads driver.ErrOffline as the phone having dropped, and opens it
// again over the connection it is on now.
func (d *Device) gone(err error) error {
	if err == nil || errors.Is(err, driver.ErrOffline) {
		return err
	}
	if d.linkGone() {
		return fmt.Errorf("%v: %w", err, driver.ErrOffline)
	}
	return err
}

// Stream implements driver.Device. Each call returns a new view of the
// device's stream that starts at the next keyframe. Closing the view does
// not stop the device's stream, which HID input needs; it stops once no
// view is open and Pinky sends no input for a while (see idle.go).
func (d *Device) Stream(ctx context.Context, _ driver.StreamOptions) (driver.Stream, error) {
	d.watch() // before the stream is looked at: an idle stop must not race this view
	m, _, err := d.live(ctx)
	if err != nil {
		d.unwatch()
		return nil, err
	}
	return &watchedStream{mediaStream: &mediaStream{m: m, s: m.subscribe()}, d: d}, nil
}

// StreamStats reports the stream's counters, for diagnostics.
func (d *Device) StreamStats() (MediaStats, bool) {
	d.mu.Lock()
	m := d.m
	d.mu.Unlock()
	if m == nil {
		return MediaStats{}, false
	}
	s := m.snapshot()
	w, h := m.size()
	return MediaStats{
		Width: w, Height: h, Packets: s.Packets, Bytes: s.Bytes, Frames: s.Frames,
		KeyFrames: s.KeyFrames, Lost: s.Lost, Dropped: s.Dropped, KeyRequests: s.FIRs,
		Since: m.started, Delay: s.SRDelay, DelayKnown: s.SRDelaySet,
	}, true
}

// MediaStats are a stream's counters since it started.
type MediaStats struct {
	Width, Height int
	Packets       int
	Bytes         int64
	Frames        int
	KeyFrames     int
	Lost          int
	Dropped       int
	KeyRequests   int
	Since         time.Time
	// Delay is the one-way delay estimated from RTCP sender reports. It
	// assumes the phone's and the computer's clocks agree.
	Delay      time.Duration
	DelayKnown bool
}

// screen returns the screen the right way up, as the phone last described
// it: Pinky's coordinates (see screenInfo). While that description is in
// doubt, it is the screen the app in front fills (turndoubt.go).
func (d *Device) screen() screenInfo {
	d.mu.Lock()
	defer d.mu.Unlock()
	return uprightIn(d.scr, d.doubt)
}

// display returns the main display as the phone last described it, in the
// display's own frame.
func (d *Device) display() screenInfo {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.scr
}

// hasDisplayInfo reports whether the phone describes its display
// (CoreDevice's display info, iOS 27); below iOS 27 Pinky knows the screen
// from screenshots alone.
func (d *Device) hasDisplayInfo() bool {
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	return d.hasInfo
}

// infoSvc returns the display info service, connecting it again after the
// phone rested; nil below iOS 27, where there is none, and when it does not
// connect.
func (d *Device) infoSvc() *cdService {
	svc, _ := d.infoService()
	return svc
}

// infoService is infoSvc with the reason when there is no service.
func (d *Device) infoService() (*cdService, error) {
	d.svcMu.Lock()
	svc, has := d.info2, d.hasInfo
	d.svcMu.Unlock()
	if svc != nil {
		return svc, nil
	}
	if !has {
		return nil, fmt.Errorf("display info: %w", driver.ErrOffline)
	}
	l := d.link()
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	if d.info2 == nil {
		s, err := dialCoreDevice(l.entry, deviceInfoService)
		if err != nil {
			return nil, fmt.Errorf("display info: %w", err)
		}
		d.info2 = s
	}
	return d.info2, nil
}

// orientFresh is how long a read of the display's orientation is trusted:
// the person may turn the device at any time, and a read costs one
// request (about 12 ms over USB).
const orientFresh = time.Second

// readDisplayNow reads the main display again and keeps what it says: its
// orientation above all, which the video's packets carry from then on, and
// on a foldable which display is in use. A read that fails returns the
// last one, and goes to the log (noteReadFailed): its callers go on with
// that one.
func (d *Device) readDisplayNow(ctx context.Context) (screenInfo, error) {
	d.mu.Lock()
	keep := d.want
	d.mu.Unlock()
	read := d.readInfo
	if read == nil {
		read = d.readInfoNow
	}
	di, err := read(ctx, keep)
	if err != nil {
		d.noteReadFailed(err, di.out)
		return d.display(), err
	}
	d.noteReadWorked()
	return d.noteDisplays(di), nil
}

// readInfoNow reads the phone's displays from its display info service;
// keep is as parseDisplayInfo takes it. A reply it cannot read comes back
// with the error, in displayInfo.out.
func (d *Device) readInfoNow(ctx context.Context, keep string) (displayInfo, error) {
	svc, err := d.infoService()
	if err != nil {
		return displayInfo{}, err
	}
	di, err := readDisplayInfo(ctx, svc, keep)
	if err != nil && isClosedErr(err) && ctx.Err() == nil {
		// The phone closed the connection (it locked, or a long session
		// went quiet); the failed request dropped it, so this dials again.
		di, err = readDisplayInfo(ctx, svc, keep)
	}
	return di, err
}

// noteDisplays keeps a fresh description of the phone's displays and
// returns the one Pinky shows. While the stream shows another listed
// display than the one chosen, because the chosen one gave no picture,
// that is the one Pinky shows; when the phone moves to another display (it
// was folded or unfolded), the next live restarts the stream on it.
func (d *Device) noteDisplays(di displayInfo) screenInfo {
	d.mu.Lock()
	si := di.Screen
	d.want, d.wantID, d.wantLit = si.Key, si.DisplayID, si.Lit
	if si.Lit == 0 && (si.Backlight == backlightOff || si.Backlight == backlightAlwaysOn) {
		d.wantLit = -1 // the phone's backlight (iOS 27.2 says it next to the displays)
	}
	if d.m != nil && d.streamShows != "" {
		switch d.want {
		case d.streamFor:
			if s, ok := di.screenOfKey(d.streamShows); ok {
				si = s
			}
		case d.streamShows:
			d.streamFor = d.want // moved to the display the stream already shows
		}
	}
	d.dinfo = di
	d.scr, d.scrAt = si, time.Now()
	// A doubt is about one reading of the display info (turndoubt.go): the
	// phone saying another orientation, or of another display, ends it.
	var ended *turnDoubt
	if d.doubt != nil && !d.doubt.holds(si) {
		ended, d.doubt = d.doubt, nil
	}
	m := d.m
	d.mu.Unlock()
	if ended != nil {
		d.loggedDoubtEnd(ended, fmt.Sprintf("the phone now says %s of display [%s]", orNone(si.Orientation), si.Key))
	}
	if m != nil {
		m.setTurn(si.turn())
	}
	return si
}

// freshDisplay returns the main display, read again when the last read is
// older than orientFresh. A failed read keeps the last one.
func (d *Device) freshDisplay(ctx context.Context) screenInfo {
	d.mu.Lock()
	si, at := d.scr, d.scrAt
	d.mu.Unlock()
	if time.Since(at) < orientFresh {
		return si
	}
	si, _ = d.readDisplayNow(ctx)
	return si
}

// panel maps a screen pixel, the right way up, to the touch panel's
// 0..65535 range, which is in the frame of the device held the usual way
// up (see screenInfo).
func (d *Device) panel(p screen.Point) (uint16, uint16) {
	return panelPoint(p, d.display())
}

// panelPoint maps a point of the upright screen si describes to the touch
// panel.
func panelPoint(p screen.Point, si screenInfo) (uint16, uint16) {
	// PINKY_IOS_TOUCH_RAW=1 (debugging only) takes the point as panel units, 0..65535 on each axis, with no turn
	// or scaling: for measuring how a touchscreen's axes map to a display.
	if os.Getenv("PINKY_IOS_TOUCH_RAW") == "1" {
		return uint16(max(0, min(p.X, 65535))), uint16(max(0, min(p.Y, 65535)))
	}
	u := si.upright()
	if u.Width <= 0 || u.Height <= 0 {
		return 0, 0
	}
	p.X = max(0, min(p.X, u.Width-1))
	p.Y = max(0, min(p.Y, u.Height-1))
	turn := si.touchTurn()
	if q, ok := touchTurnOverride(); ok {
		turn = q
	}
	back := turn.inverse()
	t := turnPoint(p, u.Width, u.Height, back)
	tw, th := turnSize(u.Width, u.Height, back)
	return scaleAxis(t.X, tw), scaleAxis(t.Y, th)
}

func scaleAxis(v, size int) uint16 {
	if size <= 0 {
		return 0
	}
	if v < 0 {
		v = 0
	}
	if v >= size {
		v = size - 1
	}
	return uint16((2*v + 1) * 65536 / (2 * size))
}

// waitInput blocks until the stream has been up long enough for input.
func (d *Device) waitInput(ctx context.Context) (*hidSession, error) {
	_, h, err := d.live(ctx)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	at := d.inputAt
	d.mu.Unlock()
	if wait := time.Until(at); wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	d.markInput()
	h.useSurface(touchSurface(d.display()))
	return h, nil
}

// markInput records that Pinky is about to change the screen.
func (d *Device) markInput() { d.lastInput.Store(time.Now().UnixNano()) }

// markLaunched records that the phone answered a launch of an app, or
// failed to: until the app is up, the screen shows how the app last looked,
// which its picture cannot tell from the app at rest (pictureLaunch).
func (d *Device) markLaunched() { d.lastLaunch.Store(time.Now().UnixNano()) }

// lastInputAt is when Pinky last sent input or launched an app.
func (d *Device) lastInputAt() time.Time {
	if n := d.lastInput.Load(); n != 0 {
		return time.Unix(0, n)
	}
	return time.Time{}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Tap implements driver.Device. A double or triple tap (opt.Count) goes
// out as one gesture: one read of the display, then each tap's touch
// down and up, driver.MultiTapGap apart, as the person's finger would
// (GitHub issue #374: Type to Siri opens on a double tap at the bottom of
// the screen, which two Taps a second apart are not).
func (d *Device) Tap(ctx context.Context, p screen.Point, opt driver.TapOptions) error {
	if opt.LongPress && opt.Taps() > 1 {
		return errors.New("a long press taps once")
	}
	if opt.LongPress {
		return d.gesture(ctx, []screen.Point{p}, 800*time.Millisecond)
	}
	return d.strokes(ctx, tapStrokes(p, opt.Taps()), driver.MultiTapGap, nil)
}

// tapStrokes are n taps at p, each held driver.MultiTapHold.
func tapStrokes(p screen.Point, n int) [][]driver.DragStep {
	out := make([][]driver.DragStep, n)
	for i := range out {
		out[i] = []driver.DragStep{{P: p}, {Wait: driver.MultiTapHold, P: p}}
	}
	return out
}

// swipeRest is how long a swipe's finger rests at its end before it lifts.
// iOS takes the finger's speed when it lifts for a fling: a swipe lifted
// while still moving carried the Settings list past a whole screen (GitHub
// issue #148), while one that stops first moves the content only as far as
// the finger went. The mirror's wheel rests 120 ms for the same reason
// (ui/mirrorwheel.go).
const swipeRest = 150 * time.Millisecond

// Swipe implements driver.Device. The finger eases in and out along the
// line and rests at to before it lifts, so the content moves by about the
// swipe's length and nothing flings on: an agent that swipes and reads
// sees every row. A swipe from the edge of the screen toward its middle
// is a system gesture (Home from the bottom, back from the left, the
// Notification Center from the top), which iOS takes only at speed, so
// it is lifted still moving, as fling does, and only from the edge
// itself, so it starts there (edgeStart).
func (d *Device) Swipe(ctx context.Context, from, to screen.Point, dur time.Duration) error {
	s := d.freshDisplay(ctx).upright()
	return d.gestureSteps(ctx, swipeSteps(from, to, dur, s.Width, s.Height), nil)
}

// fling swipes along a straight line at a steady speed and lifts the
// finger still moving, so the content flings on: the system gestures
// (Home, back, the passcode pad) that need speed.
func (d *Device) fling(ctx context.Context, from, to screen.Point, dur time.Duration) error {
	return d.gesture(ctx, swipePath(from, to, dur), 10*time.Millisecond)
}

// swipeSteps is the finger's path for Swipe on a screen of w by h pixels
// (0 when unknown): eased in and out and resting swipeRest at to, or a
// fling's steady line for a swipe from the screen's edge, which starts on
// the edge's last row or column (edgeStart).
func swipeSteps(from, to screen.Point, dur time.Duration, w, h int) []driver.DragStep {
	if dur <= 0 {
		dur = 300 * time.Millisecond
	}
	if edgeSwipe(from, to, w, h) {
		path := swipePath(edgeStart(from, to, w, h), to, dur)
		steps := make([]driver.DragStep, 0, len(path))
		steps = append(steps, driver.DragStep{P: path[0]})
		for _, p := range path[1:] {
			steps = append(steps, driver.DragStep{Wait: 10 * time.Millisecond, P: p})
		}
		return steps
	}
	g := driver.Drag{From: from, Stops: []driver.DragStop{{Point: to, Move: dur, Pause: swipeRest}}}
	return g.Steps(10 * time.Millisecond)
}

// edgeSwipe reports whether a swipe starts within a fiftieth of the
// screen of one of its edges and moves away from it: a system gesture. From
// the left, one that moves mostly sideways may start within a thirty-sixth
// of an iPhone screen's shorter side, about 12 points (leftBand):
// agents start a swipe back at x 30 or so (GitHub issue #470).
func edgeSwipe(from, to screen.Point, w, h int) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	mx, my := max(w/50, 1), max(h/50, 1)
	return (from.Y >= h-my && to.Y < from.Y) || (from.Y < my && to.Y > from.Y) ||
		(from.X < leftBand(from, to, w, h) && to.X > from.X) || (from.X >= w-mx && to.X < from.X)
}

// leftBand is how wide the left edge is for a swipe from from to to. An
// iPad's screen, less than 1.6 times as long as wide, keeps the fiftieth,
// which is wide enough there.
func leftBand(from, to screen.Point, w, h int) int {
	band := max(w/50, 1)
	if dy := to.Y - from.Y; to.X-from.X > max(dy, -dy) && max(w, h)*10 >= min(w, h)*16 {
		band = max(band, min(w, h)/36)
	}
	return band
}

// edgeStart moves the start of an edge swipe (edgeSwipe) onto the edge it
// leaves: x 0 from the left, w-1 from the right, h-1 from the bottom. A
// swipe a few pixels in did not go home or back on an iPhone 11 with iOS
// 27.3 (GitHub issue #380, (414,1790) of 828x1792 and (1,900), (5,900):
// the app scrolled instead), while Back (x 0) and Home's swipe and the
// lock screen's (h-1) work. A swipe from the top keeps its start: one
// 5 px down opened the Notification Center in that report. In a corner it
// takes the edge the swipe moves farther away from.
func edgeStart(from, to screen.Point, w, h int) screen.Point {
	if w <= 0 || h <= 0 {
		return from
	}
	mx, my := max(w/50, 1), max(h/50, 1)
	p, best := from, 0
	if from.Y >= h-my && from.Y-to.Y > best {
		p, best = screen.Point{X: from.X, Y: h - 1}, from.Y-to.Y
	}
	if from.Y < my && to.Y-from.Y > best {
		p, best = from, to.Y-from.Y // the top: as given
	}
	if from.X < leftBand(from, to, w, h) && to.X-from.X > best {
		p, best = screen.Point{X: 0, Y: from.Y}, to.X-from.X
	}
	if from.X >= w-mx && from.X-to.X > best {
		p = screen.Point{X: w - 1, Y: from.Y}
	}
	return p
}

// swipePath is a straight line from from to to, one point per 10 ms.
func swipePath(from, to screen.Point, dur time.Duration) []screen.Point {
	if dur <= 0 {
		dur = 300 * time.Millisecond
	}
	n := int(dur / (10 * time.Millisecond))
	if n < 2 {
		n = 2
	}
	path := make([]screen.Point, 0, n+1)
	for i := 0; i <= n; i++ {
		path = append(path, screen.Point{
			X: from.X + (to.X-from.X)*i/n,
			Y: from.Y + (to.Y-from.Y)*i/n,
		})
	}
	return path
}

// gesture puts a finger down at path[0], moves it along the path with gap
// between reports, and lifts it at the end. A one-point path is a tap held
// for gap. The finger always comes up, even when ctx ends mid-gesture.
func (d *Device) gesture(ctx context.Context, path []screen.Point, gap time.Duration) error {
	return d.gestureHook(ctx, path, gap, nil)
}

// gestureHook is gesture with a callback right after the finger goes down.
func (d *Device) gestureHook(ctx context.Context, path []screen.Point, gap time.Duration, onDown func()) error {
	steps := make([]driver.DragStep, 0, len(path)+1)
	steps = append(steps, driver.DragStep{P: path[0]})
	if len(path) == 1 {
		steps = append(steps, driver.DragStep{Wait: gap, P: path[0]})
	}
	for _, p := range path[1:] {
		steps = append(steps, driver.DragStep{Wait: gap, P: p})
	}
	return d.gestureSteps(ctx, steps, onDown)
}

// Drag implements driver.Dragger: the finger moves in reports 10 ms apart
// and rests without reporting.
func (d *Device) Drag(ctx context.Context, g driver.Drag) error {
	return d.gestureSteps(ctx, g.Steps(10*time.Millisecond), nil)
}

// gestureSteps puts a finger down at steps[0], then waits each step's Wait
// and moves the finger to its point (a step that stays put only waits),
// and lifts it at the last. The finger always comes up, even when ctx
// ends mid-gesture.
func (d *Device) gestureSteps(ctx context.Context, steps []driver.DragStep, onDown func()) error {
	return d.strokes(ctx, [][]driver.DragStep{steps}, 0, onDown)
}

// strokes is gestureSteps for a gesture whose finger lifts between
// strokes, as a double tap's does: it goes down at each stroke's first
// step, follows its steps, and lifts at its last, then rests apart before
// the next. All of it maps through one read of the display and goes out
// under one hold of inputMu, so nothing else comes between the strokes.
// onDown runs once, after the first stroke's finger went down. The finger
// always comes up, even when ctx ends mid-gesture, and no stroke starts
// after that.
func (d *Device) strokes(ctx context.Context, strokes [][]driver.DragStep, apart time.Duration, onDown func()) error {
	d.inputMu.Lock()
	defer d.inputMu.Unlock()
	return d.strokesLocked(ctx, strokes, apart, onDown)
}

// strokesLocked is strokes for a caller that holds inputMu already, such
// as Type giving a field its focus back (refocus.go).
func (d *Device) strokesLocked(ctx context.Context, strokes [][]driver.DragStep, apart time.Duration, onDown func()) error {
	// The whole gesture maps through one description of the screen, read
	// fresh: the person may have turned the device since the last one, or
	// folded it, which waitInput then follows to the display in use.
	d.freshDisplay(ctx)
	// Nothing goes out while that description is in doubt (turndoubt.go).
	if err := d.turnKnown(ctx); err != nil {
		return err
	}
	h, err := d.waitInput(ctx)
	if err != nil {
		return err
	}
	// A finger the person left down on the mirror (its touch-up never came)
	// would turn this gesture into a drag from there.
	if err := h.liftHeld(); err != nil {
		return err
	}
	// On a phone with several displays: whether the touches before this
	// one showed on the display in use (multiinput.go).
	unseen := d.inputUnseen()
	si := d.freshDisplay(ctx)
	if d.turnInDoubt() {
		return turnUnknownError{} // a read began to doubt it meanwhile
	}
	// Read again: a fold since waitInput moves the gesture to the other screen.
	h.useSurface(touchSurface(si))
	for i, steps := range strokes {
		if i > 0 {
			if err := sleepCtx(ctx, apart); err != nil {
				return err
			}
		}
		if err := d.stroke(ctx, h, si, steps, i == 0, onDown); err != nil {
			return err
		}
		onDown = nil
	}
	return unseen
}

// stroke sends one stroke of strokes: the finger down at steps[0], along
// the rest, and up at the last, even when ctx ends on the way. The first
// stroke's touch is the gesture's, which a phone with several displays
// checks the picture after (watchEcho): a double tap's later taps may
// change nothing on their own.
func (d *Device) stroke(ctx context.Context, h *hidSession, si screenInfo, steps []driver.DragStep, first bool, onDown func()) error {
	x, y := panelPoint(steps[0].P, si)
	sent := time.Now()
	if err := h.touchAt(true, x, y); err != nil {
		return err
	}
	if first {
		defer d.watchEcho("touch", sent, x, y)
	}
	if onDown != nil {
		onDown()
	}
	var gerr error
	for _, st := range steps[1:] {
		if gerr = sleepCtx(ctx, st.Wait); gerr != nil {
			break
		}
		nx, ny := panelPoint(st.P, si)
		if nx == x && ny == y {
			continue
		}
		x, y = nx, ny
		if gerr = h.touchAt(true, x, y); gerr != nil {
			break
		}
	}
	if err := h.touchAt(false, x, y); err != nil {
		return errors.Join(gerr, err)
	}
	return gerr
}

// videoSize is the size of the stream's picture, or 0, 0 before its first
// parameter sets.
func (d *Device) videoSize() (int, int) {
	d.mu.Lock()
	m := d.m
	d.mu.Unlock()
	if m == nil {
		return 0, 0
	}
	return m.size()
}

// fromVideo converts a point in the stream's picture to the display's
// pixels, in the display's own frame (the video is in it, whatever way the
// device is turned; see screenInfo). The phone puts its screen at 1:1 in
// the picture's top-left corner and pads the rest with black: 1125x2436
// inside 1136x2464 on the 13 mini, 2388x1668 inside 2400x1680 on an iPad
// Pro, measured by matching decoded frames against screenshots. So a point
// keeps its coordinates, and one in the padding ends up on the screen's edge
// (panel clamps it). A picture smaller than the screen would mean the phone scaled
// its screen down to fit, which no tested phone did; the point is then
// scaled back up, assuming a uniform fit in the top-left corner.
func fromVideo(p screen.Point, vw, vh, sw, sh int) screen.Point {
	if vw <= 0 || vh <= 0 || sw <= 0 || sh <= 0 || (vw >= sw && vh >= sh) {
		return p
	}
	c := min(float64(vw)/float64(sw), float64(vh)/float64(sh))
	return screen.Point{X: int(math.Round(float64(p.X) / c)), Y: int(math.Round(float64(p.Y) / c))}
}

// Touch implements driver.Toucher: raw touches for the person's drags on
// the mirror, at points in the stream's picture as the phone sends it, in
// the display's own frame (see fromVideo); the mirror turns the picture
// upright for the person (driver.Packet.Turn) and its points back. A move
// without a down is ignored.
func (d *Device) Touch(ctx context.Context, a driver.TouchAction, p screen.Point) error {
	d.inputMu.Lock()
	defer d.inputMu.Unlock()
	h, err := d.waitInput(ctx)
	if err != nil {
		return err
	}
	s := d.display()
	vw, vh := d.videoSize()
	native := fromVideo(p, vw, vh, s.Width, s.Height)
	native.X = max(0, min(native.X, s.Width-1))
	native.Y = max(0, min(native.Y, s.Height-1))
	// The display's frame turned by the interface's turn is the upright
	// screen panelPoint takes.
	x, y := panelPoint(turnPoint(native, s.Width, s.Height, s.turn()), s)
	switch a {
	case driver.TouchDown:
		return h.touchAt(true, x, y)
	case driver.TouchMove:
		h.mu.Lock()
		down := h.down
		h.mu.Unlock()
		if !down {
			return nil
		}
		return h.touchAt(true, x, y)
	case driver.TouchUp:
		up := time.Now()
		err := h.touchAt(false, x, y)
		if err == nil {
			d.watchEcho("mirror touch", up, x, y)
		}
		return err
	}
	return fmt.Errorf("touch action %q: %w", a, driver.ErrUnsupported)
}

// Close implements driver.Device. It lifts any held finger, stops the
// stream on the device, says goodbye to remoteAXService (raxSession.Close)
// and closes the tunnel.
func (d *Device) Close() error {
	if d.closes != nil {
		if end, ok := d.closes.add(); ok {
			defer end()
		}
	}
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	if d.done != nil {
		close(d.done)
	}
	d.mu.Unlock()
	// A restart in flight sees closed and stops its own stream; wait for it.
	d.restartMu.Lock()
	d.mu.Lock()
	m, h := d.m, d.hid
	d.m, d.hid = nil, nil
	d.mu.Unlock()
	d.restartMu.Unlock()
	var errs []error
	if h != nil {
		errs = append(errs, h.Close())
	}
	if m != nil {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		errs = append(errs, m.stop(c))
		cancel()
	}
	d.shotMu.Lock() // after a screenshot under way
	if d.shot != nil {
		d.shot.Close()
	}
	if d.inst != nil {
		d.inst.Close()
	}
	d.shotMu.Unlock()
	d.svcMu.Lock()
	if d.info2 != nil {
		d.info2.Close()
	}
	if d.pb != nil {
		d.pb.Close()
	}
	d.svcMu.Unlock()
	// After svcMu, so an inspector's dial under way has published its
	// session; a remoteAXService dial that ends later finds closed set.
	d.axMu.Lock()
	ax, rax := d.ax, d.rax
	d.ax, d.rax = nil, nil
	d.axMu.Unlock()
	if ax != nil {
		ax.Close()
	}
	if rax != nil {
		rax.Close() // waits for the phone's goodbye, so not under axMu
	}
	if s := d.procs.take(true); s != nil {
		s.Close()
	}
	d.logs.stopAll()
	errs = append(errs, d.cur().Close())
	return errors.Join(errs...)
}

var (
	_ driver.Toucher = (*Device)(nil)
)

var (
	_ driver.Device       = (*Device)(nil)
	_ driver.LockReporter = (*Device)(nil)
)
