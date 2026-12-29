// Package driver defines what a platform driver provides: device discovery,
// observation, input and a video stream. The gateway never branches on the
// platform; it only talks to these interfaces.
package driver

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/screen"
)

// Platform is a phone platform.
type Platform string

// Platforms.
const (
	Android Platform = "android"
	IOS     Platform = "ios"
	Windows Platform = "windows"
)

// State is a device's connection state.
type State string

// Device states.
const (
	StateOnline       State = "online"
	StateOffline      State = "offline"
	StateUnauthorized State = "unauthorized" // the phone has not trusted this computer yet
	StateNeedsSetup   State = "needs_setup"  // e.g. Developer Mode off; Detail says what to do
)

// Info describes a device.
type Info struct {
	ID         string // adb serial or iOS UDID; stable across reconnects
	Platform   Platform
	Name       string // "Pixel 9", or the name the owner gave the iPhone
	Model      string
	OSVersion  string
	Connection string // "usb" or "wifi"
	Backend    string // "scrcpy", "coredevice", "wda", "mirroring", "fake"
	State      State
	Detail     string // a plain sentence when State is not online
	// Setup names the step a phone that is not online waits for, one of
	// the Setup constants, so a client can walk the person through it in
	// its own words; "" when the driver does not say. Detail says the same
	// in a sentence.
	Setup string
	// HelperExpires is when the app the phone is driven through stops
	// starting because the provisioning profile it was signed with runs
	// out: iPhones driven through the WebDriverAgent helper, whose profile
	// lasts 7 days with a free Apple ID and a year with a paid developer
	// account. Zero when unknown, and for phones driven another way.
	// Clients remind the person HelperReminder before; once it has passed
	// the phone needs setup, with SetupInstallHelper.
	HelperExpires time.Time `json:",omitzero"`
	// Via says how a phone connected over the network ("wifi") is reached
	// when that is not the local network: ViaTailscale through Tailscale;
	// "" on the computer's own network or by cable.
	Via string
	// DiskImage is the developer disk image a phone waiting with
	// SetupDiskImageRefused was refused; nil otherwise.
	DiskImage *DiskImage `json:",omitempty"`
	// WiFi is what the provider knows of reaching an iPhone or iPad over
	// Wi-Fi, for its checkup and diagnostics; zero for other phones.
	WiFi WiFiConnection `json:",omitzero"`
	// Virtual marks a phone that runs on this computer: an iOS Simulator
	// or an Android emulator (VirtualLauncher). Its Connection is "usb",
	// as for a phone on a cable.
	Virtual bool `json:",omitempty"`
	// VirtualID is the VirtualPhone.ID a virtual phone runs as, to start
	// it again from its page while it is offline; "" when not known.
	VirtualID string `json:",omitempty"`
	// Unread: the phone could not say its name, such as one adb lists as
	// offline or waiting to be allowed. Name and Model are only what its
	// connection says (adb's serial, its model code), and the gateway
	// keeps the ones it knows the phone by.
	Unread bool `json:",omitempty"`
}

// WiFiConnection is what an iPhone's provider knows of its Wi-Fi connection:
// whether the phone allows this computer to reach it over Wi-Fi (Finder's
// "Show this iPhone when on Wi-Fi", Xcode's "Connect via network", the
// lockdown value EnableWifiConnections), who turned that on, and whether
// this computer lists it over the network now.
type WiFiConnection struct {
	// Connections is one of the WiFiConnections values; "" when the driver
	// does not tell.
	Connections string
	// Detail says, in English, why turning them on failed or why Pinky did
	// not look.
	Detail string `json:",omitempty"`
	// Seen: this computer lists the phone over the network now.
	Seen bool `json:",omitempty"`
}

// WiFiConnection.Connections values.
const (
	WiFiConnectionsOn       = "on"        // they are on: listed over the network, or read so on a cable
	WiFiConnectionsTurnedOn = "turned_on" // Pinky turned them on when the phone was plugged in
	WiFiConnectionsFailed   = "failed"    // Pinky could not turn them on: Detail says why
	WiFiConnectionsOff      = "off"       // Pinky does not use phones over Wi-Fi (Settings › Phones), so it did not look
	WiFiConnectionsUnknown  = "unknown"   // not looked at: the phone does not trust this computer or did not answer (Detail), or was not plugged in since Pinky started
)

// DiskImage is a developer disk image on the computer (iPhones).
type DiskImage struct {
	Source  string // where it was found, one of the DiskImageFrom constants
	Build   string // the Xcode build it came with, such as "27B52"
	Version string // its version on the phone, such as "27.2.52.0"; "" for images older than Xcode 16
	Dir     string // its folder
}

// Where a developer disk image was found, in DiskImage.Source.
const (
	DiskImageFromXcode  = "xcode"  // installed by Xcode on this Mac
	DiskImageFromMirror = "mirror" // downloaded from the third-party mirror (DiskImageDownloader)
	DiskImageFromFolder = "pinky"  // put in Pinky's own folder
	DiskImageFromEnv    = "env"    // named by the PINKY_DDI environment variable
)

// Setup steps, in Info.Setup.
const (
	SetupTrust         = "trust"          // unlock the phone, tap Trust and enter its passcode
	SetupTrustRecord   = "trust_record"   // the phone trusts the computer, but Apple's device service cannot replace the pairing record it holds; Detail says how to let it
	SetupDeveloperMode = "developer_mode" // turn on Developer Mode, which restarts the phone
	SetupUnlock        = "unlock"         // unlock the phone so the computer can finish preparing it
	SetupPreparing     = "preparing"      // the computer is preparing the phone; nothing to do but wait
	SetupNoDiskImage   = "no_disk_image"  // the computer has no developer disk image; Detail says where to get one
	SetupDiskImage     = "disk_image"     // the developer disk image did not mount; Detail says why
	SetupUpdate        = "update"         // the phone's OS is too old for Pinky
	SetupWDAUSB        = "wda_usb"        // connect a pre-17.4 iPhone over USB
	SetupWDAExternal   = "wda_external"   // prepare or start WebDriverAgent outside Pinky
	SetupPasscode      = "passcode"       // enter the passcode where the phone asks for it: iOS does now and then before the WebDriverAgent helper may control it
	SetupConnection    = "connection"     // the connection chosen for the phone (Settings › Phones) does not work with it; Detail says why and what to choose
	// SetupSimulatorHelper: an iOS Simulator that Pinky cannot drive yet,
	// as building the WebDriverAgent helper for it with Xcode failed
	// (Xcode's license not agreed to, its iOS platform not installed, the
	// helper's source not downloaded). Detail says why. Pinky tries again
	// by itself, and at once when the person starts the Simulator again.
	SetupSimulatorHelper = "simulator_helper"
	// SetupDiskImageRefused: Apple's signing server would not sign the
	// developer disk image on the computer (Info.DiskImage) for the phone,
	// as it does with images it no longer signs, such as those of Xcode
	// before 27. Trying the same image again cannot help: the computer
	// needs a newer one, which the provider tries as soon as it is there.
	SetupDiskImageRefused = "disk_image_refused"
	// A phone reached over the network (WiFiSwitch, Tailnet) that is
	// offline: its adb stopped listening, as when it restarted (plug it in
	// once and turn its Wi-Fi connection on again), or it is not on the
	// network now (Pinky connects again by itself).
	SetupNetworkOff  = "network_off"
	SetupNetworkAway = "network_away"
	// SetupServerNoNetwork: an Android phone on the network that the
	// computer's adb server cannot reach, though Pinky reaches the phone: on
	// a Mac, a server without Local Network access, as one another program
	// started (and uses, else Pinky restarts it by itself). Restarting the
	// server (ServerRestarter) brings the phone back; Detail says whose
	// server it is and what else to check.
	SetupServerNoNetwork = "server_no_network"
	// SetupConfirmWiFi: the phone is reachable only over Wi-Fi and Pinky
	// has not used it, so it may not be the person's (a family member's
	// iPad once paired with this computer): the person says whether it is
	// theirs. Until then nothing is done on the phone (WiFiFinder).
	SetupConfirmWiFi = "confirm_wifi"
	// SetupConfirmNew: the phone is on a cable or on this computer (an
	// Android phone plugged in, an emulator another tool started), Pinky
	// has not used it, and the person turned adding new phones
	// automatically off (NewPhoneHolder): they choose Use or Ignore, as
	// for SetupConfirmWiFi. Until then nothing is done on the phone.
	SetupConfirmNew = "confirm_new"
	// SetupDeviceService: the computer's device service (usbmuxd on a Mac)
	// lost the phone on Wi-Fi: the phone is on the network, but the service
	// no longer lists it, and will not for up to an hour. Restarting the
	// service (DeviceServiceRestarter) brings it back.
	SetupDeviceService = "device_service"
	// SetupOwnHotspot: the computer is on the phone's own Personal Hotspot,
	// where its device service (usbmuxd on a Mac) does not reach the phone
	// over the network, though the phone is there. Restarting the service
	// does not help: a cable brings the phone back, or the computer and the
	// phone on the same other Wi-Fi network.
	SetupOwnHotspot = "own_hotspot"
	// SetupPhoneChanged: an Android phone reached over the network is not
	// the phone Pinky set up under its id: it lacks the identity mark
	// Pinky left on that phone (a phone that was reset, or another device
	// on the network that claims to be it). Nothing is done on it until
	// the person trusts it (PhoneTruster) or plugs the phone in.
	SetupPhoneChanged = "phone_changed"
	// SetupNotOnWiFi: an iPhone whose cable was just pulled, and whose
	// Wi-Fi connection is on, is not seen on Wi-Fi: neither the device
	// service lists it nor does the network show it (another network, one
	// that keeps devices apart, a VPN, asleep). Listed offline: it is not
	// connected, and no step on the computer brings it back.
	SetupNotOnWiFi = "not_on_wifi"
	// SetupMediaInUse: the phone is connected and ready, but iOS refuses
	// to mirror its screen while an app uses the camera or microphone (a
	// call or FaceTime, Camera, Voice Memos, a screen recording with the
	// microphone, dictation, a Mac using it as Continuity Camera). The
	// person ends the call or closes that app; Pinky connects by itself as
	// soon as the camera and microphone are free.
	SetupMediaInUse = "media_in_use"
)

// Provider discovers and opens the devices of one platform.
type Provider interface {
	Platform() Platform
	List(ctx context.Context) ([]Info, error)
	Open(ctx context.Context, id string) (Device, error)
}

// HostChecker is a Provider that needs software on the computer (usbmuxd
// for iPhones) and says when it is missing, since a provider without it
// lists no phones at all.
type HostChecker interface {
	// CheckHost reports what the computer lacks; the zero HostCheck means
	// nothing.
	CheckHost() HostCheck
}

// HostCheck is what HostChecker found missing.
type HostCheck struct {
	// Missing is a code clients put into words: "apple_devices" (Windows:
	// Apple's iPhone driver, from the Apple Devices app or iTunes),
	// "usbmuxd" (Linux: the usbmuxd package), "usbmuxd_stopped" (Linux:
	// installed, but not running; it starts when an iPhone is plugged in).
	// Android's: "adb" (no adb to start a server with), "adb_server" (no
	// server runs, and starting one failed), "adb_old" (the server is
	// older than protocol 41), "adb_no_network" (the server cannot reach
	// phones on the local network), "adb_restarts" (another program keeps
	// replacing the server), "adb_other_server" (another program's adb
	// server, on another port, holds a phone on a cable; Detail begins
	// "Another program's adb server, on port <port>,").
	Missing string
	Detail  string // the same in a sentence
}

