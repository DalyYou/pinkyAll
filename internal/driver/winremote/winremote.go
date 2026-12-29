// Package winremote drives Windows PCs on the LAN through the TCP command
// server in windows_remote/server.py (which runs winapp ui on the remote
// machine). The screen is mirrored either through a WebRTC viewer against
// signaling_server.py + screen_agent.py (the default when a signal URL is
// configured, also carrying pointer/keyboard input over its DataChannel), or
// through the HTTP MJPEG stream as a fallback. Pinky is a plain client: no
// tunnel and no agent installed here.
package winremote

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/mjpeg"
	"github.com/DIYgod/pinky/internal/screen"
	"github.com/DIYgod/pinky/internal/webrtcscreen"
)

const (
	execTimeout = 30 * time.Second
	dialTimeout = 5 * time.Second
	maxLine     = 64 << 20 // file downloads carry base64
	// defaultStreamResolution is the initial output size Pinky asks
	// screen_agent.py for. 1280x720 keeps the remote capture, VP8 encode and
	// decode quick and fits the 1.5 Mbps WebRTC bitrate better than 1080p;
	// the mirror's ⋯ menu still offers 1920x1080 and other presets.
	defaultStreamResolution = "1280x720"
	// portalControlPort is the control server port the portal probes for
	// reachability, used as the default control address for discovered agents.
	portalControlPort = "5005"
	// remoteShotDir is the absolute folder on the remote Windows PC where
	// winapp ui screenshot writes whole-desktop PNGs, so get_file finds them
	// regardless of the server.py process's working directory.
	remoteShotDir = `C:\Temp`
)

var desktopHWNDPattern = regexp.MustCompile(`HWND\s+(\d+)`)

// entry is one remote Windows PC the person added.
type entry struct {
	Control     string `json:"control"` // "host:port" of server.py
	Token       string `json:"token"`
	MJPEG       string `json:"mjpeg"` // http://host:port of screen_agent.py (fallback)
	Signal      string `json:"signal,omitempty"`      // http://host:port of signaling_server.py
	SignalToken string `json:"signal_token,omitempty"` // token for signaling (defaults to Token)
	DeviceName  string `json:"device_name,omitempty"`  // screen_agent --device-name, for /api/agents/list
	Resolution  string `json:"resolution,omitempty"`  // last chosen WebRTC stream resolution preset
	Name        string `json:"name,omitempty"`
}

// Provider lists Windows PCs reached by a TCP command server and a WebRTC or
// MJPEG screen stream. It keeps them in a JSON file next to Pinky's other data.
type Provider struct {
	Path string // the JSON file; empty means do not persist (tests)

	log *slog.Logger

	mu        sync.Mutex
	list      []entry
	forgot    map[string]bool
	discovered map[string]entry // agents found from signaling, keyed by Control

	cacheMu    sync.Mutex
	agentCache agentCache
}

type agentCache struct {
	at          time.Time
	base, token string
	agents      []webrtcscreen.Agent
}

// NewProvider returns a provider that keeps its devices in path.
func NewProvider(path string) *Provider {
	return &Provider{Path: path, forgot: map[string]bool{}, discovered: map[string]entry{}}
}

// SetLogger sets where the provider writes problems reading or saving its
// file. nil writes nowhere.
func (p *Provider) SetLogger(log *slog.Logger) { p.log = log }

// Platform implements driver.Provider.
func (p *Provider) Platform() driver.Platform { return driver.Windows }

func (p *Provider) load() {
	if p.Path == "" || p.list != nil {
		return
	}
	b, err := os.ReadFile(p.Path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && p.log != nil {
			p.log.Warn("winremote: reading the devices", "err", err)
		}
		p.list = []entry{}
		return
	}
	var list []entry
	if err := json.Unmarshal(b, &list); err != nil {
		if p.log != nil {
			p.log.Warn("winremote: the devices file is broken", "err", err)
		}
		p.list = []entry{}
		return
	}
	p.list = list
}

