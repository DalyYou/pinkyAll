package gateway

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
)

// gatedOpen is a provider whose phones open once gate is closed, unless the
// open is cut off before: a Simulator that just booted, whose helper takes
// half a minute to answer.
type gatedOpen struct {
	driver.Provider
	gate  chan struct{}
	begun chan struct{} // one for each Open
}

func (p *gatedOpen) Open(ctx context.Context, id string) (driver.Device, error) {
	p.begun <- struct{}{}
	select {
	case <-p.gate:
		return p.Provider.Open(ctx, id)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// slowPhone is a gateway with a phone that opens slowly and another of
// another provider, both away until the test brings them back.
func slowPhone(t *testing.T, every time.Duration) (g *Gateway, p *gatedOpen, slow, other *demo.Device) {
	t.Helper()
	slow, other = demo.NewDevice("sim", "iPhone Air", driver.IOS), demo.NewDevice("pixel", "Pixel 9", driver.Android)
	slow.SetOffline(true)
	other.SetOffline(true)
	p = &gatedOpen{Provider: demo.NewProvider(driver.IOS, slow), gate: make(chan struct{}), begun: make(chan struct{}, 100)}
	g, _ = newTestGateway(t, func(o *Options) {
		o.Providers = []driver.Provider{p, demo.NewProvider(driver.Android, other)}
		o.DiscoverEvery = every
	})
	return g, p, slow, other
}

func isOnline(g *Gateway, id string) bool {
	v, _ := viewOf(g, id)
	return v.Status != DeviceOffline && v.Status != DeviceConnecting
}

// TestOpenOutlivesItsPass: a phone that takes longer to open than is left
// of the discovery pass that found it goes on opening. It was cut off with
// the pass and opened from the beginning in the next one, so a Simulator
// that just booted took two passes at least, and one that needs longer than
// a pass has never came online.
func TestOpenOutlivesItsPass(t *testing.T) {
	g, p, slow, _ := slowPhone(t, time.Hour)
	slow.SetOffline(false)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	g.Refresh(ctx)
	if err := ctx.Err(); err == nil {
		t.Fatal("the pass ended before its time, with the phone still opening")
	}
	if v, _ := viewOf(g, "sim"); v.Status != DeviceConnecting {
		t.Fatalf("after the pass the phone is %q (%s), want it still connecting", v.Status, v.StatusLine)
	}
	g.Refresh(context.Background()) // does not open it a second time
	close(p.gate)
	waitUntil(t, "the phone to come online", func() bool { return isOnline(g, "sim") })
	if n := len(p.begun); n != 1 {
		t.Fatalf("opened %d times, want once", n)
	}
}

// TestPhonesComeAndGoWhileOneOpens: while a phone opens, another one that
// is plugged in comes online, and shows as gone once it is unplugged. Each
// waited until the slow one had opened, or its pass was over.
func TestPhonesComeAndGoWhileOneOpens(t *testing.T) {
	g, p, slow, other := slowPhone(t, 20*time.Millisecond)
	slow.SetOffline(false)
	<-p.begun
	other.SetOffline(false)
	waitUntil(t, "the other phone to come online", func() bool { return isOnline(g, "pixel") })
	other.SetOffline(true)
	waitUntil(t, "the other phone to go offline", func() bool { return !isOnline(g, "pixel") })
	if v, _ := viewOf(g, "sim"); v.Status != DeviceConnecting {
		t.Fatalf("the slow phone is %q (%s), want it still connecting", v.Status, v.StatusLine)
	}
}

// TestCloseEndsOpens: quitting Pinky cuts the opens off and waits for them,
// so that nothing they started (a helper's run) is left behind.
func TestCloseEndsOpens(t *testing.T) {
	g, p, slow, _ := slowPhone(t, 20*time.Millisecond)
	slow.SetOffline(false)
	<-p.begun
	g.Close()
	g.mu.Lock()
	defer g.mu.Unlock()
	if d := g.devices["sim"]; d.opening || d.dev != nil {
		t.Fatalf("closed with the phone opening %v, open %v", d.opening, d.dev != nil)
	}
}

// TestCallsWaitForASlowOpen: an agent's call that comes half a minute into
// the open of its phone, which dropped and is back, waits for it, as one
// that comes at the start does (TestCallsWaitWhileConnecting).
func TestCallsWaitForASlowOpen(t *testing.T) {
	g, p, slow, _ := slowPhone(t, 20*time.Millisecond)
	close(p.gate)
	slow.SetOffline(false)
	waitUntil(t, "the phone to come online", func() bool { return isOnline(g, "sim") })
	s, _ := connect(t, g, "Check the weather")
	<-p.begun
	slow.SetOffline(true)
	waitUntil(t, "the phone to drop", func() bool { return !isOnline(g, "sim") })
	p.gate = make(chan struct{})
	slow.SetOffline(false)
	<-p.begun
	g.mu.Lock()
	g.devices["sim"].openingAt = time.Now().Add(-30 * time.Second)
	g.mu.Unlock()
	time.AfterFunc(200*time.Millisecond, func() { close(p.gate) })
	mustStatus(t, s.Observe(context.Background(), ObserveRequest{}), StatusSettled)
}

// openHook is a provider that runs hook before it opens a phone, with how
// many opens there were before; an error from it is the open's.
type openHook struct {
	driver.Provider
	n    atomic.Int32
	hook func(ctx context.Context, before int) error
}

func (p *openHook) Open(ctx context.Context, id string) (driver.Device, error) {
	if err := p.hook(ctx, int(p.n.Add(1))-1); err != nil {
		return nil, err
	}
	return p.Provider.Open(ctx, id)
}

// TestTaskOfAPhoneThatOpens: a task waits for the open of its phone that
// was away, or waited for a step, as long as that began within the grace of
// a dropped phone, and ends when no open brings the phone back.
func TestTaskOfAPhoneThatOpens(t *testing.T) {
	online := driver.Info{ID: "px", Platform: driver.Android, Name: "Pixel 8a", Connection: "usb", Backend: "scrcpy", State: driver.StateOnline}
	allow := online
	allow.State, allow.Detail = driver.StateUnauthorized, "Unlock the phone and allow USB debugging for this computer."
	// start is a phone whose task waits for the person to allow USB
	// debugging, which they just did.
	start := func(t *testing.T, hook func(ctx context.Context, before int) error) (*Gateway, *Session) {
		t.Helper()
		p := &stepProvider{dev: demo.NewDevice("px", "Pixel 8a", driver.Android)}
		p.list(&allow)
		g := stepGatewayGrace(t, &openHook{Provider: p, hook: hook}, 300*time.Millisecond)
		viewUntil(t, g, "px", "listed", func(v DeviceView) bool { return v.Status == DeviceNeedsSetup })
		s := g.OpenSession(AgentInfo{Name: "Claude Code"})
		t.Cleanup(s.Close)
		if res := s.Connect(context.Background(), ConnectRequest{Task: "Lunch"}); res.Status != StatusNeedsSetup {
			t.Fatalf("connecting: %+v", res)
		}
		p.list(&online)
		return g, s
	}
	working := func(v DeviceView) bool { return v.Status == DeviceWorking }

	t.Run("longer than the grace", func(t *testing.T) {
		g, s := start(t, func(ctx context.Context, _ int) error {
			time.Sleep(600 * time.Millisecond)
			return ctx.Err()
		})
		viewUntil(t, g, "px", "the task goes on", working)
		mustStatus(t, s.Observe(context.Background(), ObserveRequest{}), StatusSettled)
	})
	t.Run("the first open fails", func(t *testing.T) {
		g, s := start(t, func(_ context.Context, before int) error {
			if before == 0 {
				return errors.New("the phone hung up")
			}
			return nil
		})
		viewUntil(t, g, "px", "the task goes on", working)
		mustStatus(t, s.Observe(context.Background(), ObserveRequest{}), StatusSettled)
	})
	t.Run("every open fails", func(t *testing.T) {
		g, _ := start(t, func(context.Context, int) error {
			time.Sleep(50 * time.Millisecond)
			return errors.New("the phone hung up")
		})
		viewUntil(t, g, "px", "the task ended", func(v DeviceView) bool { return v.TaskID == "" })
	})
}