// OpenChecker is a Provider that can tell why a phone it lists as online
// did not open, for the phone's checkup, which otherwise says only that the
// phone is not connected.
type OpenChecker interface {
	// OpenChecks returns checkup items about the phone's last open, which
	// failed: nil when it opened, was not tried or failed for a reason the
	// provider has no item for.
	OpenChecks(deviceID string) []Check
}

// VirtualLauncher is a Provider that lists the virtual phones this computer
// has (iOS Simulators, Android emulators) and starts and stops them. Only
// the person does that, from the client: agents get no tool for it. A
// virtual phone that runs is listed by List like any phone, with
// Info.Virtual.
type VirtualLauncher interface {
	VirtualPhones(ctx context.Context) (VirtualPhones, error)
	// StartVirtual starts a virtual phone by its VirtualPhone.ID and
	// returns once it started; it may still be booting.
	StartVirtual(ctx context.Context, id string) error
	// StopVirtual shuts a running virtual phone down.
	StopVirtual(ctx context.Context, id string) error
}

// VirtualPhones is what a VirtualLauncher found.
type VirtualPhones struct {
	Platform Platform
	Phones   []VirtualPhone
	// Missing is a code clients put into words when the computer lacks
	// what the platform's virtual phones need: "xcode" (no Xcode, or its
	// command line tools selected instead), "android_sdk" (no Android SDK
	// found), "emulator" (an SDK without its emulator). "" when nothing is
	// missing; there may still be no phones, as before any is created.
	Missing string
	Detail  string // the same in a sentence
	// Where says where the tools were found: the Xcode or the Android SDK
	// folder.
	Where string
}

// VirtualPhone is one virtual phone: an iOS Simulator device, or an
// Android Virtual Device.
type VirtualPhone struct {
	ID        string // the Simulator's UDID, or the AVD's name
	Name      string // the name the person gave it
	Model     string // the device it is made as: "iPhone 17", "Pixel 9"
	OSVersion string // "26.5", "16"
	Running   bool
	// DeviceID is its phone's ID while it runs (Info.ID): the Simulator's
	// UDID, or the emulator's adb serial; "" when it is not running.
	DeviceID string
	// Starting says it is booting; DeviceID may not be listed yet.
	Starting bool
	// Failed says why it quit while it was starting, as an emulator that
	// crashed while it booted; "" otherwise, and once it runs or starts
	// again.
	Failed string `json:",omitempty"`
	// Unavailable says why it cannot start, as when its system image or
	// its runtime is missing; "" when it can.
	Unavailable string
}

// Device is an open, long-lived session with one phone. Methods must be safe
// to call from several goroutines; implementations serialize as needed.
type Device interface {
	Info() Info
	// Observe reads the current screen. Refs are assigned by the gateway.
	Observe(ctx context.Context, opt ObserveOptions) (*screen.Screen, error)
	// Screenshot returns the screen in the same pixel space as Observe.
	Screenshot(ctx context.Context) (image.Image, error)
	Tap(ctx context.Context, p screen.Point, opt TapOptions) error
	Swipe(ctx context.Context, from, to screen.Point, dur time.Duration) error
	// Type enters text into the focused field.
	Type(ctx context.Context, text string, opt TypeOptions) error
	Key(ctx context.Context, k Key) error
	// Launch starts an app by package name, bundle id or display name.
	Launch(ctx context.Context, app string) error
	Apps(ctx context.Context) ([]App, error)
	// Stream starts the live video stream. One stream per device at a time.
	Stream(ctx context.Context, opt StreamOptions) (Stream, error)
	Close() error
}

// ObserveOptions tune Observe.
type ObserveOptions struct {
	// OCR asks the driver to add OCR elements for areas the tree misses.
	// A driver may find that its tree misses nothing and read no pixels:
	// Android reads by OCR only where the tree is empty or sparse over a
	// web view or a canvas, unless OCRAll is set as well.
	OCR bool
	// OCRAll, with OCR, asks for OCR elements for all the text the tree
	// does not show, however complete the tree looks: the agent asked for
	// the screen's text, or the gateway checks the text under a finger.
	// Drivers that read every OCR read this way (iOS) ignore it.
	OCRAll bool
	// Frame, when set, returns a picture of the screen decoded from its
	// live video, which the gateway shares with the mirror. A driver may
	// read OCR's text from it where its own screenshots are slow (an
	// iPhone over Wi-Fi: about 5 s a screenshot; an Android background
	// display, which has none); nil means none.
	Frame func(ctx context.Context) (image.Image, error)
	// MayCapture, when set, reports whether the driver may capture the
	// screen it read, as a screenshot or a frame of the video kept in
	// memory only, to read its text by OCR: not of a locked phone, nor of
	// a blocked app unless the person allowed it for the task. The
	// picture must not outlive the read: no file, no cache. A driver asks
	// it with the screen as read, before it captures, and adds no OCR
	// elements when it may not: Android once it has the tree, iOS as soon
	// as it knows the app in front and the lock state, which it asks again
	// with the screen it returns. The gateway sets it on every read, also
	// without OCR: the iOS inspector path takes a picture to place the
	// tree's elements. nil means it may.
	MayCapture func(s *screen.Screen) bool
}

// TapOptions tune Tap.
type TapOptions struct {
	LongPress bool
	// Count is how many times the finger taps the point, quick enough for
	// the phone to take them as one double or triple tap (MaxTapCount at
	// most); 0 and 1 tap once. A driver sends the taps as one gesture,
	// with no read of the screen between them, or returns ErrUnsupported
	// when it cannot tap that fast. With LongPress it is 0 or 1.
	Count int
}

// MaxTapCount is the most taps TapOptions.Count asks for.
const MaxTapCount = 3

// Multi-tap timing: how long each tap of a double or triple tap holds the
// finger down, and how long the finger stays up between them. Both phones
// take taps up to about 300 ms apart as one double tap (iOS's
// UITapGestureRecognizer, Android's ViewConfiguration double-tap timeout);
// these keep each tap short and the whole gesture well inside that.
const (
	MultiTapHold = 60 * time.Millisecond
	MultiTapGap  = 100 * time.Millisecond
)

// Taps is how many times opt taps: Count, or 1 when it is 0 or less.
func (opt TapOptions) Taps() int { return max(opt.Count, 1) }

// TypeOptions tune Type.
type TypeOptions struct {
	Append bool // keep the field's current text
	Submit bool // press Enter afterwards
}

// App is an installed app.
type App struct {
	ID     string // package name or bundle id
	Name   string
	System bool
	// Aliases are other names the person or an agent may know the app by.
	// On an iPhone or a Simulator, Name is the name the home screen shows,
	// in the phone's language ("微信"), and the alias is the bundle's own
	// name when that differs ("WeChat", the same in every language).
	Aliases []string
	// CloneOf is set on an app clone (Android's 应用分身, Dual apps, App
	// Twin): a second copy of an installed app that the phone keeps in
	// another Android user, with its own sign-in and data. The clone's ID
	// is CloneID(package, user) and its Name says it is a clone; CloneOf
	// is the app it copies. Rules, scopes and task app lists judge a clone
	// as that app (Original), since the two read alike on the screen.
	CloneOf *App
}

// Original returns the app as rules judge it: the app a clone copies, or
// a itself.
func (a App) Original() App {
	if a.CloneOf != nil {
		return *a.CloneOf
	}
	return a
}

// CloneID is the ID of the clone of a package in an Android user:
// "com.tencent.mm@999".
func CloneID(pkg string, user int) string {
	return pkg + "@" + strconv.Itoa(user)
}

// ParseCloneID splits a CloneID into its package and user.
func ParseCloneID(id string) (pkg string, user int, ok bool) {
	pkg, u, found := strings.Cut(id, "@")
	if !found || pkg == "" || u == "" {
		return "", 0, false
	}
	n, err := strconv.Atoi(u)
	if err != nil || n <= 0 || strconv.Itoa(n) != u {
		return "", 0, false
	}
	return pkg, n, true
}

// Key is a hardware or navigation key.
type Key string

// Keys agents may press. Drivers return ErrUnsupported for keys their
// platform lacks (for example KeyRecents on iPhone).
const (
	KeyBack          Key = "back"
	KeyHome          Key = "home"
	KeyRecents       Key = "recents"
	KeyEnter         Key = "enter"
	KeyTab           Key = "tab"
	KeyDelete        Key = "delete"
	KeyForwardDelete Key = "forward_delete"
	KeyEscape        Key = "escape"
	KeyDpadUp        Key = "dpad_up"
	KeyDpadDown      Key = "dpad_down"
	KeyDpadLeft      Key = "dpad_left"
	KeyDpadRight     Key = "dpad_right"
	KeyPageUp        Key = "page_up"
	KeyPageDown      Key = "page_down"
)

// StreamOptions tune the video stream.
type StreamOptions struct {
	MaxSize int // longest side in pixels; 0 = native
	MaxFPS  int // 0 = device default
}

// Codec is a video codec.
type Codec string

// Codecs.
const (
	H264 Codec = "h264"
	HEVC Codec = "hevc"
	VP8  Codec = "vp8"
)

// Packet is one encoded unit of the video stream.
type Packet struct {
	Data     []byte // Annex B (H264/HEVC), or one complete VP8 frame
	PTS      time.Duration
	Config   bool // codec configuration (SPS/PPS/VPS); VP8 has none
	KeyFrame bool
	// Arrived is when the packet reached the receiving pipeline (the WebRTC
	// viewer's RTP completion, or the gateway hub's fan-out), used by the
	// player to skip pictures that waited too long in a queue. Zero means
	// unknown, in which case no age-based skipping happens.
	Arrived time.Time
	// Turn is how many quarter turns clockwise put the picture the right
	// way up, 0 to 3. Most streams are upright and leave it 0; an iPhone or
	// iPad on iOS 27 sends its display as the panel is mounted, whatever
	// way the device is turned. Touches go back in the picture's own
	// pixels, before the turn.
	Turn int
}

// Stream is a live encoded video stream.
type Stream interface {
	Codec() Codec
	Size() (width, height int)
	Packets() <-chan Packet // closed when the stream ends; Err says why
	Err() error
	Close() error
}

// Optional capabilities. The gateway checks for them with type assertions.

// ScreenSizer reports the size in pixels of the screen at the top left of
// the frame before rotation, or 0, 0 if unknown. Stream.Size includes padding.
type ScreenSizer interface {
	ScreenSize() (width, height int)
}

// TouchAction is a raw touch phase, used for the person's input on the mirror.
type TouchAction string

// Touch actions.
const (
	TouchDown TouchAction = "down"
	TouchMove TouchAction = "move"
	TouchUp   TouchAction = "up"
)

// Toucher injects raw touches, for drags on the mirror. The point is in the
// pixels of the picture the device's Stream sends (at MaxSize 0), because
// that is all the mirror knows. Drivers whose video size differs from their
// screen size (iOS pads its video) convert to screen pixels themselves.
type Toucher interface {
	Touch(ctx context.Context, a TouchAction, p screen.Point) error
}

// MouseButton is a desktop mouse button injected on the mirror.
type MouseButton string

// Mouse buttons, matching input_bridge.py's mouse_click button values.
const (
	MouseLeft   MouseButton = "left"
	MouseRight  MouseButton = "right"
	MouseMiddle MouseButton = "middle"
)

