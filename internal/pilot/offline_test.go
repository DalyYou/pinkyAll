package pilot

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
)

// drop takes the demo phone off the network and waits until the gateway
// has seen it.
func (h *harness) drop(t *testing.T) {
	t.Helper()
	h.dev.SetOffline(true)
	for deadline := time.Now().Add(2 * time.Second); h.g.Devices()[0].Status != gateway.DeviceOffline; time.Sleep(2 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the phone did not go offline")
		}
	}
}

// A phone on Wi-Fi drops off for a moment: Pinky waits for it, and the
// model, which has no way to wait, hears that it is back.
func TestPhoneDropsOffAndComesBack(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			h.drop(t)
			time.AfterFunc(300*time.Millisecond, func() { h.dev.SetOffline(false) })
			return message("tool_use", 100, use("t1", "phone_observe", nil))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "error: device_offline\n") || !strings.Contains(last, "is back") {
				t.Errorf("the call on the phone that dropped: %q", last)
			}
			return message("tool_use", 100, use("t2", "phone_launch", map[string]any{"app": "Dinely"}))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "settled") {
				t.Errorf("the call after it: %q", last)
			}
			return message("tool_use", 100, use("t3", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	if st := h.run(t, Config{}, "Open Dinely"); st.End != Done || st.Waiting != "" {
		t.Fatalf("status: %+v", st)
	}
}

// The calls after the one that met the drop, in the same answer, do not
// run: the model chose them for a screen that may be gone.
func TestPhoneDropsOffAmongCalls(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			h.drop(t)
			time.AfterFunc(300*time.Millisecond, func() { h.dev.SetOffline(false) })
			return message("tool_use", 100, use("t1", "phone_observe", nil),
				use("t2", "phone_launch", map[string]any{"app": "Dinely"}),
				use("t3", finishName, map[string]any{"outcome": "done", "summary": "Too early."}))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "error: not_run\n") {
				t.Errorf("the last call of the answer: %q", last)
			}
			if st, _ := h.r.Status("pixel"); st.Steps != 1 {
				t.Errorf("%d steps ran, want the one that met the drop", st.Steps)
			}
			return message("tool_use", 100, use("t4", "phone_launch", map[string]any{"app": "Dinely"}))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "settled") {
				t.Errorf("a call of the next answer: %q", last)
			}
			return message("tool_use", 100, use("t5", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	if st := h.run(t, Config{}, "Open Dinely"); st.End != Done || st.Summary != "Done." {
		t.Fatalf("status: %+v", st)
	}
}

// stepProvider lists its phones as waiting for a step while on.
type stepProvider struct {
	driver.Provider
	on atomic.Bool
}

func (p *stepProvider) List(ctx context.Context) ([]driver.Info, error) {
	infos, err := p.Provider.List(ctx)
	if p.on.Load() {
		for i := range infos {
			infos[i].State, infos[i].Setup = driver.StateNeedsSetup, driver.SetupUSBPermission
		}
	}
	return infos, err
}

// A phone that is back but waits for a step ends the wait at once: the
// model hears to ask the person, not that the phone is gone.
func TestPhoneComesBackWaitingForAStep(t *testing.T) {
	var p *stepProvider
	h := newHarness(t, func(o *gateway.Options) {
		p = &stepProvider{Provider: o.Providers[0]}
		o.Providers = []driver.Provider{p}
	})
	var off time.Time
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			off = time.Now()
			h.drop(t)
			time.AfterFunc(300*time.Millisecond, func() { p.on.Store(true); h.dev.SetOffline(false) })
			return message("tool_use", 100, use("t1", "phone_observe", nil))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "error: device_offline\n") || !strings.Contains(last, "phone_handoff") {
				t.Errorf("the call on the phone that dropped: %q", last)
			}
			if d := time.Since(off); d > 10*time.Second {
				t.Errorf("Pinky waited %v", d)
			}
			return message("tool_use", 100, use("t2", "phone_observe", nil))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "device_needs_setup") && !strings.HasPrefix(last, "error: device_needs_setup") {
				t.Errorf("a look at the phone that waits for a step: %q", last)
			}
			return message("tool_use", 100, use("t3", finishName, map[string]any{"outcome": "failed", "summary": "It waits."}))
		},
	}
	if st := h.run(t, Config{}, "Open Dinely"); st.End != Failed || st.Summary != "It waits." {
		t.Fatalf("status: %+v", st)
	}
}

// A phone that stays away: the model hears so once, when the gateway no
// longer keeps the task for it.
func TestPhoneStaysAway(t *testing.T) {
	const grace = 400 * time.Millisecond
	h := newHarness(t, func(o *gateway.Options) { o.ReconnectGrace = grace })
	var off time.Time
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			off = time.Now()
			h.drop(t)
			return message("tool_use", 100, use("t1", "phone_observe", nil))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "error: device_offline\n") || !strings.Contains(last, "did not come back") {
				t.Errorf("the call on the phone that dropped: %q", last)
			}
			if d := time.Since(off); d < grace {
				t.Errorf("Pinky waited %v of %v", d, grace)
			}
			return message("tool_use", 100, use("t2", finishName, map[string]any{"outcome": "failed", "summary": "The phone went offline."}))
		},
	}
	if st := h.run(t, Config{}, "Open Dinely"); st.End != Failed || st.Summary != "The phone went offline." {
		t.Fatalf("status: %+v", st)
	}
}

// Stop ends the wait at once.
func TestStopWhileThePhoneIsAway(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			h.drop(t)
			time.AfterFunc(100*time.Millisecond, func() { h.g.Stop("pixel"); h.r.Stop("pixel") })
			return message("tool_use", 100, use("t1", "phone_observe", nil))
		},
	}
	start := time.Now()
	if st := h.run(t, Config{}, "Open Dinely"); st.End != Stopped || time.Since(start) > 5*time.Second {
		t.Fatalf("after %v: %+v", time.Since(start), st)
	}
}