func (p *Provider) save() error {
	if p.Path == "" {
		return nil
	}
	b, err := json.MarshalIndent(p.list, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(p.Path), 0o700); err != nil {
		return err
	}
	tmp := p.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.Path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// setResolution remembers the person's stream resolution choice in the
// devices file, so it is re-applied on the next open and after a restart.
func (p *Provider) setResolution(control, preset string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.load()
	for i := range p.list {
		if p.list[i].Control == control {
			if p.list[i].Resolution == preset {
				return nil
			}
			p.list[i].Resolution = preset
			return p.save()
		}
	}
	return nil
}

func (p *Provider) info(e entry) driver.Info {
	name := e.Name
	if name == "" {
		name = "Windows PC (" + e.Control + ")"
	}
	return driver.Info{
		ID:         e.Control,
		Platform:   driver.Windows,
		Name:       name,
		Backend:    "winapp",
		Connection: "remote",
		State:      driver.StateOnline,
		Detail:     e.MJPEG,
	}
}

// List implements driver.Provider. It merges the saved PCs with the agents
// currently registered on the signaling server, so every portal agent shows up
// in Pinky with the same hostname, without adding each PC by hand.
func (p *Provider) List(ctx context.Context) ([]driver.Info, error) {
	p.mu.Lock()
	p.load()
	saved := append([]entry(nil), p.list...)
	forgot := make(map[string]bool, len(p.forgot))
	for k, v := range p.forgot {
		forgot[k] = v
	}
	p.mu.Unlock()

	discovered := p.discover(ctx)
	p.mu.Lock()
	p.discovered = discovered
	p.mu.Unlock()

	out := make([]driver.Info, 0, len(saved)+len(discovered))
	seen := map[string]bool{}
	for _, e := range saved {
		if forgot[e.Control] {
			continue
		}
		if d, ok := discovered[e.Control]; ok {
			// Keep the saved PC's token, MJPEG and resolution choice, but
			// show the live hostname from the agent registry.
			e.DeviceName, e.Name = d.DeviceName, d.Name
		}
		out = append(out, p.info(e))
		seen[e.Control] = true
	}
	for control, e := range discovered {
		if !seen[control] && !forgot[control] {
			out = append(out, p.info(e))
		}
	}
	return out, nil
}

// discover reads /api/agents/list from the signal URL of the first saved PC
// and builds an entry for each agent, keyed by its control address. It returns
// an empty map when no signal URL is configured or the registry is unreachable.
func (p *Provider) discover(ctx context.Context) map[string]entry {
	p.mu.Lock()
	p.load()
	var signal, signalToken string
	for _, e := range p.list {
		if e.Signal != "" {
			signal, signalToken = e.Signal, firstNonEmpty(e.SignalToken, e.Token)
			break
		}
	}
	byHost := map[string]entry{}
	for _, e := range p.list {
		if host, _, err := net.SplitHostPort(e.Control); err == nil {
			byHost[host] = e
		}
	}
	p.mu.Unlock()
	if signal == "" {
		return nil
	}
	agents := p.agents(ctx, signal, signalToken)
	out := make(map[string]entry, len(agents))
	for _, a := range agents {
		if a.IP == "" || a.DeviceName == "" {
			continue
		}
		control := a.IP + ":" + portalControlPort
		if saved, ok := byHost[a.IP]; ok {
			control = saved.Control
		}
		out[control] = entry{
			Control: control, Token: signalToken, Signal: signal,
			SignalToken: signalToken, DeviceName: a.DeviceName,
			Name: a.DeviceName + " (" + control + ")",
			Resolution: defaultStreamResolution,
		}
	}
	return out
}

// agents reads the signaling server's agent registry with a short TTL cache,
// so the periodic device listing does not hammer it.
func (p *Provider) agents(ctx context.Context, base, token string) []webrtcscreen.Agent {
	p.cacheMu.Lock()
	c := p.agentCache
	p.cacheMu.Unlock()
	if c.base == base && c.token == token && time.Since(c.at) < 3*time.Second {
		return c.agents
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	list, err := webrtcscreen.Agents(cctx, base, token)
	if err != nil {
		if p.log != nil {
			p.log.Warn("winremote: reading the agent registry", "err", err)
		}
		return c.agents // keep last known agents on a transient failure
	}
	p.cacheMu.Lock()
	p.agentCache = agentCache{at: time.Now(), base: base, token: token, agents: list}
	p.cacheMu.Unlock()
	return list
}

// Open implements driver.Provider.
func (p *Provider) Open(ctx context.Context, id string) (driver.Device, error) {
	p.mu.Lock()
	p.load()
	var found *entry
	for i := range p.list {
		if p.list[i].Control == id && !p.forgot[id] {
			found = &p.list[i]
			break
		}
	}
	if found == nil {
		if d, ok := p.discovered[id]; ok && !p.forgot[id] {
			e := d
			found = &e
		}
	}
	p.mu.Unlock()
	if found == nil {
		return nil, fmt.Errorf("%s is not a Windows PC Pinky knows: %w", id, driver.ErrNotFound)
	}
	return &Device{
		info: p.info(*found), control: found.Control, token: found.Token,
		mjpeg: found.MJPEG, signal: found.Signal,
		signalToken: firstNonEmpty(found.SignalToken, found.Token),
		deviceName:  found.DeviceName,
		resolution:  firstNonEmpty(found.Resolution, defaultStreamResolution),
		provider: p, log: p.log,
	}, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ConnectWin implements driver.WinRemoteConnector's Windows counterpart. It
// checks the addresses, asks the PC for its hostname (also used as the
// screen_agent device name) and saves the entry. signal and signalToken are
// optional: when signal is set, Stream and input go through WebRTC.
func (p *Provider) ConnectWin(ctx context.Context, control, token, mjpeg, signal, signalToken string) (driver.Info, error) {
	e, err := checkAddresses(control, token, mjpeg, signal, signalToken)
	if err != nil {
		return driver.Info{}, err
	}
	// Ask the PC for its hostname, once, so several PCs have distinct names
	// and so /api/agents/list can match the right screen_agent. When the
	// control port is unreachable, fall back to the signaling agent registry
	// by IP (the same source the portal uses).
	name, _ := hostname(ctx, e)
	if name == "" && e.Signal != "" {
		host, _, _ := net.SplitHostPort(e.Control)
		for _, a := range p.agents(ctx, e.Signal, e.SignalToken) {
			if a.IP == host && a.DeviceName != "" {
				name = a.DeviceName
				break
			}
		}
	}
	if name != "" {
		e.DeviceName = name
		e.Name = name + " (" + e.Control + ")"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.load()
	for i := range p.list {
		if p.list[i].Control == e.Control {
			e.Resolution = p.list[i].Resolution
			p.list[i] = e
			if err := p.save(); err != nil {
				return driver.Info{}, err
			}
			delete(p.forgot, e.Control)
			return p.info(e), nil
		}
	}
	p.list = append(p.list, e)
	if err := p.save(); err != nil {
		return driver.Info{}, err
	}
	delete(p.forgot, e.Control)
	return p.info(e), nil
}

func checkAddresses(control, token, mjpeg, signal, signalToken string) (entry, error) {
	control = strings.TrimSpace(control)
	token = strings.TrimSpace(token)
	mjpeg = strings.TrimSpace(mjpeg)
	signal = strings.TrimSpace(signal)
	signalToken = strings.TrimSpace(signalToken)
	if control == "" || token == "" {
		return entry{}, errors.New("enter the control address and token")
	}
	if host, port, err := net.SplitHostPort(control); err != nil || host == "" || port == "" {
		return entry{}, fmt.Errorf("control address %q: expected host:port", control)
	}
	if mjpeg != "" {
		u, err := url.Parse(mjpeg)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return entry{}, fmt.Errorf("MJPEG URL %q: expected an http or https URL", mjpeg)
		}
	}
	if signal != "" {
		u, err := url.Parse(signal)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return entry{}, fmt.Errorf("signal URL %q: expected an http or https URL", signal)
		}
	}
	if mjpeg == "" && signal == "" {
		return entry{}, errors.New("enter a signal URL or an MJPEG screen URL")
	}
	return entry{
		Control: control, Token: token, MJPEG: strings.TrimRight(mjpeg, "/"),
		Signal: strings.TrimRight(signal, "/"), SignalToken: firstNonEmpty(signalToken, token),
		Resolution: defaultStreamResolution,
	}, nil
}

// Forget implements driver.Forgetter.
func (p *Provider) Forget(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.load()
	p.forgot[id] = true
	kept := p.list[:0]
	for _, e := range p.list {
		if e.Control != id {
			kept = append(kept, e)
		}
	}
	p.list = kept
	if err := p.save(); err != nil && p.log != nil {
		p.log.Warn("winremote: saving after a removal", "err", err)
	}
}

// Remember implements driver.Forgetter.
func (p *Provider) Remember(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.forgot, id)
}

// Disconnect implements driver.Forgetter.
func (p *Provider) Disconnect(ctx context.Context, id string) error { return nil }

// hostname asks the remote PC for its name with a short timeout.
func hostname(ctx context.Context, e entry) (string, error) {
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := (&client{addr: e.Control, token: e.Token}).exec(c, "hostname")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(r.Stdout), nil
}

// reply is one JSON line from server.py.
type reply struct {
	OK         bool   `json:"ok"`
	ExitCode   *int   `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	TimedOut   bool   `json:"timed_out"`
	Error      string `json:"error"`
	Action     string `json:"action"`
	FileName   string `json:"file_name"`
	ContentB64 string `json:"content_b64"`
	TS         string `json:"ts"`
}

func (r reply) err() error {
	if r.OK {
		return nil
	}
	if r.Error != "" {
		return errors.New(r.Error)
	}
	return errors.New("winremote: command failed")
}

// client speaks the TCP JSON-lines protocol of windows_remote/server.py.
// One connection per request keeps it stateless and safe across goroutines.
type client struct {
	addr  string
	token string
}

func (c *client) call(ctx context.Context, req map[string]any) (reply, error) {
	d := net.Dialer{Timeout: dialTimeout}
	conn, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return reply{}, fmt.Errorf("winremote: %w", err)
	}
	defer conn.Close()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(execTimeout)
	}
	conn.SetDeadline(deadline)
	req["token"] = c.token
	b, err := json.Marshal(req)
	if err != nil {
		return reply{}, err
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return reply{}, fmt.Errorf("winremote: %w", err)
	}
	line, err := bufio.NewReaderSize(conn, 64<<10).ReadString('\n')
	if err != nil {
		return reply{}, fmt.Errorf("winremote: %w", err)
	}
	var r reply
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &r); err != nil {
		return reply{}, fmt.Errorf("winremote: bad reply: %w", err)
	}
	return r, r.err()
}

func (c *client) exec(ctx context.Context, command string) (reply, error) {
	return c.call(ctx, map[string]any{"action": "exec", "command": command})
}

func (c *client) getFile(ctx context.Context, path string) ([]byte, error) {
	r, err := c.call(ctx, map[string]any{"action": "get_file", "path": path})
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(r.ContentB64)
}

// liveFrame is the read-only part of *webrtcscreen.Viewer that Observe,
// Screenshot and FrameShooter reuse when the WebRTC mirror is already open.
type liveFrame interface {
	Snapshot(context.Context) (image.Image, error)
	Size() (int, int)
	Err() error
}

// Device is an open session with one remote Windows PC.
type Device struct {
	info        driver.Info
	control     string
	token       string
	mjpeg       string
	signal      string
	signalToken string
	deviceName  string
	resolution  string
	provider    *Provider
	log         *slog.Logger
	mu          sync.Mutex
	closed      bool
	hwnd        string // cached Program Manager HWND

	vmu    sync.Mutex
	viewer *webrtcscreen.Viewer // shared WebRTC viewer for Stream and input

	// shotFn, when set in tests, replaces the WebRTC frame fallback so the
	// control-down path can be exercised without a live signaling server.
	shotFn func(context.Context) (image.Image, error)
	// frameStub, when set in tests, stands in for the live WebRTC viewer so
	// the fast frame path can be exercised without a signaling server.
	frameStub liveFrame
}

var _ driver.FrameShooter = (*Device)(nil)

// liveViewer returns the shared WebRTC viewer when it is already open, without
// starting a new signaling session (which would churn the shared session).
func (d *Device) liveViewer() liveFrame {
	d.vmu.Lock()
	defer d.vmu.Unlock()
	if d.frameStub != nil {
		if d.frameStub.Err() == nil {
			return d.frameStub
		}
		return nil
	}
	if d.viewer != nil && d.viewer.Err() == nil {
		return d.viewer
	}
	return nil
}

func (d *Device) clearDesktopHWND() {
	d.mu.Lock()
	d.hwnd = ""
	d.mu.Unlock()
}

// SetStreamResolution implements driver.StreamResolutionSetter: it asks
// screen_agent.py for a new encoded output size over the "input" DataChannel,
// and remembers the choice so it is re-applied on reconnect and restart.
func (d *Device) SetStreamResolution(ctx context.Context, preset string) error {
	if !driver.ValidStreamResolutionPreset(preset) {
		return fmt.Errorf("winremote: invalid resolution preset %q", preset)
	}
	if d.signal == "" {
		return errNoSignal
	}
	v, err := d.ensureViewer(ctx)
	if err != nil {
		return err
	}
	if err := v.SetResolution(preset); err != nil {
		return err
	}
	d.mu.Lock()
	d.resolution = preset
	d.mu.Unlock()
	if d.provider != nil {
		return d.provider.setResolution(d.control, preset)
	}
	return nil
}

// StreamResolution implements driver.StreamResolutionSetter. An empty saved
// choice means the agent's own default, which the client calls "native".
func (d *Device) StreamResolution() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.resolution == "" {
		return "native"
	}
	return d.resolution
}

func (d *Device) Info() driver.Info { return d.info }

// ensureViewer returns the shared WebRTC viewer, opening it on first use or
// after the previous session ended. Open waits for the first VP8 key frame,
// so the mirror's first picture is ready when Stream returns.
func (d *Device) ensureViewer(ctx context.Context) (*webrtcscreen.Viewer, error) {
	if d.signal == "" {
		return nil, errors.New("winremote: no signal URL configured")
	}
	d.vmu.Lock()
	defer d.vmu.Unlock()
	if d.viewer != nil && d.viewer.Err() == nil {
		return d.viewer, nil
	}
	d.mu.Lock()
	preset := d.resolution
	d.mu.Unlock()
	if !driver.ValidStreamResolutionPreset(preset) {
		preset = defaultStreamResolution
	}
	// A viewer disconnect makes signaling_server.py close the session and the
	// agent re-register under a new session_id. An offer can land on a session
	// the agent has just abandoned; retry with a fresh /api/agents/list lookup
	// instead of waiting out a long timeout while the mirror's retry loop keeps
	// tearing down the next session.
	deadline := time.Now().Add(20 * time.Second)
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		left := time.Until(deadline)
		if left < 2*time.Second {
			break
		}
		if left > 10*time.Second {
			left = 10 * time.Second
		}
		cctx, cancel := context.WithTimeout(ctx, left)
		// Open sends the preset as the first control message when the
		// DataChannel opens, before the first frame is encoded, matching the
		// web viewer's channel.onopen hook.
		v, err := webrtcscreen.Open(cctx, d.signal, d.signalToken, d.deviceName, "", preset, d.log)
		cancel()
		if err == nil {
			d.viewer = v
			return v, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if d.log != nil {
			d.log.Debug("winremote: WebRTC open failed, retrying with a fresh session", "err", err, "attempt", attempt+1)
		}
		// Back off between attempts so a churning viewer doesn't keep
		// triggering a signaling session close/re-register cycle.
		backoff := time.Duration(attempt+1) * 250 * time.Millisecond
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if lastErr == nil {
		lastErr = errors.New("winremote: WebRTC open timed out")
	}
	return nil, lastErr
}

// inputViewer returns the WebRTC viewer for DataChannel input, or errNoSignal
// when this PC was added without a signal URL (the legacy server.py path).
var errNoSignal = errors.New("winremote: no signal URL")

func (d *Device) inputViewer(ctx context.Context) (*webrtcscreen.Viewer, error) {
	if d.signal == "" {
		return nil, errNoSignal
	}
	return d.ensureViewer(ctx)
}

// ratio maps a point in the video's own pixels to the 0..1 coordinates
// input_bridge.py expects.
func ratio(p screen.Point, w, h int) (float64, float64, error) {
	if w <= 0 || h <= 0 {
		return 0, 0, errors.New("winremote: video size unknown")
	}
	x := float64(p.X) / float64(w)
	y := float64(p.Y) / float64(h)
	return math.Max(0, math.Min(1, x)), math.Max(0, math.Min(1, y)), nil
}

func (d *Device) cli() *client { return &client{addr: d.control, token: d.token} }

// winapp runs a winapp ui command and returns its stdout.
func (d *Device) winapp(ctx context.Context, args ...string) (string, error) {
	parts := append([]string{"winapp", "ui"}, args...)
	r, err := d.cli().exec(ctx, quoteCmd(parts))
	if err != nil {
		return "", err
	}
	return r.Stdout, nil
}

// RunWinApp implements driver.WinAppRunner: it runs `winapp ui args...`
// on the remote PC through server.py and returns what the command printed.
// A non-zero exit code is a result, not an error; a command the server
// stopped at its timeout comes back with TimedOut set and what it printed
// so far. Bad args are refused here too, as a fallback to the gateway.
func (d *Device) RunWinApp(ctx context.Context, args []string) (driver.WinAppResult, error) {
	if err := driver.ValidateWinApp(args); err != nil {
		return driver.WinAppResult{}, err
	}
	r, err := d.cli().exec(ctx, quoteCmd(append([]string{"winapp", "ui"}, args...)))
	res := driver.WinAppResult{Stdout: r.Stdout, Stderr: r.Stderr, TimedOut: r.TimedOut}
	if r.ExitCode != nil {
		res.ExitCode = *r.ExitCode
	}
	if err != nil {
		if r.TimedOut {
			return res, nil
		}
		return driver.WinAppResult{}, err
	}
	return res, nil
}

// quoteCmd quotes arguments for a Windows cmd.exe command line.
func quoteCmd(parts []string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || strings.ContainsAny(p, " \t\"&|^<>") {
			p = `"` + strings.ReplaceAll(p, `"`, `\"`) + `"`
		}
		out = append(out, p)
	}
	return strings.Join(out, " ")
}

// Observe reads the window list and the foreground app. Element trees are not
// yet available on this path; the picture comes from Screenshot and Stream.
// Neither winapp command is fatal on its own: the MJPEG screen stream can
// still answer for the app's window list, and a failing window list must not
// turn a readable screen into a 0x0 blank one.
func (d *Device) Observe(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, error) {
	out, winErr := d.winapp(ctx, "list-windows", "--json")
	var app screen.App
	if winErr == nil {
		if windows := parseWindows(out); len(windows) > 0 {
			app.Name = windows[0].Title
			app.ID = windows[0].Process
		}
	}
	// When the control port cannot answer, keep a stable app identity so the
	// gateway's recordableScreen/mayCapture and errNoAppShot check accept the
	// read instead of rejecting a screen it cannot name.
	if app.Name == "" && app.ID == "" {
		app.Name = firstNonEmpty(d.deviceName, d.info.Name)
	}
	sc := &screen.Screen{App: app, Orientation: "landscape", CapturedAt: time.Now()}
	// Observe only needs the screen's dimensions: the WebRTC viewer's size and
	// the gateway's live frame are the same coordinates input uses, so reuse
	// them instead of taking a slow whole-desktop screenshot every read.
	if v := d.liveViewer(); v != nil {
		if w, h := v.Size(); w > 0 && h > 0 {
			sc.Width, sc.Height = w, h
			return sc, nil
		}
	}
	if opt.Frame != nil {
		if img, err := opt.Frame(ctx); err == nil {
			b := img.Bounds()
			if b.Dx() > 0 && b.Dy() > 0 {
				sc.Width, sc.Height = b.Dx(), b.Dy()
				return sc, nil
			}
		}
	}
	img, shotErr := d.Screenshot(ctx)
	if shotErr != nil && opt.Frame != nil {
		img, shotErr = opt.Frame(ctx)
	}
	if shotErr != nil {
		if winErr != nil {
			return nil, fmt.Errorf("winremote: list-windows: %v; screenshot: %w", winErr, shotErr)
		}
		return nil, shotErr
	}
	b := img.Bounds()
	sc.Width, sc.Height = b.Dx(), b.Dy()
	return sc, nil
}

type windowInfo struct {
	HWND    int    `json:"hwnd,omitempty"`
	Title   string `json:"title"`
	Process string `json:"process"`
}

// desktopHWND returns the HWND of the "Program Manager" desktop window, which
// winapp ui screenshot -w needs to capture the entire screen (including the
// taskbar). Plain list-windows prints lines like:
//
//	HWND 66210: "Program Manager" (window, 6400x2160) [Progman] (explorer, PID 16744)
func (d *Device) desktopHWND(ctx context.Context) (string, error) {
	d.mu.Lock()
	hwnd := d.hwnd
	d.mu.Unlock()
	if hwnd != "" {
		return hwnd, nil
	}
	return d.fetchDesktopHWND(ctx)
}

func (d *Device) fetchDesktopHWND(ctx context.Context) (string, error) {
	out, err := d.winapp(ctx, "list-windows")
	if err != nil {
		return "", err
	}
	var hwnd string
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, `"Program Manager"`) && !strings.Contains(line, "[Progman]") {
			continue
		}
		if m := desktopHWNDPattern.FindStringSubmatch(line); m != nil {
			hwnd = m[1]
			break
		}
	}
	if hwnd == "" {
		for _, w := range parseWindows(out) {
			if w.HWND != 0 && (strings.Contains(w.Title, "Program Manager") || strings.EqualFold(w.Process, "Progman")) {
				hwnd = fmt.Sprint(w.HWND)
				break
			}
		}
	}
	if hwnd == "" {
		return "", errors.New("winremote: Program Manager HWND not found in list-windows")
	}
	d.mu.Lock()
	d.hwnd = hwnd
	d.mu.Unlock()
	return hwnd, nil
}

// parseWindows accepts both a bare array and a JSON object wrapping one, as
// winapp ui list-windows --json has printed across versions.
func parseWindows(out string) []windowInfo {
	raw := extractJSON(out)
	var windows []windowInfo
	if json.Unmarshal([]byte(raw), &windows) == nil {
		return windows
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &obj) == nil {
		for _, key := range []string{"windows", "items", "data", "result"} {
			var nested []windowInfo
			if v, ok := obj[key]; ok && json.Unmarshal(v, &nested) == nil {
				return nested
			}
		}
	}
	return nil
}

// extractJSON finds the first JSON array or object in a command's stdout.
func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	i := strings.IndexAny(s, "[{")
	if i < 0 {
		return s
	}
	return s[i:]
}

// Screenshot captures the whole desktop. When the WebRTC mirror is already
// open, one decoded VP8 key frame of that stream is fastest and shares the
// input's coordinates; otherwise it tries winapp ui screenshot, then one frame
// of the MJPEG stream, and finally the shared WebRTC stream (for agents whose
// control port is unreachable). It never opens a second session or reads from
// the stream's packet channel, which the gateway's video hub owns.
func (d *Device) Screenshot(ctx context.Context) (image.Image, error) {
	if v := d.liveViewer(); v != nil {
		if img, err := v.Snapshot(ctx); err == nil {
			return img, nil
		}
	}
	if img, err := d.winappScreenshot(ctx); err == nil {
		return img, nil
	} else if shot, ferr := d.mjpegScreenshot(ctx); ferr == nil {
		return shot, nil
	} else if shot, werr := d.webrtcScreenshot(ctx); werr == nil {
		return shot, nil
	} else {
		return nil, err // the winapp error says what went wrong on the PC
	}
}

// ScreenshotFromFrame implements driver.FrameShooter: approval cards, history
// and agents' screenshots come from the live video when the WebRTC mirror is
// open, so a read does not take repeated slow winapp screenshots.
func (d *Device) ScreenshotFromFrame(ctx context.Context, frame func(context.Context) (image.Image, error)) (image.Image, bool) {
	if d.liveViewer() == nil {
		return nil, false
	}
	img, err := frame(ctx)
	if err != nil || img == nil {
		return nil, false
	}
	return img, true
}

func (d *Device) webrtcScreenshot(ctx context.Context) (image.Image, error) {
	if d.shotFn != nil {
		return d.shotFn(ctx)
	}
	if d.signal == "" {
		return nil, errNoSignal
	}
	v, err := d.ensureViewer(ctx)
	if err != nil {
		return nil, err
	}
	return v.Snapshot(ctx)
}

func (d *Device) winappScreenshot(ctx context.Context) (image.Image, error) {
	hwnd, err := d.desktopHWND(ctx)
	if err != nil {
		return nil, err
	}
	remote := remoteShotDir + `\pinky_shot_` + fmt.Sprint(time.Now().UnixNano()) + `.png`
	_, _ = d.cli().exec(ctx, "if not exist "+remoteShotDir+" mkdir "+remoteShotDir)
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = d.cli().exec(cctx, "del /f /q "+quoteCmd([]string{remote}))
	}()
	if _, err := d.winapp(ctx, "screenshot", "-w", hwnd, "--capture-screen", "-o", remote); err != nil {
		// A cached HWND goes stale when Explorer restarts; drop it so the
		// next attempt resolves the current Program Manager window.
		d.clearDesktopHWND()
		fresh, ferr := d.fetchDesktopHWND(ctx)
		if ferr == nil && fresh != hwnd {
			if _, err := d.winapp(ctx, "screenshot", "-w", fresh, "--capture-screen", "-o", remote); err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}
	b, err := d.cli().getFile(ctx, remote)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(b))
}

// mjpegScreenshot grabs one JPEG frame from the screen agent's stream.
func (d *Device) mjpegScreenshot(ctx context.Context) (image.Image, error) {
	if d.mjpeg == "" {
		return nil, errors.New("winremote: no MJPEG URL")
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	src, err := mjpeg.Open(cctx, &http.Client{}, d.mjpeg)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	frame, err := src.Next(cctx)
	if err != nil {
		return nil, err
	}
	return frame.Decode()
}

// Touch injects raw pointer input from the mirror. With a signal URL, it goes
// over the WebRTC DataChannel with coordinates relative to the video frame,
// which input_bridge.py scales to the remote screen's capture bounds.
func (d *Device) Touch(ctx context.Context, a driver.TouchAction, p screen.Point) error {
	v, err := d.inputViewer(ctx)
	if err != nil {
		return err
	}
	w, h := v.Size()
	x, y, err := ratio(p, w, h)
	if err != nil {
		return err
	}
	switch a {
	case driver.TouchDown, driver.TouchMove:
		return v.SendInput(map[string]any{"type": "mouse_move", "x_ratio": x, "y_ratio": y})
	case driver.TouchUp:
		return v.SendInput(map[string]any{"type": "mouse_click", "x_ratio": x, "y_ratio": y, "button": "left", "count": 1})
	}
	return driver.ErrUnsupported
}

// MouseClick injects a single desktop mouse button click (right/middle/left)
// at a video pixel through input_bridge.py, with coordinates relative to the
// video frame like Touch.
func (d *Device) MouseClick(ctx context.Context, button driver.MouseButton, p screen.Point) error {
	v, err := d.inputViewer(ctx)
	if err != nil {
		return err
	}
	w, h := v.Size()
	x, y, err := ratio(p, w, h)
	if err != nil {
		return err
	}
	return v.SendInput(map[string]any{
		"type": "mouse_click", "x_ratio": x, "y_ratio": y,
		"button": string(button), "count": 1,
	})
}

// MouseScroll injects a wheel gesture at a video pixel through input_bridge.py,
// like a person scrolling the remote Windows desktop with the mouse wheel. The
// cursor is moved first so the wheel goes to the pointer, and no mouse click is
// sent (Touch's TouchUp would click at the pointer).
func (d *Device) MouseScroll(ctx context.Context, p screen.Point, dx, dy int) error {
	if dx == 0 && dy == 0 {
		return nil
	}
	v, err := d.inputViewer(ctx)
	if err != nil {
		return err
	}
	w, h := v.Size()
	x, y, err := ratio(p, w, h)
	if err != nil {
		return err
	}
	if err := v.SendInput(map[string]any{"type": "mouse_move", "x_ratio": x, "y_ratio": y}); err != nil {
		return err
	}
	return v.SendInput(map[string]any{
		"type": "mouse_wheel", "delta_y": dy, "delta_x": dx, "x_ratio": x, "y_ratio": y,
	})
}

// Tap injects a click at a video pixel through input_bridge.py when a signal
// URL is configured, or through Win32 on the remote PC otherwise.
func (d *Device) Tap(ctx context.Context, p screen.Point, opt driver.TapOptions) error {
	if v, err := d.inputViewer(ctx); err == nil {
		if opt.LongPress || opt.Taps() > 1 {
			return driver.ErrUnsupported
		}
		w, h := v.Size()
		x, y, err := ratio(p, w, h)
		if err != nil {
			return err
		}
		return v.SendInput(map[string]any{
			"type": "mouse_click", "x_ratio": x, "y_ratio": y, "button": "left", "count": 1,
		})
	} else if !errors.Is(err, errNoSignal) {
		return err
	}
	if opt.LongPress || opt.Taps() > 1 {
		return driver.ErrUnsupported
	}
	script := fmt.Sprintf(
		`Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.Cursor]::Position=New-Object System.Drawing.Point(%d,%d); Add-Type -MemberDefinition '[DllImport("user32.dll")] public static extern void mouse_event(uint f,uint x,uint y,uint d,int e);' -Name U -Namespace P; [P.U]::mouse_event(2,0,0,0,0); [P.U]::mouse_event(4,0,0,0,0)`,
		p.X, p.Y)
	_, err := d.cli().exec(ctx, "powershell -NoProfile -Command "+quoteCmd([]string{script}))
	return err
}

// Type enters text literally into the focused control.
func (d *Device) Type(ctx context.Context, text string, opt driver.TypeOptions) error {
	if v, err := d.inputViewer(ctx); err == nil {
		if err := v.SendInput(map[string]any{"type": "text", "text": text}); err != nil {
			return err
		}
		if opt.Submit {
			return v.SendInput(map[string]any{"type": "key", "key": "Enter", "event": "down"})
		}
		return nil
	} else if !errors.Is(err, errNoSignal) {
		return err
	}
	if _, err := d.winapp(ctx, "send-keys", text, "--verbatim"); err != nil {
		return err
	}
	if opt.Submit {
		return d.Key(ctx, driver.KeyEnter)
	}
	return nil
}

// Key presses a navigation or editing key.
func (d *Device) Key(ctx context.Context, k driver.Key) error {
	if v, err := d.inputViewer(ctx); err == nil {
		key, mods := webKey(k)
		if key == "" {
			return driver.ErrUnsupported
		}
		event := map[string]any{"type": "key", "key": key, "event": "down"}
		for m, on := range mods {
			event[m] = on
		}
		return v.SendInput(event)
	} else if !errors.Is(err, errNoSignal) {
		return err
	}
	key := map[driver.Key]string{
		driver.KeyEnter:         "enter",
		driver.KeyTab:           "tab",
		driver.KeyDelete:        "backspace",
		driver.KeyForwardDelete: "delete",
		driver.KeyEscape:        "escape",
		driver.KeyPageUp:        "pageup",
		driver.KeyPageDown:      "pagedown",
		driver.KeyBack:          "alt+left",
	}[k]
	if key == "" {
		return driver.ErrUnsupported
	}
	_, err := d.winapp(ctx, "send-keys", key)
	return err
}

// webKey maps driver keys to input_bridge.py's SPECIAL_VK_MAP names.
func webKey(k driver.Key) (string, map[string]bool) {
	switch k {
	case driver.KeyEnter:
		return "Enter", nil
	case driver.KeyTab:
		return "Tab", nil
	case driver.KeyDelete:
		return "Backspace", nil
	case driver.KeyForwardDelete:
		return "Delete", nil
	case driver.KeyEscape:
		return "Escape", nil
	case driver.KeyPageUp:
		return "PageUp", nil
	case driver.KeyPageDown:
		return "PageDown", nil
	case driver.KeyDpadUp:
		return "ArrowUp", nil
	case driver.KeyDpadDown:
		return "ArrowDown", nil
	case driver.KeyDpadLeft:
		return "ArrowLeft", nil
	case driver.KeyDpadRight:
		return "ArrowRight", nil
	case driver.KeyBack:
		return "ArrowLeft", map[string]bool{"alt": true}
	case driver.KeyHome:
		// Windows has no phone home screen: Win+D shows the desktop.
		return "d", map[string]bool{"meta": true}
	case driver.KeyRecents:
		// Alt+Tab switches between open windows, the Windows equivalent.
		return "Tab", map[string]bool{"alt": true}
	}
	return "", nil
}

// Launch starts a program by name on the remote PC.
func (d *Device) Launch(ctx context.Context, app string) error {
	_, err := d.cli().exec(ctx, "cmd /c start \"\" "+quoteCmd([]string{app}))
	return err
}

func (d *Device) Swipe(ctx context.Context, from, to screen.Point, dur time.Duration) error {
	v, err := d.inputViewer(ctx)
	if err != nil {
		return driver.ErrUnsupported
	}
	w, h := v.Size()
	x1, y1, err := ratio(from, w, h)
	if err != nil {
		return err
	}
	x2, y2, err := ratio(to, w, h)
	if err != nil {
		return err
	}
	if err := v.SendInput(map[string]any{"type": "mouse_move", "x_ratio": x1, "y_ratio": y1}); err != nil {
		return err
	}
	return v.SendInput(map[string]any{"type": "mouse_wheel", "delta_y": int((y2 - y1) * 600), "x_ratio": x2, "y_ratio": y2})
}

func (d *Device) Apps(ctx context.Context) ([]driver.App, error) {
	return nil, driver.ErrUnsupported
}

// ScreenOnly implements driver.ScreenOnly: Observe on this path gives no
// element tree and this driver reads no text from the screen's pixels, so the
// agent needs a screenshot after each action to see what it did.
func (d *Device) ScreenOnly() bool { return true }

// Stream returns the live screen: the WebRTC VP8 track when a signal URL is
// configured, falling back to the MJPEG stream otherwise.
func (d *Device) Stream(ctx context.Context, opt driver.StreamOptions) (driver.Stream, error) {
	if d.signal != "" {
		v, err := d.ensureViewer(ctx)
		if err == nil {
			return v, nil
		}
		if d.mjpeg == "" {
			return nil, fmt.Errorf("winremote: WebRTC stream: %w", err)
		}
		if d.log != nil {
			d.log.Warn("winremote: WebRTC stream failed, falling back to MJPEG", "err", err)
		}
	}
	hc := &http.Client{}
	return mjpeg.NewStream(ctx, d.log, func(ctx context.Context) (mjpeg.FrameSource, error) {
		return mjpeg.Open(ctx, hc, d.mjpeg)
	}, 0, 0)
}

func (d *Device) Close() error {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.vmu.Lock()
	v := d.viewer
	d.viewer = nil
	d.vmu.Unlock()
	if v != nil {
		return v.Close()
	}
	return nil
}