// MouseClicker injects a single mouse button click for desktop devices, e.g.
// right-click to open a context menu. The point is in the pixels of the picture
// the device's Stream sends, like Toucher.
type MouseClicker interface {
	MouseClick(ctx context.Context, button MouseButton, p screen.Point) error
}

// MouseScroller injects a wheel gesture for desktop devices, e.g. scrolling a
// Windows PC's mirror with the mouse wheel instead of simulating a finger.
// The point is in the pixels of the picture the device's Stream sends, like
// MouseClicker. dx and dy are scroll amounts in DIPs, with dy > 0 scrolling
// down and dx > 0 scrolling right.
type MouseScroller interface {
	MouseScroll(ctx context.Context, p screen.Point, dx, dy int) error
}

// WinAppResult is what one `winapp ui` command returned on a Windows PC.
type WinAppResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	TimedOut bool
}

// WinAppRunner is a Device that runs `winapp ui` commands on a remote
// Windows PC (winremote). Other platforms do not implement it.
type WinAppRunner interface {
	RunWinApp(ctx context.Context, args []string) (WinAppResult, error)
}

// StreamResolutionPresets are the output-size choices a remote Windows PC's
// screen agent accepts via control/set_resolution, in the order the client
// offers them. "native" keeps the monitor's full resolution; the others cap
// the encoded width and height while keeping the aspect ratio.
var StreamResolutionPresets = []string{
	"native", "1920x1080", "1600x900", "1366x768", "1280x720",
	"1024x576", "854x480", "640x360",
}

// ValidStreamResolutionPreset reports whether preset is one of
// StreamResolutionPresets.
func ValidStreamResolutionPreset(preset string) bool {
	for _, p := range StreamResolutionPresets {
		if p == preset {
			return true
		}
	}
	return false
}

// StreamResolutionSetter changes the encoded resolution of a device's live
// video stream, e.g. a remote Windows PC's WebRTC screen track, and reports
// the preset the person last chose.
type StreamResolutionSetter interface {
	SetStreamResolution(ctx context.Context, preset string) error
	StreamResolution() string
}

// PersonWatcher reports input the person makes on the phone itself, so the
// gateway can pause an agent's task when someone picks the phone up. Input
// that Pinky injects must not be reported.
type PersonWatcher interface {
	// PersonInput returns a channel that receives a value, at most a few
	// times a second, while the person touches the screen or presses a key
	// on the phone. It is closed when the device closes.
	PersonInput() <-chan struct{}
}

// InputNoter is an optional Device interface: a note for the agent about
// the last input, which worked but left something unsure, such as typed
// text that could not be read back to check it. TakeInputNote returns the
// note and forgets it; "" when there is none.
type InputNoter interface {
	TakeInputNote() string
}

// LockReporter reports whether the phone is locked.
type LockReporter interface {
	Locked(ctx context.Context) (bool, error)
}

// BootUnlockReporter is a Device that can tell whether the phone has been
// unlocked since it last started. An Android phone keeps apps and the
// person's data locked until that first unlock (Direct Boot), and unlocking
// without asking leaves it to the person (gateway's unlockwindow.go).
// iPhones need none: one that just restarted is not ready for Pinky until
// it has been unlocked on it (its developer disk image mounts only then).
type BootUnlockReporter interface {
	// UnlockedSinceBoot reports whether the phone has been unlocked since
	// it last started, or an error when it cannot tell.
	UnlockedSinceBoot(ctx context.Context) (bool, error)
}

// TextReader is a Device that can read text from the screen's pixels (OCR)
// on this computer when ObserveOptions asks it to, also on screens where
// it has not done so yet. The gateway then checks a tap on a spot the tree
// says little about against the text there (an image button that shows
// "Pay"), before any read has returned OCR elements.
type TextReader interface {
	ReadsText() bool
}

// ScreenOnly is a Device whose reads give neither an element tree nor OCR
// text: the agent sees the screen only in a picture, so it acts by x,y and
// needs that picture after each action to know what it did. The gateway
// attaches a screenshot to action results for these devices.
type ScreenOnly interface {
	ScreenOnly() bool
}

// LanguageReporter is a Device that knows the language its phone is set
// to, as the gateway needs it to read pictures of the screen with OCR in
// the order the driver reads them (ocr.LanguagesFor). Language returns at
// once what the driver last read, a tag such as "ja-JP" or "zh-Hans", or
// "" while it is not known.
type LanguageReporter interface {
	Language() string
}

// FrameShooter is a Device whose screenshots are slow where a frame of its
// live video is not: an iPhone over Wi-Fi, whose screenshot is a PNG of up
// to 15 MB. ScreenshotFromFrame returns the screen taken from frame (a
// picture of the live video, as ObserveOptions.Frame gives), cropped to the
// screenshot's size, when the driver prefers it now; ok false means take a
// screenshot. The gateway takes approval cards', history's and agents'
// screenshots this way first.
type FrameShooter interface {
	ScreenshotFromFrame(ctx context.Context, frame func(context.Context) (image.Image, error)) (image.Image, bool)
}

// NotificationLister lists the notifications the phone holds now, with the
// app that posted each. The notification shade shows many of them without
// their app's name (a collapsed row on Android 12 and later), so the
// gateway finds a blocked app's rows there by their text.
type NotificationLister interface {
	Notifications(ctx context.Context) ([]Notification, error)
}

// Notification is one notification the phone holds.
type Notification struct {
	App string // package name or bundle id of the app that posted it
	// Texts are what it says: its title, text, big text, sub text and the
	// like, each as the app set it.
	Texts []string
}

// OverlayChecker looks, just before a tap, at where system windows have
// come over the app since the last read and take touches, such as a
// notification banner that arrived after the read the tap was aimed on
// (GitHub issue #330): the gateway then sends no touch that such a window
// would take instead of what it was aimed at. A window the last read showed
// is not new where the read left out the app's elements under it and listed
// the window's own. An error means the driver could not tell in time:
// ErrNoOverlayLook when it has no way to look now, and the tap goes ahead;
// any other error, ctx's deadline among them, when a look was tried and did
// not answer, and a tap at the top of the screen, where banners come, returns
// stale once.
type OverlayChecker interface {
	// NewOverlays returns the places, in screen pixels as reads give them,
	// of the system windows over the app that take touches and that the
	// last read did not show: none while the system's own screen (the
	// home screen, the lock screen) is in front. It returns by ctx's
	// deadline.
	NewOverlays(ctx context.Context) ([]screen.Rect, error)
}

// ErrNoOverlayLook is the error of OverlayChecker.NewOverlays when the
// driver has no way to look now, such as no session to look with or no
// read yet to place what it finds: the tap goes ahead.
var ErrNoOverlayLook = errors.New("no look at the system's windows")

// Clipboard reads and writes the phone's clipboard.
type Clipboard interface {
	SetClipboard(ctx context.Context, text string) error
	Clipboard(ctx context.Context) (string, error)
}

// Settler waits until the screen stops changing after an action, using
// whatever signal the backend has (encoded frame sizes, accessibility
// events). It returns settled=false when max passed first.
type Settler interface {
	WaitSettled(ctx context.Context, max time.Duration) (settled bool, err error)
}

// Settle says how a wait for the screen to settle ended (LiveSettler).
type Settle int

const (
	// SettleTimeout: max passed while the screen still changed.
	SettleTimeout Settle = iota
	// Settled: the screen stopped changing.
	Settled
	// SettleLive: the screen changes all the time, as a video or a live
	// page does: it kept changing after the action as it did before.
	SettleLive
)

// LiveSettler is a Settler that tells a screen that changes all the time,
// as a video or a live page does, from one an action still changes.
// WaitSettle waits as WaitSettled does, but may end the wait before max
// with SettleLive: when the screen changed all through the moments before
// since, when the action's input began, and has lately changed as it did
// then. A zero since waits as WaitSettled does.
type LiveSettler interface {
	Settler
	WaitSettle(ctx context.Context, max time.Duration, since time.Time) (Settle, error)
}

// Waker turns the screen on. Pinky never keeps a phone awake: the gateway
// wakes it before an agent's step, and the phone's own screen timeout and
// lock apply between steps and tasks. Wake must not unlock, press the
// power key (which would lock a phone whose screen is on) or change a
// setting.
type Waker interface {
	// ScreenOn reports whether the display is on.
	ScreenOn(ctx context.Context) (bool, error)
	// Wake turns the display on when it is off, and does nothing when it
	// is on.
	Wake(ctx context.Context) error
}

// Unlocker enters the phone's PIN or passcode on its lock screen. Only the
// person can allow it, from the client after Touch ID or the system's
// equivalent: for one unlock, or for the agents' steps that find the phone
// locked during an unlock window they confirmed once (gateway's
// unlockwindow.go). Agents never reach it and never see the PIN. It wakes the
// screen, brings up the PIN pad, enters pin and confirms, then returns nil
// once the lock screen is gone, ErrLocked when it is still there after the
// PIN was entered (a wrong PIN: one attempt used), or ErrPINNotEntered when
// it stopped before entering anything (the PIN pad never appeared, the
// phone refuses attempts for now). It never retries: phones lock out or
// wipe after repeated failures. An empty pin is for a lock screen that asks
// for nothing (OpenLockReporter): ErrPINNotEntered when it asks after all.
type Unlocker interface {
	Unlock(ctx context.Context, pin string) error
}

// OpenLockReporter tells whether the phone's lock screen asks for anything.
// Android's Swipe, which a phone has until the person sets a PIN, does not:
// it protects nothing, as on an iPhone without a passcode, so the gateway
// opens it without a PIN (Unlocker, with an empty one). Optional: without
// it a lock counts as one that needs a PIN.
type OpenLockReporter interface {
	// LockState reads whether the lock screen shows, as LockReporter.Locked
	// does, and whether it opens without a PIN, password or pattern, which
	// it tells while the phone is unlocked too. A phone that does not say
	// counts as one that needs them.
	LockState(ctx context.Context) (locked, open bool, err error)
}

// DiskImageDownloader is a Provider that can download the developer disk
// image a computer without Xcode lacks, or whose image Apple's signing
// server refused (iPhones), from a third-party mirror, when the person
// asks.
type DiskImageDownloader interface {
	// DiskImageMirror says where the download comes from.
	DiskImageMirror() DiskImageMirror
	// DownloadDiskImage downloads the image and checks every file;
	// progress, when not nil, gets the bytes done and the total. A file
	// that is not the one expected fails with ErrDiskImageMismatch.
	DownloadDiskImage(ctx context.Context, progress func(done, total int64)) error
}

// DiskImageMirror describes what DiskImageDownloader downloads.
type DiskImageMirror struct {
	Name  string // where it comes from, such as "github.com/doronz88/DeveloperDiskImage"
	Image string // which image, such as "Xcode 27.0 beta 4 (27A5228h)"
	Size  int64  // bytes
}

// ErrDiskImageMismatch is a downloaded developer disk image file that is
// not the one expected (its size or checksum differs); it is not used.
var ErrDiskImageMismatch = errors.New("the downloaded file is not the one expected")

