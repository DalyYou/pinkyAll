package gateway

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
)

// openingPhone is a gateway with one phone that was plugged in, or booted, a
// moment ago: Pinky opens it for as long as the test holds the gate.
func openingPhone(t *testing.T, opts ...func(*Options)) (g *Gateway, gate chan struct{}) {
	t.Helper()
	dev := demo.NewDevice("pixel", "Pixel 9", driver.Android)
	dev.SetOffline(true)
	p := &gateOpen{Provider: demo.NewProvider(driver.Android, dev), gate: make(chan struct{})}
	g, _ = newTestGateway(t, append([]func(*Options){func(o *Options) { o.Providers = []driver.Provider{p} }}, opts...)...)
	dev.SetOffline(false)
	waitUntil(t, "Pinky to open the phone", func() bool { return g.Devices()[0].Status == DeviceConnecting })
	return g, p.gate
}

// gateOpen is a provider whose phones open once gate is closed.
type gateOpen struct {
	driver.Provider
	gate chan struct{}
}

func (p *gateOpen) Open(ctx context.Context, id string) (driver.Device, error) {
	select {
	case <-p.gate:
		return p.Provider.Open(ctx, id)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// openingCases are an agent that names the phone and one that does not, as
// Pinky begins to open it, and later than calls of a task wait for an open
// (connectWait).
var openingCases = []struct {
	device string
	since  time.Duration // how long Pinky has been opening the phone
}{{"", 0}, {"Pixel 9", 0}, {"", 30 * time.Second}, {"Pixel 9", 30 * time.Second}}

// openingFor makes g open its phone since then.
func openingFor(g *Gateway, since time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.devices["pixel"].openingAt = time.Now().Add(-since)
}

// TestConnectWaitsForAPhoneBeingOpened: phone_connect right after the phone
// was plugged in, a Simulator booted or Pinky started waits for the phone
// Pinky is opening, named or not. It said at once that no phone is
// connected and to ask the person to connect one.
func TestConnectWaitsForAPhoneBeingOpened(t *testing.T) {
	for _, c := range openingCases {
		t.Run(fmt.Sprintf("device %s, for %v", c.device, c.since), func(t *testing.T) {
			g, gate := openingPhone(t)
			openingFor(g, c.since)
			time.AfterFunc(200*time.Millisecond, func() { close(gate) })
			s := g.OpenSession(agent)
			defer s.Close()
			mustStatus(t, s.Connect(context.Background(), ConnectRequest{Task: "Check the weather", Device: c.device}), StatusSettled)
		})
	}
}

// TestConnectStillOpening: when the phone does not open within the call's
// budget, the agent hears that it is still connecting and to try again, not
// to have the person connect a phone.
func TestConnectStillOpening(t *testing.T) {
	shortReserve(t)
	for _, c := range openingCases {
		t.Run(fmt.Sprintf("device %s, for %v", c.device, c.since), func(t *testing.T) {
			g, gate := openingPhone(t, func(o *Options) { o.CallBudget = time.Second })
			defer close(gate)
			openingFor(g, c.since)
			s := g.OpenSession(agent)
			defer s.Close()
			start := time.Now()
			res := s.Connect(context.Background(), ConnectRequest{Task: "Check the weather", Device: c.device})
			if took := time.Since(start); took > time.Second {
				t.Errorf("answered after %v with a budget of 1 s", took)
			}
			mustError(t, res, ErrDeviceOffline, "try again in a few seconds")
			if strings.Contains(res.Message, "Ask the person") {
				t.Errorf("the message: %s", res.Message)
			}
			if n := len(g.Tasks()); n != 0 {
				t.Errorf("%d tasks after a connect that did not get the phone", n)
			}
		})
	}
}
