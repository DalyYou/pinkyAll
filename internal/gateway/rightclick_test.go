package gateway

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/policy"
	"github.com/DIYgod/pinky/internal/screen"
)

// rightClickDev wraps a demo device with a desktop right-click button.
type rightClickDev struct {
	*demo.Device
	clicks *[]string
}

func (d *rightClickDev) MouseClick(_ context.Context, button driver.MouseButton, p screen.Point) error {
	*d.clicks = append(*d.clicks, fmt.Sprintf("%s %d,%d", button, p.X, p.Y))
	return nil
}

type rightClickProvider struct {
	dev  *rightClickDev
	info driver.Info
}

func (p rightClickProvider) Platform() driver.Platform { return p.info.Platform }
func (p rightClickProvider) List(context.Context) ([]driver.Info, error) {
	return []driver.Info{p.info}, nil
}
func (p rightClickProvider) Open(context.Context, string) (driver.Device, error) { return p.dev, nil }

// TestRightClickChecked: button:right is a single desktop gesture and cannot
// be combined with a long press or a multi-tap count.
func TestRightClickChecked(t *testing.T) {
	at := &screen.Point{X: 328, Y: 228}
	for _, c := range []struct {
		a  Action
		ok bool
	}{
		{Action{Tool: "tap", Button: "right", Point: at}, true},
		{Action{Tool: "tap", Button: "right", Point: at, Count: 1}, true},
		{Action{Tool: "tap", Button: "middle", Point: at}, false},
		{Action{Tool: "tap", Button: "right", Point: at, LongPress: true}, false},
		{Action{Tool: "tap", Button: "right", Point: at, Count: 2}, false},
	} {
		res := c.a.check()
		if c.ok != (res == nil) {
			t.Errorf("%+v: check %+v", c.a, res)
		}
		if res != nil && res.Error != ErrInvalidArgument {
			t.Errorf("%+v: error %q", c.a, res.Error)
		}
	}
}

// TestRightClickAction: a right-click tap goes to MouseClicker, not Tap, is
// recorded in history and asks as a right-click in approval titles.
func TestRightClickAction(t *testing.T) {
	at := &screen.Point{X: 328, Y: 228}
	right := Action{Tool: "tap", Button: "right", Point: at}
	if got := right.args(Call{}); !strings.Contains(got, `"button":"right"`) {
		t.Errorf("args %s", got)
	}
	if got := describe(right, &prep{}); got != "Right-clicked at 328,228" {
		t.Errorf("describe = %q", got)
	}
	if got := approvalTitle(right, &prep{}, policy.Verdict{}); got != "Right-click at 328,228?" {
		t.Errorf("approvalTitle = %q", got)
	}
	label := &prep{target: &screen.Element{Label: "MIX Fold 4"}}
	if got := describe(right, label); got != "Right-clicked “MIX Fold 4”" {
		t.Errorf("describe = %q", got)
	}
	if got := approvalTitle(right, label, policy.Verdict{}); got != "Right-click “MIX Fold 4”?" {
		t.Errorf("approvalTitle = %q", got)
	}

	var clicks []string
	base := demo.NewDevice("win", "DESKTOP-8TPN5UM", driver.Windows)
	dev := &rightClickDev{Device: base, clicks: &clicks}
	g, err := New(Options{
		Providers: []driver.Provider{rightClickProvider{dev: dev, info: dev.Info()}}, Policy: testPolicy(t), TrustNewAgents: true,
		ApprovalTimeout: 3 * time.Second, MaxBlock: 2 * time.Second, SettleMax: 200 * time.Millisecond,
		PollInterval: 5 * time.Millisecond, DiscoverEvery: 20 * time.Millisecond, NoScreenshots: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	s, _ := connect(t, g, "Open the context menu")
	res := s.Act(context.Background(), Call{}, right)
	mustStatus(t, res, StatusSettled)
	g.Flush()
	if len(clicks) != 1 || clicks[0] != "right 328,228" {
		t.Errorf("clicks = %v, want one right click at 328,228", clicks)
	}
	if len(base.Inputs()) != 0 {
		t.Errorf("a left tap was also sent: %v", base.Inputs())
	}
}

// TestRightClickUnsupported: devices without a desktop mouse report
// unsupported rather than silently left-tapping.
func TestRightClickUnsupported(t *testing.T) {
	g, _ := newTestGateway(t)
	s, _ := connect(t, g, "Open the context menu")
	res := s.Act(context.Background(), Call{}, Action{Tool: "tap", Button: "right", Point: &screen.Point{X: 100, Y: 200}})
	if res.Error == "" || !strings.Contains(string(res.Error), "unsupported") {
		t.Errorf("unsupported device: %+v", res)
	}
}