// Checkup items and fixes only iPhones have, with the Check* and Fix*
// names. A failed item's fix can also be a Setup step: SetupDeveloperMode,
// SetupNoDiskImage.
const (
	CheckDeveloperMode = "developer_mode" // Developer Mode is on
	CheckDiskImage     = "disk_image"     // the developer disk image is mounted, and the computer can mount it again after a restart
	CheckHelper        = "helper"         // the WebDriverAgent helper answers, where Pinky drives the phone through it
	FixInstallHelper   = "install_helper" // install the WebDriverAgent helper on the phone
	SetupInstallHelper = FixInstallHelper // also a setup step: install the helper (again), from the client on a Mac with Xcode (HelperInstaller) or with pinkyctl helper install, as it is missing or its profile ran out (Info.HelperExpires); also while Pinky installs it
)

// An iPhone's checkup item about reading its screen, which goes through
// the phone's accessibility service (axauditd), and its fix.
const (
	CheckReading    = "reading"       // screen reads get answers: the accessibility service is not stuck
	FixRestartStuck = "restart_stuck" // restart the phone: its accessibility service stopped answering, and only a restart brings it back
)

// HelperReminder is how long before Info.HelperExpires clients remind the
// person to install the WebDriverAgent helper again.
const HelperReminder = 48 * time.Hour

// HelperInstaller is a Provider that installs the WebDriverAgent helper on
// an iPhone, as `pinky helper install` does: Xcode builds it, signs it with
// the person's developer team and installs it. It runs only when the
// person asks in the client.
type HelperInstaller interface {
	// CanInstallHelper reports whether this computer can: a Mac with
	// Xcode. It is cheap.
	CanInstallHelper() bool
	// InstallHelper installs the helper on the phone with this id, "" for
	// the only one Xcode reaches, signed with team: "" for the team of the
	// helper on the phone, else of the one installed there last, else the
	// only one this computer can sign for. progress, when not nil, gets
	// each step as it begins, from another goroutine. It takes a few
	// minutes, during which the phone needs setup (SetupInstallHelper) and
	// is not opened; it is looked at again afterwards. Errors are
	// *HelperTeamsError, *HelperInstallError or the context's.
	InstallHelper(ctx context.Context, id, team string, progress func(HelperStep)) error
}

// HelperStep is where an install of the helper is.
type HelperStep string

// The steps of HelperInstaller.InstallHelper.
const (
	HelperPreparing  HelperStep = "preparing"  // finding the phone and its helper, getting WebDriverAgent's source
	HelperBuilding   HelperStep = "building"   // Xcode builds and signs it: a minute or two
	HelperInstalling HelperStep = "installing" // installing it and starting it once; the phone may ask for its passcode
	HelperUnlock     HelperStep = "unlock"     // Xcode waits for the phone to be unlocked
	// HelperLite is news rather than a step: the app Pinky installs is its
	// lite build, without a VPN of its own (the team cannot sign one, as a
	// free Apple ID's cannot), which needs LocalDevVPN (no longer in the App Store, #383) to
	// run tasks on the phone itself. It comes once Xcode has built that
	// app, and the steps go on; clients tell the person once the install
	// is done, and keep showing the step before it meanwhile.
	HelperLite HelperStep = "lite"
)

// HelperTeam is a developer team the computer can sign the helper for.
type HelperTeam struct {
	ID   string // such as "ABCDE12345"
	Name string // the team's or the person's name, "" when unknown
}

// HelperTeamsError is InstallHelper's error when the computer can sign for
// several teams and nothing says which: the client asks the person and
// installs again with the one they choose.
type HelperTeamsError struct {
	Teams []HelperTeam
}

func (e *HelperTeamsError) Error() string {
	names := make([]string, len(e.Teams))
	for i, t := range e.Teams {
		names[i] = t.ID
		if t.Name != "" {
			names[i] += " (" + t.Name + ")"
		}
	}
	return "this Mac can sign for several teams; choose one: " + strings.Join(names, ", ")
}

// HelperInstallError is why InstallHelper failed: a code clients put into
// words, and the details.
type HelperInstallError struct {
	// Fix is what the person can do about it: one of the HelperFix*
	// constants, or "" when nothing Pinky saw explains it.
	Fix string
	// Err is what went wrong, in English, for logs and for clients without
	// words for Fix.
	Err error
	// Hint says what to do on the command line, with its flags; "" when
	// Err says it.
	Hint string
	// Log is the build's log on the computer, "" when there is none yet.
	Log string
}

func (e *HelperInstallError) Error() string {
	s := e.Err.Error()
	if e.Log != "" {
		s += " (" + e.Log + ")"
	}
	if e.Hint != "" {
		s += "\n" + e.Hint
	}
	return s
}

func (e *HelperInstallError) Unwrap() error { return e.Err }

// What the person can do about a failed install, in HelperInstallError.Fix.
const (
	HelperFixXcode         = "xcode"           // install Xcode (on a Mac)
	HelperFixPhone         = "phone"           // Xcode does not reach the phone: plug it in, or put it on the Mac's Wi-Fi, and trust the Mac
	HelperFixDeveloperMode = "developer_mode"  // turn on Developer Mode on the phone
	HelperFixAppleID       = "apple_id"        // add an Apple ID in Xcode › Settings › Accounts
	HelperFixOtherTeam     = "other_team"      // another team signed the helper on the phone: choose that team, or delete the helper there first
	HelperFixSigning       = "signing"         // Xcode found no profile that signs the helper for the phone
	HelperFixTrust         = "trust_developer" // trust the developer on the phone, in Settings › General › VPN & Device Management
	HelperFixPasscode      = "passcode"        // the phone asked for its passcode to allow automation, and nobody entered it
	HelperFixUnlock        = "unlock"          // the phone stayed locked
	HelperFixDownload      = "download"        // WebDriverAgent's source did not download
)

// FileInfo is one entry of the phone's Pinky folder.
type FileInfo struct {
	Path    string // slash-separated, relative to the Pinky folder
	Size    int64
	ModTime time.Time
	Dir     bool
}

// Files reads and writes the phone's Pinky folder (/sdcard/Pinky on
// Android), the only place on the phone agents may reach. Paths are
// relative to it; drivers refuse paths that leave it (.., absolute paths,
// symlinks out) with ErrNotFound.
type Files interface {
	// ListFiles lists the whole folder, recursively, creating it when it
	// does not exist.
	ListFiles(ctx context.Context) ([]FileInfo, error)
	Pull(ctx context.Context, path string, w io.Writer) error
	// Push writes a file, creating its folders, and sets its time.
	Push(ctx context.Context, path string, r io.Reader, size int64, mtime time.Time) error
}

// AppLogger reads one app's own logs and crash reports, for an agent that
// tests the app (phone_logs). Every line and report comes from the app's
// own processes only; a driver that cannot tell them apart from other
// processes' returns ErrUnsupported rather than more. The gateway decides
// which apps may be read: drivers refuse Pinky's own apps on the phone
// (ErrNotFound).
type AppLogger interface {
	// AppLogs returns the app's log lines since q.Since that pass q.Keep,
	// oldest first. When more than q.Max pass, the newest q.Max are kept
	// and Dropped counts the older ones left out.
	AppLogs(ctx context.Context, q LogQuery) (LogResult, error)
	// AppCrashes returns the app's crash reports since q.Since, newest
	// first, at most q.Max. Filter and Level do not apply.
	AppCrashes(ctx context.Context, q LogQuery) ([]CrashReport, error)
	// DevBuild reports whether the app is a development build: debuggable
	// on Android, signed with get-task-allow on an iPhone.
	DevBuild(ctx context.Context, app App) (bool, error)
}

// LogListener is an AppLogger that only has the lines it collected since
// it was first asked for an app (an iPhone keeps no history a computer can
// read back). StopAppLogs stops collecting and forgets the lines; the
// gateway calls it when the task ends.
type LogListener interface {
	StopAppLogs()
}

// LogLevel is a log line's priority.
type LogLevel string

// Log levels, from the least to the most severe.
const (
	LevelVerbose LogLevel = "verbose"
	LevelDebug   LogLevel = "debug"
	LevelInfo    LogLevel = "info"
	LevelWarn    LogLevel = "warn"
	LevelError   LogLevel = "error"
	LevelFatal   LogLevel = "fatal"
)

// Rank orders levels: 0 for verbose up to 5 for fatal, -1 for none.
func (l LogLevel) Rank() int {
	switch l {
	case LevelVerbose:
		return 0
	case LevelDebug:
		return 1
	case LevelInfo:
		return 2
	case LevelWarn:
		return 3
	case LevelError:
		return 4
	case LevelFatal:
		return 5
	}
	return -1
}

// Letter is the level's letter as logcat writes it: V, D, I, W, E or F.
func (l LogLevel) Letter() string {
	switch l {
	case LevelVerbose:
		return "V"
	case LevelDebug:
		return "D"
	case LevelInfo:
		return "I"
	case LevelWarn:
		return "W"
	case LevelError:
		return "E"
	case LevelFatal:
		return "F"
	}
	return "?"
}

// LogQuery asks AppLogger for one app's lines or crash reports.
type LogQuery struct {
	App   App       // the app as Apps lists it; a clone is read as itself
	Since time.Time // zero means as far back as the phone keeps
	// Filter keeps lines whose tag or text contains it, ignoring case.
	Filter string
	// Level keeps lines of this level or more severe; empty keeps all.
	Level LogLevel
	Max   int // at most this many lines or reports; 0 means no limit
}

// Keep reports whether a line passes the query's filter and level.
func (q LogQuery) Keep(l LogLine) bool {
	if q.Level != "" && l.Level.Rank() < q.Level.Rank() {
		return false
	}
	if q.Filter == "" {
		return true
	}
	f := strings.ToLower(q.Filter)
	return strings.Contains(strings.ToLower(l.Tag), f) || strings.Contains(strings.ToLower(l.Text), f)
}

// LogLine is one line of an app's log.
type LogLine struct {
	Time  time.Time
	PID   int
	Level LogLevel
	Tag   string // Android's tag; an iPhone's subsystem or sender
	Text  string
}

// LogResult is what AppLogs returns.
type LogResult struct {
	Lines   []LogLine // oldest first
	Dropped int       // older lines that passed but were left out
	// From is when the lines start: the time asked for, or later when the
	// phone has nothing older (an iPhone listens from the first call).
	From time.Time
	// Hidden counts lines that passed the query but were left out, apart
	// from Max, as noise Pinky's own screen reads make in the app's log (an
	// iPhone's accessibility string-table lookups). They all carry the tag
	// HiddenTag, and a Filter that names it keeps them.
	Hidden    int
	HiddenTag string
}

// CrashReport is one crash of an app.
type CrashReport struct {
	Time    time.Time
	Kind    string // "crash", "native crash", "ANR" (not responding) or "watchdog" (iPhone: ended for not answering in time)
	Process string
	PID     int
	// Summary is one line: the exception and its message, or the signal.
	Summary string
	Text    string // the report as the phone wrote it, or its main parts
}

// BackgroundOptions configure Backgrounder.OpenBackground.
type BackgroundOptions struct {
	// App is started on the new display once it exists (package, bundle id
	// or display name, as for Launch). Empty starts nothing.
	App string
}

// Backgrounder opens a second display on the phone for an agent to work
// on while the main screen stays free for the person, or off and locked
// (Android: a scrcpy virtual display). The Device it returns observes,
// acts and streams on that display only, and closes it on Close; the
// phone's own Device keeps working on the main screen.
type Backgrounder interface {
	OpenBackground(ctx context.Context, opt BackgroundOptions) (Device, error)
}

// Ender is a Device that can end while its phone stays connected, as a
// background display does when Android removes it or its session ends.
// Ended returns why it ended, or nil while it works or before that is
// known; it does not block. A display that went with its phone's
// connection is not reported: the phone's driver goes offline instead.
type Ender interface {
	Ended() error
}

