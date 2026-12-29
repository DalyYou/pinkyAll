package gateway

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
)

// quietProvider is a restartingProvider the person can allow to restart
// the device service without a password.
type quietProvider struct {
	*restartingProvider
	allowed atomic.Bool
	quiet   atomic.Int32 // restarts without a password
	allows  atomic.Int32
	failing atomic.Bool
	stuck   atomic.Bool                   // a restart does not bring the phone back
	hold    atomic.Pointer[chan struct{}] // a restart returns once it is closed
}

func (p *quietProvider) QuietRestart() (bool, bool) { return true, p.allowed.Load() }

func (p *quietProvider) AllowQuietRestart(_ context.Context, on bool, reason string) error {
	p.allows.Add(1)
	p.reason.Store(reason)
	p.allowed.Store(on)
	return nil
}

func (p *quietProvider) RestartDeviceServiceQuietly(ctx context.Context) error {
	if !p.allowed.Load() {
		return errors.New("not allowed")
	}
	p.quiet.Add(1)
	if h := p.hold.Load(); h != nil {
		select {
		case <-*h:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if p.failing.Load() {
		return errors.New("killall failed")
	}
	if !p.stuck.Load() {
		p.lost.Store(false)
	}
	return nil
}

// lostGateway starts a gateway whose iPhone the device service lost on
// Wi-Fi: Pinky used it before, in an earlier run.
func lostGateway(t *testing.T, allowed bool) (*Gateway, *quietProvider) {
	t.Helper()
	return lostGatewayWith(t, allowed, false)
}

// lostGatewayWith is lostGateway, with the iPhone out of reach on its own
// Personal Hotspot instead when hotspot is set, and opts applied to the
// gateway's options.
func lostGatewayWith(t *testing.T, allowed, hotspot bool, opts ...func(*Options)) (*Gateway, *quietProvider) {
	t.Helper()
	dir := t.TempDir()
	iphone := demo.NewDevice("iphone", "DIYgod's iPhone", driver.IOS)
	first := &restartingProvider{airProvider: newAirProvider(iphone)}
	g, _ := newTestGateway(t, func(o *Options) { o.Providers = []driver.Provider{first}; o.DataDir = dir })
	waitFor(t, "the iPhone online", func() bool { v, _ := viewOf(g, "iphone"); return v.Status == DeviceIdle })
	g.Flush()
	g.Close()

	p := &quietProvider{restartingProvider: &restartingProvider{airProvider: newAirProvider(iphone), hotspot: hotspot}}
	p.lost.Store(true)
	p.allowed.Store(allowed)
	opts = append([]func(*Options){func(o *Options) { o.Providers = []driver.Provider{p}; o.DataDir = dir }}, opts...)
	g2, _ := newTestGateway(t, opts...)
	g2.SetWiFi(true)
	line := "Lost on Wi-Fi"
	if hotspot {
		line = "Lost on its hotspot"
	}
	waitFor(t, "the iPhone lost", func() bool { v, _ := viewOf(g2, "iphone"); return v.StatusLine == line })
	return g2, p
}

// TestQuietRestartOffByDefault: until the person allows restarts without
// a password, Pinky never restarts the device service by itself, and an
// agent is told that only a person at the computer can, and where the
// person can let Pinky do it.
func TestQuietRestartOffByDefault(t *testing.T) {
	g, p := lostGateway(t, false)
	if supported, allowed := g.QuietRestart(); !supported || allowed {
		t.Fatalf("QuietRestart() = %v, %v; want supported, not allowed", supported, allowed)
	}
	s := g.OpenSession(agent)
	defer s.Close()
	res := s.Connect(context.Background(), ConnectRequest{Task: "Check the weather"})
	if res.Status != StatusNeedsSetup || res.Setup != driver.SetupDeviceService {
		t.Fatalf("connecting: %+v", res)
	}
	for _, want := range []string{"Only a person at this computer", "Restart device service without a password in Settings › Phones"} {
		if !strings.Contains(res.Message, want) {
			t.Errorf("the message lacks %q: %s", want, res.Message)
		}
	}
	g.Refresh(context.Background())
	if n := p.quiet.Load() + p.restarts.Load(); n != 0 {
		t.Fatalf("%d restarts without the person", n)
	}
}

// TestQuietRestartForAgent: once the person allowed it, a phone the device
// service lost comes back by itself for the agent that connects: Pinky
// restarts the service without a password, waits for the phone, and says
// so in the result. It does not restart again within quietRestartEvery,
// and tells the agent when it did.
func TestQuietRestartForAgent(t *testing.T) {
	g, p := lostGateway(t, false)
	// A phone nobody uses is not worth dropping every other one.
	g.Refresh(context.Background())
	if p.quiet.Load() != 0 {
		t.Fatal("restarted for a phone no agent uses")
	}
	if err := g.SetQuietRestart(context.Background(), true, "Allow it."); err != nil {
		t.Fatal(err)
	}
	if _, allowed := g.QuietRestart(); !allowed || p.allows.Load() != 1 || p.reason.Load() != "Allow it." {
		t.Fatalf("allowed %v, %d allows, reason %v", allowed, p.allows.Load(), p.reason.Load())
	}
	g.Refresh(context.Background())
	if p.quiet.Load() != 0 {
		t.Fatal("restarted for a phone no agent uses")
	}

	s := g.OpenSession(agent)
	defer s.Close()
	res := s.Connect(context.Background(), ConnectRequest{Task: "Check the weather"})
	if res.IsError() || res.Status != StatusSettled {
		t.Fatalf("connecting: %+v", res)
	}
	if p.quiet.Load() != 1 || p.restarts.Load() != 0 {
		t.Fatalf("%d quiet restarts, %d with a password", p.quiet.Load(), p.restarts.Load())
	}
	if !strings.Contains(res.Message, "had lost DIYgod's iPhone on Wi-Fi, so Pinky restarted it without a password") {
		t.Errorf("the result does not say Pinky restarted the service: %s", res.Message)
	}

	// Lost again a minute later: no second restart so soon.
	p.lost.Store(true)
	waitFor(t, "the iPhone lost again", func() bool { v, _ := viewOf(g, "iphone"); return v.StatusLine == "Lost on Wi-Fi" })
	g.Refresh(context.Background())
	obs := s.Observe(context.Background(), ObserveRequest{})
	if p.quiet.Load() != 1 {
		t.Fatalf("restarted again within %v: %d restarts", quietRestartEvery, p.quiet.Load())
	}
	if obs.Status != StatusNeedsSetup || !strings.Contains(obs.Message, "Pinky restarted the device service without a password") ||
		!strings.Contains(obs.Message, "phone_release") {
		t.Fatalf("observing the lost phone: %+v", obs)
	}

	// Once quietRestartEvery passed, it restarts again, by itself, while
	// the task holds the phone.
	g.mu.Lock()
	g.serviceRestarts[driver.IOS] = time.Now().Add(-quietRestartEvery)
	g.mu.Unlock()
	g.Refresh(context.Background())
	if p.quiet.Load() != 2 {
		t.Fatalf("%d restarts, want 2", p.quiet.Load())
	}
	waitFor(t, "the iPhone back", func() bool {
		v, _ := viewOf(g, "iphone")
		return v.Status != DeviceNeedsSetup && v.StatusLine != "Lost on Wi-Fi"
	})
	obs = s.Observe(context.Background(), ObserveRequest{})
	if obs.IsError() || !strings.Contains(obs.Message, "Pinky restarted it without a password") {
		t.Fatalf("observing after the restart: %+v", obs)
	}
}

// TestQuietRestartCallWaits: an agent's call that comes while the device
// service restarts by itself for its phone (discovery restarts it while
// the task holds the phone) waits for the restart and then for the phone,
// as the call that restarts it does, instead of telling the agent to look
// again in a minute; so does a call that comes after such a restart,
// before the service lists the phone again.
func TestQuietRestartCallWaits(t *testing.T) {
	g, p := lostGateway(t, true)
	ctx := context.Background()
	s := g.OpenSession(agent)
	defer s.Close()
	if res := s.Connect(ctx, ConnectRequest{Task: "Check the weather"}); res.Status != StatusSettled {
		t.Fatalf("connecting: %+v", res)
	}
	// lose has the service lose the phone again, quietRestartEvery after
	// the last restart, so discovery restarts it.
	lose := func() {
		t.Helper()
		p.lost.Store(true)
		waitFor(t, "the iPhone lost again", func() bool { v, _ := viewOf(g, "iphone"); return v.StatusLine == "Lost on Wi-Fi" })
		g.mu.Lock()
		g.serviceRestarts[driver.IOS] = time.Now().Add(-quietRestartEvery)
		g.mu.Unlock()
	}
	// observe starts an observation and checks that it waits.
	observe := func() <-chan *Result {
		t.Helper()
		ch := make(chan *Result, 1)
		go func() { ch <- s.Observe(ctx, ObserveRequest{}) }()
		select {
		case obs := <-ch:
			t.Fatalf("observing did not wait for the phone: %+v", obs)
		case <-time.After(200 * time.Millisecond):
		}
		return ch
	}
	back := func(ch <-chan *Result) {
		t.Helper()
		select {
		case obs := <-ch:
			if obs.IsError() || obs.Status != StatusSettled || !strings.Contains(obs.Message, "Pinky restarted it without a password") {
				t.Fatalf("observing once the phone was back: %+v", obs)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("observing did not return once the phone was back")
		}
	}

	// The call comes while discovery's restart runs.
	hold := make(chan struct{})
	release := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(release)
	p.hold.Store(&hold)
	lose()
	go g.Refresh(ctx)
	waitFor(t, "discovery restarting the service", func() bool { return p.quiet.Load() == 2 })
	ch := observe()
	release()
	back(ch)

	// The call comes once the restart returned, before the phone is back.
	p.hold.Store(nil)
	p.stuck.Store(true)
	lose()
	g.Refresh(ctx)
	waitFor(t, "discovery restarting the service again", func() bool { return p.quiet.Load() == 3 })
	ch = observe()
	p.lost.Store(false)
	g.Refresh(ctx)
	back(ch)
	if n := p.quiet.Load(); n != 3 {
		t.Fatalf("%d restarts, want 3", n)
	}
}

// TestConnectWaitsForOpen: phone_connect, which found its phone lost, waits
// for it when the phone is back by its first read and Pinky opens it again,
// as an action does (gateOnce). A discovery pass that restarted the device
// service as the agent connected, or the service listing the phone again,
// had the first read find the phone listed but not open yet, and tell the
// agent it was offline.
func TestConnectWaitsForOpen(t *testing.T) {
	g, p := lostGatewayWith(t, false, false, func(o *Options) { o.DiscoverEvery = time.Hour })
	ctx := context.Background()
	s := g.OpenSession(agent)
	defer s.Close()
	// What phone_connect did with the phone lost, before its first read.
	g.mu.Lock()
	d := g.devices["iphone"]
	l := g.newLeaseLocked(s, d, "Check the weather", nil)
	l.inflight++
	g.mu.Unlock()
	defer s.done(l)

	p.mu.Lock()
	p.openDelay = 300 * time.Millisecond
	p.mu.Unlock()
	p.lost.Store(false)
	refreshed := make(chan struct{})
	go func() {
		defer close(refreshed)
		g.Refresh(ctx)
	}()
	defer func() { <-refreshed }()
	waitFor(t, "Pinky opening the iPhone", func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return d.opening
	})
	if res := g.firstScreen(ctx, l); res.IsError() || res.Status != StatusSettled {
		t.Fatalf("the first read: %+v", res)
	}
}

// TestQuietRestartWaitsForActions: Pinky does not restart the device
// service while a phone of the platform is in the middle of an action,
// since every one of them drops; a failed restart counts for the limit.
func TestQuietRestartWaitsForActions(t *testing.T) {
	g, p := lostGateway(t, true)
	s := g.OpenSession(agent)
	defer s.Close()

	// The connection restarts the service; make it lost again with
	// another phone of the platform busy.
	g.mu.Lock()
	other := &device{id: "ipad", provider: p, wake: make(chan struct{}), inflight: func() {}}
	g.devices["ipad"] = other
	g.mu.Unlock()
	res := s.Connect(context.Background(), ConnectRequest{Task: "Check the weather"})
	if p.quiet.Load() != 0 || res.Status != StatusNeedsSetup {
		t.Fatalf("restarted while another phone acted: %d restarts, %+v", p.quiet.Load(), res)
	}
	if !strings.Contains(res.Message, "Pinky does so by itself once no iPhone or iPad on this computer is in the middle of an action") {
		t.Errorf("the message: %s", res.Message)
	}

	g.mu.Lock()
	other.inflight = nil
	g.mu.Unlock()
	p.failing.Store(true)
	g.Refresh(context.Background())
	if p.quiet.Load() != 1 {
		t.Fatalf("%d restarts once the action ended, want 1", p.quiet.Load())
	}
	g.Refresh(context.Background())
	if p.quiet.Load() != 1 {
		t.Fatalf("a failed restart was tried again at once: %d restarts", p.quiet.Load())
	}
	g.mu.Lock()
	delete(g.devices, "ipad")
	g.mu.Unlock()
}

// TestManualRestartCountsForLimit: a restart the person asked for counts
// for the limit, so Pinky does not restart the service by itself right
// after it.
func TestManualRestartCountsForLimit(t *testing.T) {
	g, p := lostGateway(t, true)
	if err := g.RestartDeviceService(context.Background(), "iphone", "why"); err != nil {
		t.Fatal(err)
	}
	// Wait for the listing after the restart first: otherwise the line from
	// before it passes the wait below, and that listing brings the iPhone
	// back after it, so the connection finds it online. Wait for it to be
	// open, not only listed: an open that ends after the loss does the same.
	waitFor(t, "the iPhone back", func() bool { v, _ := viewOf(g, "iphone"); return v.Status == DeviceIdle })
	p.lost.Store(true)
	waitFor(t, "the iPhone lost again", func() bool { v, _ := viewOf(g, "iphone"); return v.StatusLine == "Lost on Wi-Fi" })
	s := g.OpenSession(agent)
	defer s.Close()
	if res := s.Connect(context.Background(), ConnectRequest{Task: "Check the weather"}); res.Status != StatusNeedsSetup {
		t.Fatalf("connecting: %+v", res)
	}
	if p.quiet.Load() != 0 || p.restarts.Load() != 1 {
		t.Fatalf("%d quiet restarts, %d asked for", p.quiet.Load(), p.restarts.Load())
	}
}

// TestQuietRestartNotForOwnHotspot: a phone out of reach because the
// computer is on the phone's own Personal Hotspot (driver.SetupOwnHotspot)
// gets no restart of the device service, which does not help there, even
// with restarts allowed and a task holding it, and no Needs you card asking
// for one. Its agent is told to ask for a cable or another Wi-Fi network.
func TestQuietRestartNotForOwnHotspot(t *testing.T) {
	g, p := lostGatewayWith(t, true, true)
	ctx := context.Background()
	s := g.OpenSession(agent)
	defer s.Close()
	res := s.Connect(ctx, ConnectRequest{Task: "Check the weather"})
	if res.Status != StatusNeedsSetup || res.Setup != driver.SetupOwnHotspot {
		t.Fatalf("connecting: %+v", res)
	}
	for _, want := range []string{"own Personal Hotspot", "restarting the service does not help", "cable", "same other Wi-Fi network",
		"phone_handoff", "If nobody is at the computer", "phone_release"} {
		if !strings.Contains(res.Message, want) {
			t.Errorf("the message lacks %q: %s", want, res.Message)
		}
	}
	if strings.Contains(res.Message, "administrator") || strings.Contains(res.Message, "Restart device service") {
		t.Errorf("the message offers a restart: %s", res.Message)
	}
	g.Refresh(ctx)
	if obs := s.Observe(ctx, ObserveRequest{}); obs.Status != StatusNeedsSetup || obs.Setup != driver.SetupOwnHotspot {
		t.Fatalf("observing: %+v", obs)
	}
	if n := p.quiet.Load() + p.restarts.Load(); n != 0 {
		t.Fatalf("%d restarts for a phone on its own hotspot", n)
	}
	for _, n := range g.Needs() {
		if n.Kind == NeedSetup {
			t.Errorf("a card for a phone on its own hotspot: %+v", n)
		}
	}
}

// TestQuietRestartInVain: once Pinky's restart of the device service did
// not bring a phone back, Pinky does not restart the service by itself for
// it again, which would drop every iPhone and iPad on the computer every
// quietRestartEvery for nothing, and its agent is told that only a person
// can help now. Once the service lists the phone again, losing it later
// gets a restart again.
func TestQuietRestartInVain(t *testing.T) {
	saved := lostBackWait
	lostBackWait = 50 * time.Millisecond
	t.Cleanup(func() { lostBackWait = saved })
	g, p := lostGatewayWith(t, true, false, func(o *Options) { o.MaxBlock = 100 * time.Millisecond })
	p.stuck.Store(true)
	ctx := context.Background()
	s := g.OpenSession(agent)
	defer s.Close()
	if res := s.Connect(ctx, ConnectRequest{Task: "Check the weather"}); res.Status != StatusNeedsSetup {
		t.Fatalf("connecting: %+v", res)
	}
	waitFor(t, "a restart", func() bool { return p.quiet.Load() == 1 })
	waitFor(t, "the restart found in vain", func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return restartInVainLocked(g.devices["iphone"])
	})
	obs := s.Observe(ctx, ObserveRequest{})
	if obs.Status != StatusNeedsSetup {
		t.Fatalf("observing: %+v", obs)
	}
	for _, want := range []string{"did not bring the phone back", "will not restart it again", "cable", "phone_release", "phone_handoff"} {
		if !strings.Contains(obs.Message, want) {
			t.Errorf("the message lacks %q: %s", want, obs.Message)
		}
	}
	h := s.Handoff(ctx, HandoffRequest{Reason: "Please plug the iPhone in"})
	if h.Status != StatusPending || !strings.Contains(h.Message, "did not bring it back") || !strings.Contains(h.Message, "stop waiting") {
		t.Fatalf("the handoff: %+v", h)
	}

	// Not even once quietRestartEvery passed.
	g.mu.Lock()
	g.serviceRestarts[driver.IOS] = time.Now().Add(-quietRestartEvery)
	g.mu.Unlock()
	g.Refresh(ctx)
	s.Observe(ctx, ObserveRequest{})
	if p.quiet.Load() != 1 {
		t.Fatalf("restarted again for a phone the last restart did not bring back: %d restarts", p.quiet.Load())
	}

	// The service lists the phone again (a cable, its network): losing it
	// later gets a restart again, at once, as quietRestartEvery passed.
	p.stuck.Store(false)
	p.lost.Store(false)
	waitFor(t, "the iPhone back", func() bool {
		v, _ := viewOf(g, "iphone")
		return v.Status != DeviceNeedsSetup && v.StatusLine != "Lost on Wi-Fi"
	})
	p.lost.Store(true)
	waitFor(t, "a restart for the phone lost again", func() bool { return p.quiet.Load() == 2 })
}

// TestRestartListedAtItsTime: a listing with the restart's own time, which
// Windows' clock gives a quick restart and the listing right after it,
// counts as the service listing the phone since the restart: calls do not
// wait out lostBackWait for it, and the restart is not taken as in vain
// (TestQuietRestartForAgent failed on Windows that way).
func TestRestartListedAtItsTime(t *testing.T) {
	r := time.Now().Add(-time.Second)
	d := &device{serviceRestarted: r, serviceListedAt: r}
	if restartWorkingLocked(d) {
		t.Error("a restart the service listed the phone at counts as still working")
	}
	d.serviceListedAt = r.Add(-time.Millisecond)
	if !restartWorkingLocked(d) {
		t.Error("a restart the service has not listed the phone since does not count as working")
	}
	r = time.Now().Add(-2 * lostBackWait)
	d = &device{serviceRestarted: r, serviceListedAt: r}
	if restartInVainLocked(d) {
		t.Error("a restart the service listed the phone at counts as in vain")
	}
	d.serviceListedAt = r.Add(-time.Millisecond)
	if !restartInVainLocked(d) {
		t.Error("a restart the service has not listed the phone since does not count as in vain")
	}
}
