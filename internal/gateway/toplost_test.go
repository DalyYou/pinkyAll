package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/driver/ios"
)

// lostDev is a phone that refuses Back and typing as an iPad does through
// WebDriverAgent while nothing tells which app is on top.
type lostDev struct{ *demo.Device }

func (d *lostDev) Key(ctx context.Context, k driver.Key) error {
	if k == driver.KeyBack {
		return ios.ErrBackLost
	}
	return d.Device.Key(ctx, k)
}

func (d *lostDev) Type(context.Context, string, driver.TypeOptions) error {
	return fmt.Errorf("type: %w", ios.ErrTopLost)
}

// Back and typing refused while nothing tells which app is on top: the agent
// reads why and what to do, and that nothing was done, not that it may have
// been.
func TestTopLostIsNotUncertain(t *testing.T) {
	base := demo.NewDevice("pixel", "Pixel 9", driver.Android)
	g := newDevGateway(t, base, &lostDev{Device: base})
	s, _ := connect(t, g, "Go back")
	for name, res := range map[string]*Result{
		"back":        s.Act(context.Background(), Call{}, Action{Tool: "key", Key: "back"}),
		"typing":      g.actionError(nil, (&lostDev{Device: base}).Type(context.Background(), "hi", driver.TypeOptions{})),
		"back itself": g.actionError(nil, ios.ErrBackLost),
	} {
		if res.Error != ErrUnsupported || res.Status == StatusUncertain {
			t.Errorf("%s: status %q, error %q: %s", name, res.Status, res.Error, res.Message)
		}
		for _, want := range []string{"Pinky cannot tell", "bring the app to the front", "observe again", "Nothing was done"} {
			if !strings.Contains(res.Message, want) {
				t.Errorf("%s: %q does not say %q", name, res.Message, want)
			}
		}
		if strings.Contains(res.Message, "may or may not") {
			t.Errorf("%s: %q", name, res.Message)
		}
	}
	// An error that proves nothing stays uncertain.
	if res := g.actionError(nil, errors.New("EOF")); res.Status != StatusUncertain {
		t.Errorf("another error: %+v", res)
	}
}