// AppMover is a background display's Device, as Backgrounder.OpenBackground
// returns it, that can move the apps open on it to the phone's main screen.
// The gateway does so when an agent hands the phone to the person
// (phone_handoff): nothing on a background display is within their reach,
// as the phone itself does not show it and its mirror takes no input.
type AppMover interface {
	// MoveAppsToMain moves every app open on the display to the main
	// screen, on top of what is open there, in the order they had: the app
	// in front of the display ends up in front of the main screen. It
	// returns how many moved. Its error is nil unless the apps could not
	// be listed, or the app in front is still on the display afterwards;
	// an app behind it that did not move stays on the display and closes
	// with it. With no app open it moves nothing and returns 0.
	MoveAppsToMain(ctx context.Context) (moved int, err error)
}

// LinkOpener is a Device that opens links: web addresses and app links
// (deep links) such as myapp://item/42. The gateway asks LinkApp which app
// opens a link and judges that app by the rules; OpenLink then opens the
// link in that app and no other, so a link cannot end up in an app the
// rules did not see.
type LinkOpener interface {
	// LinkApp returns the app that opens link on this phone, the one a
	// tap on the link would open without asking the person. Its error
	// wraps ErrNotFound when no app opens the link, and is a
	// *LinkChoiceError when the phone would ask which of several apps
	// should.
	LinkApp(ctx context.Context, link string) (App, error)
	// OpenLink opens link in app, as LinkApp returned it or a clone of it
	// (App.CloneOf), and never in another app.
	OpenLink(ctx context.Context, link string, app App) error
}

// LinkChoiceError is LinkApp's error when several apps open a link and
// the phone would ask the person which: Pinky does not choose for them.
type LinkChoiceError struct {
	Link string
	Apps []App
}

func (e *LinkChoiceError) Error() string {
	names := make([]string, len(e.Apps))
	for i, a := range e.Apps {
		names[i] = a.Name
		if names[i] == "" {
			names[i] = a.ID
		}
	}
	return fmt.Sprintf("several apps open %s: %s", e.Link, strings.Join(names, ", "))
}

// BackgroundDefaulter says whether agents should work on a background
// display unless the person chooses otherwise: true where that display keeps
// working while the phone is off and locked (Android 13 and later), so the
// phone's own screen can stay off during tasks.
type BackgroundDefaulter interface {
	BackgroundByDefault() bool
}

// BackgroundSupporter says whether a driver.Backgrounder works on this
// phone at all (Android 10 cannot read other displays' windows). A
// Backgrounder that does not implement it does.
type BackgroundSupporter interface {
	BackgroundSupported() bool
}

// CompanionState is whether the phone's companion app is ready.
type CompanionState string

// Companion states.
const (
	CompanionOn  CompanionState = "on"  // installed, current and its service is running
	CompanionOff CompanionState = "off" // installed, but its accessibility service is off and Pinky could not turn it on
	// CompanionReady: installed and current; its service is off, and Pinky
	// turns it on while an agent works on the phone (WorkWatcher).
	CompanionReady    CompanionState = "ready"
	CompanionMissing  CompanionState = "missing"  // not installed
	CompanionOutdated CompanionState = "outdated" // installed, older than the one Pinky bundles; one signed with another key is CompanionPublicKey or CompanionSignedElsewhere
	// CompanionPublicKey: installed, but signed with the key of the builds
	// until 2026-11-08, which is public, so anyone could sign an update of
	// it. Like any build signed with another key (CompanionSignedElsewhere)
	// only a reinstall replaces it with the bundled build, signed with
	// Pinky's private key, which deletes the app's data: clients urge the
	// person to, say why, and replace it once they confirm
	// (CompanionReplacer). Clients that do not know CompanionReplacer treat
	// it as CompanionOutdated and say why; their InstallCompanion then
	// fails with ErrNeedsReplace and changes nothing.
	CompanionPublicKey CompanionState = "public_key"
	CompanionNoAPK     CompanionState = "no_apk" // Pinky has no APK to install (a build without it)
	// CompanionManual: installed and current, its service is off, and the
	// phone does not let Pinky turn it on over USB debugging: it took
	// Pinky's change to its accessibility settings without an error and
	// kept nothing of it (CompanionStartSettingIgnored; vivo's OriginOS 6).
	// Only the person can turn it on, in the phone's accessibility
	// settings. Clients that do not know it treat it as CompanionOff.
	CompanionManual CompanionState = "manual"
	// CompanionManualOn: installed and current, and its service is on on a
	// phone where only the person can turn it on (CompanionManual): they
	// did, and Pinky leaves it on after tasks, until they turn it off on
	// the phone. The phone's apps, banking apps among them, can see it
	// while it is on. Clients that do not know it treat it as CompanionOn.
	CompanionManualOn CompanionState = "manual_on"
	// CompanionSignedElsewhere: installed, but signed with another key than
	// the bundled build, other than the old public one (CompanionPublicKey):
	// a build from elsewhere, such as one built from the source, or one
	// whose key Android does not show and which refused an update in place.
	// Android updates an app only with a build signed with the same key, so
	// only removing it and installing the bundled build replaces it, which
	// deletes all of the app's data on the phone: its saved API keys,
	// scheduled tasks, Activity, Memory and settings. Pinky does that only
	// once the person confirms it (CompanionReplacer). Clients that do not
	// know it show what they show for a state they do not know (Pinky's
	// own until 2026-12-06: no card, and the checkup's Update, from the
	// check's FixUpdateCompanion); whatever they call, InstallCompanion or
	// CompanionUpdater, fails with ErrNeedsReplace and changes nothing.
	CompanionSignedElsewhere CompanionState = "signed_elsewhere"
	// CompanionNewerElsewhere: installed, signed with another key than the
	// bundled build (any other, the old public one too), and newer than it:
	// a higher versionCode, as a build from newer source has. Android
	// refuses an older build over a newer one before any of its other
	// checks (INSTALL_FAILED_VERSION_DOWNGRADE), so no install over it can
	// show that the phone takes the bundled build, and Pinky removes
	// nothing: InstallCompanion, CompanionUpdater and CompanionReplacer fail
	// with ErrNewerElsewhere and change nothing. Only the person can switch
	// to the bundled build, by uninstalling the app on the phone, which
	// deletes its data, and installing it then; the checkup's item says so
	// (FixReinstallCompanionByHand). Clients that do not know it show what
	// they show for a state they do not know.
	CompanionNewerElsewhere CompanionState = "newer_elsewhere"
)

// CompanionInstaller installs or updates the phone's companion app from the
// APK bundled with Pinky. Installing happens only when the person asks in
// the client; the driver never installs anything by itself.
type CompanionInstaller interface {
	CompanionState(ctx context.Context) (CompanionState, error)
	// InstallCompanion installs or updates it and checks that its service
	// comes on, which it then is only while an agent works on the phone.
	// The phone may ask the person to allow the install (Google Play
	// Protect); the call waits for that, up to ctx. It never removes an
	// installed app: one signed with another key (CompanionPublicKey,
	// CompanionSignedElsewhere, or one Android refuses to update in place)
	// fails with ErrNeedsReplace, unchanged, and a newer one signed with
	// another key (CompanionNewerElsewhere) with ErrNewerElsewhere.
	InstallCompanion(ctx context.Context) error
}

// ErrNeedsReplace means the installed companion app is signed with another
// key than the bundled one, so Android does not update it in place: only
// removing it, which deletes all of its data on the phone, and installing
// the bundled one replaces it. Nothing was changed; the client asks the
// person, and replaces it with CompanionReplacer once they confirm.
var ErrNeedsReplace = errors.New("the companion app on the phone is signed with another key, so only a reinstall, which deletes its data, replaces it")

// ErrNewerElsewhere means the installed companion app is signed with another
// key than the bundled one and is newer than it (CompanionNewerElsewhere).
// Android refuses the bundled build over it before any other check, so
// Pinky cannot make sure the phone takes the bundled build, and removes
// nothing. Nothing was changed. It does not wrap ErrNeedsReplace: clients
// offer no reinstall, and say that the person can uninstall the app on the
// phone, which deletes its data, and then install the bundled one.
var ErrNewerElsewhere = errors.New("the companion app on the phone is a newer build signed with another key, which Android does not replace with an older build, so Pinky removes nothing; uninstall it on the phone, which deletes its data, to install this one")

// CompanionReplacer replaces an installed companion app signed with another
// key (CompanionPublicKey, CompanionSignedElsewhere, ErrNeedsReplace) with
// the bundled one. Clients call it only once the person confirmed that the
// app's data on the phone will be deleted: its saved API keys, scheduled
// tasks, Activity, Memory and settings.
//
// Before it removes anything, it makes sure the phone accepts the bundled
// APK over USB: it installs it over the old app, which Android refuses only
// after its other checks, Google Play Protect's and the phone's own rules
// for installs over USB (Xiaomi's Install via USB) among them. Any other
// refusal ends it with nothing removed. So does a newer app signed with
// another key (CompanionNewerElsewhere), with ErrNewerElsewhere, as Android
// refuses an older build over it before any other check
// (INSTALL_FAILED_VERSION_DOWNGRADE), whether Pinky knew it before or the
// install says so. An app that installs over the old one after all is
// updated in place, data and all; one that is not installed is installed.
// Then it checks that the service comes on, as InstallCompanion does. The
// phone may ask the person to allow the install twice, before and after the
// removal; the call waits, up to ctx.
type CompanionReplacer interface {
	ReplaceCompanion(ctx context.Context) (CompanionReplace, error)
}

// CompanionReplace says what ReplaceCompanion did.
type CompanionReplace struct {
	// From and To are the versions before and after, as people read them:
	// "0.1.0 (75)". From is "" when no app was installed.
	From, To string
	// Replaced: the old app was removed, and all of its data on the phone
	// with it, and the bundled one installed. False when the app was
	// updated in place, installed afresh, or left as it was (an error).
	Replaced bool
	// OldPublicKey: the app it removed was signed with the public key of
	// the builds until 2026-11-08 (CompanionPublicKey).
	OldPublicKey bool
	// Removed: it removed the old app, and its data with it, and then the
	// bundled one did not install (the error says why). The phone has no
	// companion app until the person installs it: InstallCompanion, or by
	// hand.
	Removed bool
}

// CompanionStartError is the error InstallCompanion returns when Pinky
// turned the companion app's accessibility service on and it did not
// answer.
type CompanionStartError struct {
	// Reason is what kept it off, as a code clients put into words: one of
	// the CompanionStart* constants, or "" when the phone showed nothing
	// that explains it.
	Reason string
	// Detail says what Pinky saw on the phone, in a sentence, for logs and
	// for clients without words for Reason.
	Detail string
}

func (e *CompanionStartError) Error() string {
	return "the companion's accessibility service did not come on: " + e.Detail
}

// Why the companion's service did not come on, in CompanionStartError.Reason.
const (
	// CompanionStartUIAutomation: another tool holds Android's UI
	// automation (uiautomator, uiautomator2, Appium, Maestro), and Android
	// keeps every accessibility service off until it lets go.
	CompanionStartUIAutomation = "ui_automation"
	// CompanionStartNotUnlocked: the phone has not been unlocked since it
	// started, and Android starts the service only after that.
	CompanionStartNotUnlocked = "not_unlocked"
	// CompanionStartSettingIgnored: the phone took the change to
	// enabled_accessibility_services without an error and kept nothing of
	// it, so it does not let Pinky turn the service on over USB debugging
	// (vivo's OriginOS 6); only the person can, in the phone's
	// accessibility settings. CompanionState says CompanionManual then.
	CompanionStartSettingIgnored = "setting_ignored"
)

