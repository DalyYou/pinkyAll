package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// screenOnlyDev wraps a demo device as a desktop with no element tree and no
// OCR: Observe returns a header-only screen, and the device reports itself as
// screen-only so the gateway attaches a screenshot to results.
type screenOnlyDev struct {
	*demo.Device
}

func (d *screenOnlyDev) Observe(ctx context.Context, _ driver.ObserveOptions) (*screen.Screen, error) {
	s, err := d.Device.Observe(ctx, driver.ObserveOptions{})
	if err != nil {
		return nil, err
	}
	s.Elements = nil
	s.Events = nil
	return s, nil
}

func (d *screenOnlyDev) ScreenOnly() bool { return true }

type screenOnlyProvider struct {
	dev  *screenOnlyDev
	info driver.Info
}

func (p screenOnlyProvider) Platform() driver.Platform { return p.info.Platform }
func (p screenOnlyProvider) List(context.Context) ([]driver.Info, error) {
	return []driver.Info{p.info}, nil
}
func (p screenOnlyProvider) Open(context.Context, string) (driver.Device, error) { return p.dev, nil }

// TestScreenOnlyResults: a desktop with no element tree gets a picture on both
// phone_observe and every action, so the agent can see what its click did.
func TestScreenOnlyResults(t *testing.T) {
	base := demo.NewDevice("win", "DESKTOP-8TPN5UM", driver.Windows)
	dev := &screenOnlyDev{Device: base}
	g, err := New(Options{
		Providers: []driver.Provider{screenOnlyProvider{dev: dev, info: dev.Info()}}, Policy: testPolicy(t), TrustNewAgents: true,
		ApprovalTimeout: 3 * time.Second, MaxBlock: 2 * time.Second, SettleMax: 200 * time.Millisecond,
		PollInterval: 5 * time.Millisecond, DiscoverEvery: 20 * time.Millisecond, NoScreenshots: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	s, _ := connect(t, g, "Click the window")

	obs := s.Observe(context.Background(), ObserveRequest{Call: Call{Device: "win"}})
	mustStatus(t, obs, StatusSettled)
	if obs.Screenshot == nil {
		t.Fatalf("observe on a screen-only device returned no picture: %+v", obs)
	}
	if !obs.Full || obs.Screen == nil || len(obs.Screen.Elements) != 0 {
		t.Fatalf("observe screen should be full with no elements: %+v", obs.Screen)
	}

	act := s.Act(context.Background(), Call{Device: "win"}, Action{Tool: "tap", Point: &screen.Point{X: 960, Y: 300}})
	mustStatus(t, act, StatusSettled)
	if act.Screenshot == nil {
		t.Fatalf("action on a screen-only device returned no picture: %+v", act)
	}
	if !act.Full || act.Screen == nil {
		t.Fatalf("action screen should be full so its header gives the coordinate size: %+v", act)
	}
}

// TestPhoneActionNoAutoScreenshot: phones with an element tree keep the old
// behavior: an action without an element diff returns no picture.
func TestPhoneActionNoAutoScreenshot(t *testing.T) {
	g, _ := newTestGateway(t)
	s, _ := connect(t, g, "Tap a button")
	res := s.Act(context.Background(), Call{}, Action{Tool: "tap", Ref: 3})
	mustStatus(t, res, StatusSettled)
	if res.Screenshot != nil {
		t.Fatalf("phone action should not attach a screenshot on its own")
	}
}