// AppsNower is a Device whose app list is slow to read, as an iPhone's over
// Wi-Fi (the installation proxy and SpringBoard's icon layout through the
// tunnel: seconds, GitHub issue #276), and that keeps the list it read. The
// gateway finds the app phone_launch and phone_app name in it, and calls
// Apps for a name the list does not find, which may be an app installed
// since.
type AppsNower interface {
	// AppsNow returns the apps as Apps does, from the list the driver has,
	// at once, also when Apps would read the list again first: an old one is
	// read again in the background, for later calls. It waits only when the
	// driver has no list, none read yet or one an install or uninstall
	// dropped.
	AppsNow(ctx context.Context) ([]App, error)
}

// AppManager installs, updates, uninstalls and stops apps for agents
// (phone_app, docs/notes/apps.md). The gateway asks the person first and
// refuses Pinky's own apps and system apps itself; a driver only does what
// it is told.
type AppManager interface {
	// InspectPackage reads the app the files at paths hold, as the phone
	// would install it: one .apk, the split APKs of one app, one .ipa, or
	// one .app folder. An error wrapping ErrPackage says in plain words why
	// the phone cannot take it (a Simulator build, a profile that does not
	// list the phone).
	InspectPackage(ctx context.Context, paths []string) (Package, error)
	// InstallPackage installs or updates the app the files hold. An error
	// wrapping ErrPackage says in plain words why the phone refused it.
	InstallPackage(ctx context.Context, paths []string) error
	// UninstallApp removes an installed app and its data. id may name an
	// app clone (CloneID), which alone goes.
	UninstallApp(ctx context.Context, id string) error
	// StopApp force-quits an app, as swiping it away does.
	StopApp(ctx context.Context, id string) error
}

// Package is an app in files on the computer, as AppManager reads it.
type Package struct {
	ID      string // package name or bundle id
	Name    string // the name under its icon; ID when it has none
	Version string // "1.3 (14)": the version people see and the build number
	// Signer names who signed it, for the person to recognise: the
	// certificate's common name and the start of its SHA-256 on Android,
	// the team on iPhone.
	Signer string
	// SignerKey identifies the signer exactly: the certificate's SHA-256,
	// or the team id.
	SignerKey string
	// Installed is the version of the app with this id on the phone now;
	// "" when it is not installed.
	Installed string
}

// ErrPackage marks an app the phone cannot take; the error's text says why
// in plain words.
var ErrPackage = errors.New("the phone cannot install this app")

// PackageError returns an error wrapping ErrPackage whose text is the
// plain-words reason alone.
func PackageError(format string, args ...any) error {
	return &packageError{fmt.Sprintf(format, args...)}
}

type packageError struct{ msg string }

func (e *packageError) Error() string        { return e.msg }
func (e *packageError) Is(target error) bool { return target == ErrPackage }

// WorkWatcher is told whether an agent works on the phone: from the start
// of a task to its end, except while the person is in control. A driver
// keeps on, only while one does, what agents need and the phone's apps can
// see: Pinky on the phone, whose accessibility service banking apps
// refuse to sign in next to. The gateway calls AgentWorking right after it
// opens the device and whenever the answer changes; it must return at once
// and do any work in the background.
type WorkWatcher interface {
	AgentWorking(on bool)
}

// Pairer pairs phones over the network: Android's wireless debugging, by
// QR code or by pairing code. Paired phones then show up in List with
// Connection "wifi".
type Pairer interface {
	// StartPairing begins pairing by QR code: the client shows QR() as a QR
	// code, the person scans it in Developer options › Wireless debugging ›
	// Pair device with QR code, and Wait returns the phone once it paired
	// and connected.
	StartPairing(ctx context.Context) (Pairing, error)
	// PairWithCode pairs with the address and six-digit code the phone
	// shows under Pair device with pairing code, then connects.
	PairWithCode(ctx context.Context, addr, code string) (Info, error)
}

// Pairing is a QR pairing in progress.
type Pairing interface {
	QR() string // the text the QR code encodes
	Wait(ctx context.Context) (Info, error)
	Close() error
}

// PairingReporter is a Pairing that says how it is going, so a client can
// explain one that takes long.
type PairingReporter interface {
	Progress() PairingProgress
}

// PairingProgress is how far a QR pairing got. The zero value says the
// phone has not shown up yet and nothing is known to be wrong.
type PairingProgress struct {
	// Found is set once the phone showed up on the network, which it does
	// once it scanned the code.
	Found bool
	// Paired is set once the phone took the pairing; the driver then
	// connects to it.
	Paired bool
	// NotAllowed is set while the system does not let Pinky look for
	// phones on the local network (on macOS, Pinky's switch under System
	// Settings › Privacy & Security › Local Network).
	NotAllowed bool
	// SearchErr says why Pinky cannot look for the phone on the network
	// itself, when it cannot; "" while it can.
	SearchErr string
}

// WiFiConnector connects to a phone that is paired with this computer at
// the address it shows under Wireless debugging (IP address & Port), for a
// network on which the driver cannot find it by itself. It returns the
// phone once it is online.
type WiFiConnector interface {
	ConnectWiFi(ctx context.Context, addr string) (Info, error)
}

// WDAConnector adds an iOS device reached by a WebDriverAgent HTTP server
// at base and its MJPEG screen at mjpeg, both on another machine (a phone
// plugged into a Windows box, with its ports forwarded). The gateway adds
// the device once it answers; the driver is a plain HTTP client, with no
// tunnel, usbmuxd or signing on this computer.
type WDAConnector interface {
	ConnectWDA(ctx context.Context, base, mjpeg string) (Info, error)
}

// WinRemoteConnector adds a Windows PC reached through a TCP command server
// (control, running winapp) and an HTTP MJPEG screen stream on the LAN.
type WinRemoteConnector interface {
	ConnectWin(ctx context.Context, control, token, mjpeg, signal, signalToken string) (Info, error)
}

// Phones away from the computer's network. A Tailnet provider reaches
// phones through Tailscale, the mesh VPN that keeps a person's devices
// connected to each other wherever each one is (the computer at home, the
// phone out on mobile data): it lists the phones on the computer's
// tailnet, connects to one by its Tailscale address, and sets a phone up
// to be reached that way ("away from home").

// ViaTailscale is Info.Via for a phone reached through Tailscale.
const ViaTailscale = "tailscale"

// Tailnet is a Provider that reaches phones through Tailscale.
type Tailnet interface {
	// Tailnet says what Tailscale on this computer reports, and lists the
	// phones on its tailnet.
	Tailnet(ctx context.Context) (TailnetStatus, error)
	// ConnectTailnet connects to a phone on the tailnet at its Tailscale
	// address, with a port or without one (the port Away uses), and
	// returns it once it is online or waits for the person to allow this
	// computer. A phone that does not listen there gives an error
	// wrapping ErrNotListening.
	ConnectTailnet(ctx context.Context, addr string) (Info, error)
	// Away says whether a phone is set up to be reached through
	// Tailscale, and what is missing when it cannot be.
	Away(ctx context.Context, id string) (Away, error)
	// SetAway sets a phone up to be reached through Tailscale, or stops
	// that. On (Android) makes the phone's adb listen on the network, on
	// every network the phone joins, until the phone restarts; the
	// provider then connects to it through Tailscale whenever it can.
	// Off makes adb stop listening and forgets the phone's address: a
	// phone away is then out of reach until it is back.
	SetAway(ctx context.Context, id string, on bool) (Away, error)
}

// TailnetStatus is Tailscale on this computer, and the phones on its
// tailnet.
type TailnetStatus struct {
	// State is one of the Tailnet* states.
	State string
	// Detail is Tailscale's own words when it is not running.
	Detail string
	// Tailnet is the tailnet's name, such as "example.com" or
	// "someone@gmail.com"; Self this computer's name on it.
	Tailnet, Self string
	Phones        []TailnetPhone
}

// Tailscale's states on this computer, in TailnetStatus.State.
const (
	TailnetNotInstalled = "not_installed" // no Tailscale on this computer
	TailnetNotRunning   = "not_running"   // installed, but not running (the app is closed)
	TailnetNeedsLogin   = "needs_login"   // not signed in, or its key expired
	TailnetStopped      = "stopped"       // signed in and turned off
	TailnetStarting     = "starting"
	TailnetRunning      = "running"
)

// TailnetPhone is a phone on the tailnet.
type TailnetPhone struct {
	Name string // its name on the tailnet
	Addr string // its Tailscale address
	// Online reports whether Tailscale sees it connected; LastSeen is when
	// it last was, while it is not.
	Online   bool
	LastSeen time.Time
	// ID is the phone Pinky knows it as, "" when Pinky has not seen it
	// connected.
	ID string
	// Connected reports whether Pinky reaches it through Tailscale now;
	// Relayed whether that goes through one of Tailscale's relay servers
	// rather than straight to the phone.
	Connected, Relayed bool
}

// Away is whether a phone can be reached through Tailscale, away from the
// computer's network.
type Away struct {
	// On reports whether the phone is set up for it: the provider connects
	// to it through Tailscale whenever it can.
	On bool
	// Listening reports whether the phone's adb listens on the network
	// now, as far as the provider knows: it stops when the phone restarts.
	Listening bool
	// Addr is the phone's Tailscale address, "" when it is not on the
	// tailnet; Port where its adb listens.
	Addr string
	Port int
	// Missing says what keeps the phone from being set up, one of the
	// Away* values; "" when nothing does.
	Missing string
	// Detail says the same in a sentence.
	Detail string
	// Manual reports whether the person entered the phone's tailnet
	// address by hand (TailnetByHand): the provider then reaches it
	// without reading Tailscale on this computer.
	Manual bool
}

// TailnetByHand is a Tailnet provider that also reaches a phone at a
// tailnet address the person enters, for a computer that reaches the
// tailnet some other way than Tailscale's own app (a proxy with a
// Tailscale outbound, say), so that the provider cannot read Tailscale's
// status here, or for a phone that runs Tailscale in userspace, so that
// the phone does not show its tailnet address. The provider does not check
// how this computer routes the traffic: the connection is only as private
// as that route.
type TailnetByHand interface {
	// SetAwayAt sets a phone up as SetAway does, at addr, the phone's
	// tailnet address. The phone must be connected by cable or Wi-Fi.
	// The address must be in Tailscale's ranges (else ErrNotTailnetAddr)
	// and the phone's own on its VPN (else ErrAddrNotOnPhone): on its VPN
	// interface, or on none of its interfaces while a VPN is up or
	// Tailscale on this computer lists it as an Android device online
	// (Tailscale in userspace on the phone); this
	// computer must reach the phone there (else ErrAddrUnreachable, or
	// ErrNotListening when something answers but not the phone's adb);
	// and what answers there must be this phone (else ErrNotThePhone).
	SetAwayAt(ctx context.Context, id, addr string) (Away, error)
}

// Errors of TailnetByHand.SetAwayAt.
var (
	ErrNotTailnetAddr  = errors.New("not a tailnet address: it must be in 100.64.0.0/10 or fd7a:115c:a1e0::/48")
	ErrAddrNotOnPhone  = errors.New("the address is not the phone's own on its VPN")
	ErrAddrUnreachable = errors.New("this computer does not reach the phone at that address")
	ErrNotThePhone     = errors.New("the device that answers at that address is not this phone")
)

// What keeps a phone from being set up to be reached away from home, in
// Away.Missing.
const (
	AwayNoTailscaleHere  = "tailscale_here"  // Tailscale does not run on this computer
	AwayNoTailscaleThere = "tailscale_phone" // Tailscale is not connected on the phone, as when another VPN is on
	AwayOtherTailnet     = "tailscale_other" // the phone's Tailscale is on another tailnet than this computer's
	AwayNotConnected     = "not_connected"   // the phone is not connected to set it up (cable, Wi-Fi, or Tailscale at the port Wireless debugging shows)
)

// ErrNotListening is wrapped when a phone does not take connections at
// the address and port: its adb does not listen on the network.
var ErrNotListening = errors.New("the phone's adb does not listen on the network there")

// WiFiSwitch is a Provider that moves a phone plugged in by cable to
// Wi-Fi without Wireless debugging (which Android 10 lacks): the phone's
// adb listens on the network (adb tcpip) until the phone restarts, and the
// provider connects to it at its Wi-Fi address, and again by itself
// whenever it is back on the network. The person turns it on for each
// phone, unlike WiFiFinder, which finds iPhones on Wi-Fi by itself.
type WiFiSwitch interface {
	// PhoneWiFi says whether a phone is on Wi-Fi this way, and what keeps
	// it from being moved there.
	PhoneWiFi(ctx context.Context, id string) (WiFiState, error)
	// SetPhoneWiFi moves a phone to Wi-Fi, over its cable, or stops that:
	// its adb then stops listening on the network, which also ends its use
	// away from home (Tailnet), and the provider forgets its addresses.
	SetPhoneWiFi(ctx context.Context, id string, on bool) (WiFiState, error)
}

// WiFiState is whether a phone is moved to Wi-Fi without Wireless
// debugging.
type WiFiState struct {
	// On reports whether it is: the provider reaches the phone at Addr.
	On bool
	// Connected reports whether it is connected there now.
	Connected bool
	// Listening reports whether the phone's adb listens on the network now,
	// as far as the provider knows.
	Listening bool
	// Stopped is set while On but the phone's adb no longer listens, as
	// after the phone restarted: plug it in and turn it on again.
	Stopped bool
	// Addr is the phone's Wi-Fi address; Port where its adb listens.
	Addr string
	Port int
	// Away reports whether the phone is used away from home too (Tailnet),
	// which turning this off ends.
	Away bool
	// Missing says what keeps it from being turned on, one of the WiFi*
	// values; "" when nothing does. Detail says the same in a sentence.
	Missing string
	Detail  string
}

// What keeps a phone from being moved to Wi-Fi, in WiFiState.Missing.
const (
	WiFiNeedsCable = "cable"   // the phone is not plugged in
	WiFiNoWiFi     = "no_wifi" // the phone is not on Wi-Fi
)

// Forgetter is a Provider that connects to phones by itself, as Android's
// reconnects the phones paired over Wi-Fi. The gateway tells it which
// phones the person removed from Pinky, so it leaves them alone: Forget
// when the person removes one and, before the first List, for each one
// removed earlier; Remember once they add it back, by pairing it again or
// plugging it in.
type Forgetter interface {
	// Forget stops the provider from connecting to the phone by itself.
	Forget(id string)
	// Remember undoes Forget.
	Remember(id string)
	// Disconnect drops the phone's connections over the network that the
	// provider can drop, as the person removes it. A cable's connection
	// stays, and the phone with it.
	Disconnect(ctx context.Context, id string) error
}

// Pauser is a Provider that the gateway tells which phones the person
// paused in Pinky. The gateway neither opens a paused phone nor keeps its
// session; the provider, for its part, stops what it does with the phone
// by itself while listing it: an iPhone's checks over a CoreDevice tunnel
// and its WebDriverAgent runner waiting for the passcode, an Android
// phone's reconnects over Wi-Fi. It still lists the phone as it finds it,
// so the gateway sees it plugged in. The gateway calls SetPaused before
// the first List for each phone paused earlier.
type Pauser interface {
	SetPaused(id string, paused bool)
}

// CaptureReporter is a Device that says whether it captures the phone's
// screen right now. On an iPhone that is the display stream, during which
// iOS tells apps the screen is being shared, keeps the camera and the
// microphone from them and some banking apps refuse to run; the driver
// stops it a while after the last view or input.
type CaptureReporter interface {
	Capturing() bool
}

// VitalsReader is a Device that reads the phone's battery and storage, for
// the person to see on its page and for agents. Reading must not change
// anything on the phone the person would notice: it must not turn the
// screen on, keep it on, stop auto-lock or start capturing the screen
// (CaptureReporter). The gateway reads rarely and never while the phone is
// paused.
type VitalsReader interface {
	// Vitals reads the parts asked for; a part the phone does not report
	// stays nil. A virtual phone reports no battery.
	Vitals(ctx context.Context, parts VitalParts) (Vitals, error)
}

// VitalParts are the parts of Vitals to read.
type VitalParts uint8

const (
	VitalBattery VitalParts = 1 << iota
	VitalStorage
)

// Vitals are a phone's battery and storage as it reported them.
type Vitals struct {
	Battery *Battery
	Storage *Storage
}

// Battery is the phone's battery.
type Battery struct {
	Level    int  // percent, 0 to 100
	Charging bool // charging now
	// Plugged is true while the phone is on external power, also when it
	// does not charge because it is full or holds the charge on purpose.
	Plugged bool
	Full    bool
	// TempC is the battery's temperature in degrees Celsius; 0 when the
	// phone does not report it (iPhones).
	TempC float64
}

// Storage is the phone's storage for apps and data, as its own Settings
// show it.
type Storage struct {
	// Total is the capacity in bytes the phone is sold with (128 GB), not
	// the size of its data partition.
	Total int64
	// Free is the space apps may still use in bytes, counting what the
	// system can clear when it needs room, as Settings counts it.
	Free int64
}

// WiFiFinder is a Provider that also reaches phones over Wi-Fi by itself:
// iPhones and iPads that usbmuxd lists over the network. Those include
// phones that are not the person's, such as a family member's iPad that was
// once paired with this computer, so the provider leaves a phone it reaches
// only over Wi-Fi alone until the gateway says the phone is the person's:
// it lists that phone with SetupConfirmWiFi, having read no more than its
// name, model and OS version, and neither prepares nor opens it. A phone
// on a cable is always prepared and opened, as before. A phone the gateway
// told it to Forget (Forgetter) it does not list over Wi-Fi at all.
type WiFiFinder interface {
	// SetWiFi turns using phones over Wi-Fi on or off; off, the provider
	// lists phones on a cable only. It starts off.
	SetWiFi(on bool)
	WiFiUser
}

// WiFiUser is a Provider that waits for the gateway to say a phone it
// reaches only over the network is the person's (WiFiFinder; Android's,
// for a phone that Pinky has no identity mark of yet), listing it with
// SetupConfirmWiFi until then.
type WiFiUser interface {
	// UseOverWiFi says a phone is the person's: Pinky used it before, it
	// was on a cable, or the person chose to use it. The provider then
	// prepares and opens it over Wi-Fi too.
	UseOverWiFi(id string)
}

// NewPhoneHolder is a WiFiUser that can also leave alone a phone it has
// not used that it reaches on a cable or on this computer, as the person
// chooses in Settings › Phones (Android: a phone plugged in, an emulator
// another tool started). Holding, it lists such a phone with
// SetupConfirmNew, having read no more than its name, model and OS
// version, and neither marks, prepares nor opens it until the gateway
// says the phone is the person's (UseOverWiFi). A virtual phone the person
// started or used from Add phone (VirtualLauncher.StartVirtual) is theirs.
type NewPhoneHolder interface {
	// SetAutoAdd turns adding new phones automatically on, which is how a
	// provider starts, or off.
	SetAutoAdd(on bool)
	// Unuse takes back UseOverWiFi for a phone the gateway forgot by
	// itself (an emulator that went away, whose next run is likely
	// another phone under the same id): held, the provider lists it as
	// new again when it comes back.
	Unuse(id string)
}

// PhoneTruster is a Provider that checks that a phone reached over the
// network is the one Pinky set up under its id, and lists one that is not
// with SetupPhoneChanged.
type PhoneTruster interface {
	// TrustPhone takes the phone now listed under id as the person's, as
	// the person chose on its page after resetting it or pairing it again:
	// Pinky marks it anew and opens it.
	TrustPhone(ctx context.Context, id string) error
}

// DeviceServiceRestarter is a Provider whose phones go through a service of
// the computer that it can restart when that service lost a phone
// (SetupDeviceService): usbmuxd on a Mac. The system asks an administrator
// to allow it, unless the person allowed restarts without a password
// (QuietDeviceServiceRestarter), and every phone of the platform, also on
// a cable, disconnects for a moment.
type DeviceServiceRestarter interface {
	// RestartDeviceService restarts the service. reason is shown in the
	// system's request for an administrator's password. It returns
	// ErrCanceled when the person declines.
	RestartDeviceService(ctx context.Context, reason string) error
}

// ServerRestarter is a Provider whose phones go through a server on the
// computer that the person can have it restart when the server cannot
// reach the phones on the network (SetupServerNoNetwork): Android's adb
// server. Every phone on that server, also on a cable, and every other
// program using it (Android Studio, scrcpy) disconnects.
type ServerRestarter interface {
	// RestartServer stops the server, whoever started it, and starts the
	// provider's own. It returns ErrUnsupported when the server is not one
	// the provider can start, as one on another computer.
	RestartServer(ctx context.Context) error
}

// QuietDeviceServiceRestarter is a DeviceServiceRestarter that the person
// can allow, once, to restart the service without asking for an
// administrator's password each time: on a Mac, a sudoers rule that lets
// the person's account run exactly `/usr/bin/killall usbmuxd`. Allowing it
// and taking it back each ask an administrator once. While it is allowed,
// RestartDeviceService asks nobody, and the gateway may restart the
// service by itself when it lost a phone an agent uses.
type QuietDeviceServiceRestarter interface {
	// QuietRestart reports whether the provider can restart the service
	// without a password at all (supported: on a Mac), and whether the
	// person allowed it (allowed). Allowed is false until they do.
	QuietRestart() (supported, allowed bool)
	// AllowQuietRestart allows (on) or stops allowing restarts without a
	// password. The system asks an administrator, showing reason. It
	// returns ErrCanceled when the person declines.
	AllowQuietRestart(ctx context.Context, on bool, reason string) error
	// RestartDeviceServiceQuietly restarts the service without asking
	// anyone, and fails when that is not allowed. Every phone of the
	// platform, also on a cable, disconnects for a moment.
	RestartDeviceServiceQuietly(ctx context.Context) error
}

// ErrCanceled is a request the person declined, such as the system's
// request for an administrator's password.
var ErrCanceled = errors.New("canceled")

// ErrPairedNotFound is wrapped by PairWithCode and Pairing.Wait when the
// phone paired but the driver could not find where to connect to it: its
// wireless debugging service did not show up on the network.
// WiFiConnector then connects with the address the person reads off the
// phone.
var ErrPairedNotFound = errors.New("the phone paired, but its wireless debugging address was not found on the network")

// Why pairing over Wi-Fi failed, wrapped by PairWithCode and Pairing.Wait
// with the pairing tool's own words. adb says the same when the phone
// refused the code and when the connection dropped, so ErrPairRejected
// covers both.
var (
	// ErrPairNotListening: nothing at the address took the connection, as
	// a wrong port, or a pairing dialog or QR screen the phone closed.
	ErrPairNotListening = errors.New("nothing at that address takes pairing requests")
	// ErrPairUnreachable: the address did not answer.
	ErrPairUnreachable = errors.New("the phone did not answer at that address")
	// ErrPairRejected: the phone ended the pairing: a wrong code, a port
	// that is not the pairing dialog's, or a connection that dropped.
	ErrPairRejected = errors.New("the phone ended the pairing")
	// ErrPairOldTool: the pairing tool cannot pair over Wi-Fi, as an adb
	// server older than platform-tools 30.
	ErrPairOldTool = errors.New("this computer's adb server cannot pair over Wi-Fi")
	// ErrPairNoNetwork: the pairing tool cannot reach the local network,
	// which Pinky reaches, as an adb server that lost macOS's Local Network
	// access, and the driver could not restart it. Also wrapped by the
	// driver's other connections at an address: WiFiConnector,
	// ConnectTailnet and the Android driver's own reconnects.
	ErrPairNoNetwork = errors.New("this computer's adb server cannot reach the local network")
)

// ConnectionChooser is a Provider that can reach a phone in more than one
// way and lets the person choose, per phone (iPhone: Xcode's CoreDevice
// protocol, or the WebDriverAgent helper). The choice takes effect at the
// next Open; the gateway closes the phone's session to apply it.
type ConnectionChooser interface {
	// Connections describes the ways to connect a phone, in the order the
	// person sees them, automatic first.
	Connections(ctx context.Context, id string) Connections
	// SetConnection chooses one by its ID; ConnectionAuto goes back to the
	// driver's own rule.
	SetConnection(id, way string) error
}

// ConnectionAuto is the ID of the driver's own choice.
const ConnectionAuto = ""

// Connections is what ConnectionChooser.Connections says about a phone.
type Connections struct {
	Chosen  string       // the person's choice, ConnectionAuto when none
	Current string       // the way the phone is reached now (its Info.Backend), "" when it is not
	Ways    []Connection // automatic first
}

// Connection is one way to connect a phone.
type Connection struct {
	ID        string // ConnectionAuto, or a backend name such as "coredevice" or "wda"
	Available bool   // it can be used with this phone now
	// Reason says why it cannot, as a code clients put into words:
	// "os_version" (the phone's OS is too old or too new for it),
	// "not_installed" (it needs an app on the phone that is not there),
	// "needs_setup" (the phone needs a step first, such as Developer Mode),
	// "offline" (the phone does not answer).
	Reason string
	Detail string // the same in a sentence, for logs and clients without words for Reason
}

// Errors drivers return. Wrap them with fmt.Errorf("...: %w", err).
var (
	ErrUnsupported = errors.New("not supported by this device or backend")
	ErrOffline     = errors.New("device offline")
	ErrLocked      = errors.New("device locked")
	// ErrPINNotEntered: Unlock stopped before entering anything, so no
	// attempt was used.
	ErrPINNotEntered = errors.New("the PIN was not entered")
	ErrNotFound      = errors.New("not found")
	// ErrBusy: another agent drives the phone, so this one may not act on
	// it until that one is done (BusyError says who).
	ErrBusy = errors.New("another agent is using the phone")
	// ErrStoppedOnPhone: the person stopped the agent's task on the phone
	// itself (Stop on Pinky on the phone's pill), and the task must end. A
	// driver returns it from Observe and the actions until the agent stops
	// working (WorkWatcher).
	ErrStoppedOnPhone = errors.New("the person stopped this task on the phone")
	// ErrConnDropped: the connection to the phone closed before the phone
	// answered a request that is safe to send again (opening an app), and
	// it did so again when the driver sent the request once more on a new
	// connection. Whether the phone did it is not known, but the caller
	// may simply try again.
	ErrConnDropped = errors.New("the connection to the phone dropped before it answered")
)

// RetryAfterError is an error of Observe that says when the driver asks
// the phone again: a read sooner fails at once, without asking it, as an
// iPhone's reads do while its accessibility service does not answer
// (GitHub issues #273 and #381). What reads the screen on its own, with no
// agent waiting for the answer (the task's recording), waits RetryAfter
// before it reads again. Find it with errors.As.
type RetryAfterError interface {
	error
	RetryAfter() time.Duration
}

// BusyError is ErrBusy with who holds the phone: By "phone" for Pinky on
// the phone running a task of its own, Task that task's name when it has
// one. A driver returns it from Observe and the actions while an agent
// works on a phone another agent holds; nothing was done.
type BusyError struct {
	By   string // "phone" (Pinky on the phone) or "computer" (another computer)
	Task string
}

func (e *BusyError) Error() string {
	who := "Pinky on another computer is using the phone"
	if e.By == "phone" {
		who = "Pinky on the phone is running a task"
	}
	if e.Task != "" {
		who += fmt.Sprintf(" (%q)", e.Task)
	}
	return who + "; nothing was done, and the phone stays busy until that task ends"
}

func (e *BusyError) Is(target error) bool { return target == ErrBusy }

// SetupError is a Provider.Open that failed because the phone waits for the
// person to do a step first, the way Info.Setup and Info.Detail name a step
// for a listed phone: the gateway shows the phone as needing setup at once,
// without waiting for the next List to say so. Err is the driver's own
// error.
type SetupError struct {
	Setup  string // a Setup* step
	Detail string // what to do, in a sentence
	Err    error
}

func (e *SetupError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Detail
}

func (e *SetupError) Unwrap() error { return e.Err }

// Checkups. A phone's checkup checks, item by item and for real, what
// Pinky needs on it (a key that does nothing to see that input works, a
// screenshot, the companion app), and says what to do about each item
// that fails. The client's checkup page and the last step of Add phone
// show it.

// CheckStatus is how one item of a checkup went.
type CheckStatus string

// Check statuses.
const (
	CheckPass CheckStatus = "pass" // it works
	CheckFail CheckStatus = "fail" // it does not work; Fix says what to do
	CheckWarn CheckStatus = "warn" // it works, with a limit the person may want to lift
	CheckSkip CheckStatus = "skip" // not checked: it does not apply, or an earlier item must pass first
)

// Check is one item of a phone's checkup.
type Check struct {
	// ID says what was checked: one of the Check* names below, or one a
	// driver adds (clients show items they do not know by Detail).
	ID     string
	Status CheckStatus
	// Fix names what to do about an item that failed or has a limit, a
	// code clients put into steps and buttons in their own words (the
	// Fix* names below); "" when there is nothing to do.
	Fix string
	// Detail is what the driver found, in its own words and in English:
	// an error, or a fact such as "adb server version 41".
	Detail string
}

// What a checkup checks, in Check.ID.
const (
	CheckHost         = "host"          // the computer has what the phone's platform needs (driver.HostChecker): Fix is what it lacks
	CheckADB          = "adb"           // Android: the adb server answers
	CheckConnection   = "connection"    // the phone is connected and answers
	CheckAuthorized   = "authorized"    // the phone allows this computer (USB debugging allowed, trusted)
	CheckCompanion    = "companion"     // Android: Pinky on the phone is installed, current and on
	CheckInput        = "input"         // taps, swipes and keys reach the phone
	CheckScreen       = "screen"        // screenshots and the live picture
	CheckBackground   = "background"    // agents can work on a background display
	CheckWiFi         = "wifi"          // the phone can be paired and used over Wi-Fi
	CheckLocalNetwork = "local_network" // macOS: Pinky may look for phones on the local network
)

// What to do, in Check.Fix.
const (
	FixReconnect        = "reconnect"          // connect the phone again: plug it in, or turn Wi-Fi debugging back on
	FixAuthorize        = "authorize"          // allow this computer on the phone (Allow USB debugging, Trust)
	FixUSBPermission    = "usb_permission"     // Linux: the computer may not open the phone's USB device (udev rules)
	FixUSBDriver        = "usb_driver"         // Windows: the phone's USB debugging has no driver
	FixInstallCompanion = "install_companion"  // install Pinky on the phone
	FixUpdateCompanion  = "update_companion"   // update it to the version Pinky carries
	FixTurnOnCompanion  = "turn_on_companion"  // turn its accessibility service on
	FixInputPermission  = "input_permission"   // the phone refuses input from the computer (Xiaomi's USB debugging (Security settings), ColorOS's permission monitoring)
	FixVideoEncoder     = "video_encoder"      // the phone's video encoder fails: the live picture is replaced by still pictures
	FixScreenshot       = "screenshot"         // the phone sends no screenshots
	FixNewerAndroid     = "newer_android"      // the item needs a newer Android version than the phone has
	FixUnlockedOnly     = "unlocked_only"      // background work only while the phone is unlocked (Android 11 and 12)
	FixWirelessDebug    = "wireless_debugging" // turn on Wireless debugging and pair the phone, to use it over Wi-Fi
	FixLocalNetwork     = "local_network"      // allow Pinky under Privacy & Security › Local Network
	FixLocked           = "locked"             // unlock the phone, then check again
	FixRestart          = "restart"            // restart the phone: a setting it has takes effect only then
	FixSameNetwork      = "same_network"       // put the phone on the same Wi-Fi as this computer, one that lets devices reach each other
	FixWiFiSetting      = "wifi_setting"       // turn on Use iPhones and iPads over Wi-Fi in Settings › Phones

	// FixTurnOnCompanionByHand: turn Pinky on the phone's accessibility
	// service on in the phone's accessibility settings, by hand: the phone
	// does not let Pinky do it over USB debugging (CompanionManual).
	FixTurnOnCompanionByHand = "turn_on_companion_by_hand"
	// FixReinstallCompanionByHand: uninstall Pinky on the phone by hand,
	// which deletes its data, then install the version Pinky carries: the
	// installed one is newer and signed with another key, which Pinky cannot
	// replace (CompanionNewerElsewhere).
	FixReinstallCompanionByHand = "reinstall_companion_by_hand"
)

// Setup steps of Android phones, in Info.Setup with the Setup constants:
// what the computer, not the phone, lacks. A checkup's fix for a phone
// that is not online is its Info.Setup.
const (
	SetupUSBPermission = FixUSBPermission // Linux: no udev rule for the phone, or not in the plugdev group
	SetupUSBDriver     = FixUSBDriver     // Windows: no driver for the phone's USB debugging interface
)

// Checkup is a phone's checkup, as its driver ran it.
type Checkup struct {
	// Family names the maker's system the phone runs, for steps that
	// differ between makers: "xiaomi" (HyperOS, MIUI), "oppo" (ColorOS,
	// OxygenOS, realme UI), "vivo" (OriginOS, Funtouch OS), "honor"
	// (MagicOS), "huawei" (EMUI, HarmonyOS), "samsung" (One UI), "pixel";
	// "" for stock Android and others, such as a Xiaomi phone that runs
	// LineageOS.
	Family string
	// System is that system and its version as the phone names it, for
	// people to read ("HyperOS 2.0", "LineageOS 23.0"); "" when unknown.
	System string
	Checks []Check
}

// Checker is a Device that runs its own checkup. It must not change
// anything on the phone the person would notice: no taps, no settings, no
// installs.
type Checker interface {
	Checkup(ctx context.Context) (Checkup, error)
}
