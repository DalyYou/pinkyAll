package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
)

// A lock screen that asks for nothing (#309, openlock.go).

// swipeDev is a phone with the lock screen Swipe. With asks set it shows a
// PIN pad after all, as a phone that got a PIN since it last told.
type swipeDev struct {
	*extraDev
	asks, secure bool  // guarded by extraDev.mu
	fail         error // Unlock fails with it before it does anything
}

func (x *swipeDev) set(fn func(x *swipeDev)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	fn(x)
}

func (x *swipeDev) Locked(ctx context.Context) (bool, error) {
	s, err := x.Observe(ctx, driver.ObserveOptions{})
	return err == nil && s.Locked, err
}

func (x *swipeDev) LockState(ctx context.Context) (locked, open bool, err error) {
	locked, err = x.Locked(ctx)
	x.mu.Lock()
	defer x.mu.Unlock()
	return locked, !x.secure, err
}

func (x *swipeDev) Unlock(ctx context.Context, pin string) error {
	x.mu.Lock()
	if err := x.fail; err != nil {
		x.mu.Unlock()
		return err
	}
	needs := x.asks || x.secure
	if !needs || pin == "" {
		x.entered = append(x.entered, pin)
	}
	x.mu.Unlock()
	switch {
	case !needs:
		x.SetLocked(false)
		return nil
	case pin == "":
		return fmt.Errorf("a PIN pad: %w", driver.ErrPINNotEntered)
	}
	return x.extraDev.Unlock(ctx, pin)
}

type swipeProvider struct {
	*demo.Provider
	dev *swipeDev
}

func (p swipeProvider) Open(context.Context, string) (driver.Device, error) { return p.dev, nil }

func swipeGateway(t *testing.T, opts ...func(*Options)) (*Gateway, *swipeDev) {
	t.Helper()
	x := &swipeDev{extraDev: newExtraDev("pixel", "Pixel 9")}
	x.pin = fakePIN
	provider := func(o *Options) {
		o.Providers = []driver.Provider{swipeProvider{demo.NewProvider(driver.Android, x.Device), x}}
	}
	return newExtraGateway(t, x.extraDev, append([]func(*Options){provider}, opts...)...), x
}

// opened returns the task's steps about opening the lock screen.
func opened(g *Gateway, s *Session) []StepView {
	var out []StepView
	for _, st := range taskSteps(g, s) {
		if st.Text == openLockStep || st.Text == openLockFailedStep {
			out = append(out, st)
		}
	}
	return out
}

// An agent's step that finds a Swipe lock screen opens it and goes on, with
// no PIN saved, nobody asked and no unlock card.
func TestOpenLockForSteps(t *testing.T) {
	ctx := context.Background()
	for name, step := range map[string]func(s *Session) *Result{
		"act":     func(s *Session) *Result { return s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}) },
		"observe": func(s *Session) *Result { return s.Observe(ctx, ObserveRequest{}) },
		"handoff": func(s *Session) *Result {
			return s.Handoff(ctx, HandoffRequest{Reason: "Please unlock the phone"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			g, x := swipeGateway(t)
			s, _ := connect(t, g, "Lunch")
			lockPhone(t, g, x.extraDev)
			if !g.Devices()[0].LockOpen {
				t.Error("the phone does not show that its lock asks for nothing")
			}
			if hasNeed(g, NeedUnlock) {
				t.Errorf("an unlock card: %+v", g.Needs())
			}
			res := step(s)
			mustStatus(t, res, StatusSettled)
			if strings.Contains(res.Message, "saved PIN") {
				t.Errorf("message %q", res.Message)
			}
			if got := x.enteredPINs(); len(got) != 1 || got[0] != "" {
				t.Errorf("unlocked with %q", got)
			}
			if st := opened(g, s); len(st) != 1 || st[0].Text != openLockStep || st[0].Status != string(StatusSettled) {
				t.Errorf("steps %+v", st)
			}
			if gatewaySeesLocked(g, "pixel") {
				t.Error("the gateway still sees the phone locked")
			}
		})
	}
	t.Run("a screen read before the lock", func(t *testing.T) {
		// The phone locks right before the driver call: it opens, and the
		// action, aimed at what showed before, does not run.
		g, x := swipeGateway(t)
		s, _ := connect(t, g, "Lunch")
		lockPhone(t, g, x.extraDev)
		g.mu.Lock()
		l := s.leases["pixel"]
		g.mu.Unlock()
		l.dev.act.Lock()
		res := g.preflight(ctx, l, windowStale)
		l.dev.act.Unlock()
		mustStatus(t, res, StatusStale)
		if !strings.HasPrefix(res.Message, openedStaleMessage) || strings.Contains(res.Message, "saved PIN") {
			t.Errorf("message %q", res.Message)
		}
		if gatewaySeesLocked(g, "pixel") {
			t.Error("still locked")
		}
	})
	t.Run("connect", func(t *testing.T) {
		g, x := swipeGateway(t)
		x.SetLocked(true)
		s := g.OpenSession(agent)
		t.Cleanup(s.Close)
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
		if st := opened(g, s); len(st) != 1 {
			t.Errorf("steps %+v", st)
		}
	})
}

// A PIN pad that shows after all gets nothing: the agent gets device_locked,
// the unlock card shows, and no later step tries again until the phone was
// unlocked. An open unlock window still enters its PIN.
func TestOpenLockAsksAfterAll(t *testing.T) {
	ctx := context.Background()
	t.Run("no window", func(t *testing.T) {
		g, x := swipeGateway(t)
		s, _ := connect(t, g, "Lunch")
		x.set(func(x *swipeDev) { x.asks = true })
		lockPhone(t, g, x.extraDev)
		for range 2 {
			mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusLocked)
		}
		if got := x.enteredPINs(); len(got) != 1 || got[0] != "" {
			t.Errorf("tried %q", got)
		}
		if st := opened(g, s); len(st) != 1 || st[0].Text != openLockFailedStep || st[0].Status != "pin_not_entered" {
			t.Errorf("steps %+v", st)
		}
		waitNeedKind(t, g, NeedUnlock)
		if g.Devices()[0].LockOpen {
			t.Error("the phone still shows that its lock asks for nothing")
		}
		// Unlocked and locked again, it gets another try.
		x.set(func(x *swipeDev) { x.asks = false })
		x.SetLocked(false)
		waitUntil(t, "the unlock", func() bool { return !gatewaySeesLocked(g, "pixel") })
		lockPhone(t, g, x.extraDev)
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	})
	t.Run("window", func(t *testing.T) {
		g, x := swipeGateway(t, func(o *Options) {
			o.UnlockWindowPIN = func(context.Context, string, time.Duration) (string, error) { return fakePIN, nil }
		})
		s, _ := connect(t, g, "Lunch")
		if err := g.OpenUnlockWindow("pixel", time.Hour); err != nil {
			t.Fatal(err)
		}
		x.set(func(x *swipeDev) { x.asks = true })
		lockPhone(t, g, x.extraDev)
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
		if got := x.enteredPINs(); len(got) != 2 || got[0] != "" || got[1] != fakePIN {
			t.Errorf("tried %q", got)
		}
	})
}

// When opening the lock fails for another reason, such as a timeout, the
// unlock card shows, so the person can help. The lock still counts as one
// that asks for nothing: the next step tries again.
func TestOpenLockFails(t *testing.T) {
	ctx := context.Background()
	g, x := swipeGateway(t)
	s, _ := connect(t, g, "Lunch")
	x.set(func(x *swipeDev) { x.fail = context.DeadlineExceeded })
	lockPhone(t, g, x.extraDev)
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusLocked)
	if !hasNeed(g, NeedUnlock) {
		t.Error("no unlock card after the unlock failed")
	}
	if !g.Devices()[0].LockOpen {
		t.Error("the phone no longer shows that its lock asks for nothing")
	}
	x.set(func(x *swipeDev) { x.fail = nil })
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusSettled)
	lockPhone(t, g, x.extraDev)
	if hasNeed(g, NeedUnlock) {
		t.Error("the unlock card shows again once the lock opened")
	}
}

// Where an unlock window is not used, a Swipe lock stays closed too: while
// the person has the phone, for an agent that may only watch, and for a
// scheduled run. A lock that needs a PIN stays as it was.
func TestOpenLockNotOpened(t *testing.T) {
	ctx := context.Background()
	none := func(t *testing.T, x *swipeDev) {
		t.Helper()
		if got := x.enteredPINs(); len(got) != 0 {
			t.Fatalf("unlocked with %q", got)
		}
	}
	t.Run("a PIN", func(t *testing.T) {
		g, x := swipeGateway(t)
		x.set(func(x *swipeDev) { x.secure = true })
		s, _ := connect(t, g, "Lunch")
		lockPhone(t, g, x.extraDev)
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusLocked)
		waitNeedKind(t, g, NeedUnlock)
		none(t, x)
	})
	t.Run("no task", func(t *testing.T) {
		g, x := swipeGateway(t)
		lockPhone(t, g, x.extraDev)
		time.Sleep(100 * time.Millisecond) // lock polls
		none(t, x)
	})
	t.Run("taken over", func(t *testing.T) {
		g, x := swipeGateway(t)
		s, _ := connect(t, g, "Lunch")
		if err := g.TakeOver("pixel"); err != nil {
			t.Fatal(err)
		}
		lockPhone(t, g, x.extraDev)
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusTookOver)
		none(t, x)
	})
	t.Run("watch only", func(t *testing.T) {
		g, x := swipeGateway(t)
		g.SetAgentScope(agent.Name, Scope{Mode: ScopeWatchOnly})
		s, _ := connect(t, g, "Watch")
		lockPhone(t, g, x.extraDev)
		mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusLocked)
		none(t, x)
	})
	t.Run("scheduled", func(t *testing.T) {
		g, x := swipeGateway(t)
		s := g.OpenSession(AgentInfo{Name: "Pinky", Client: "pinky test", Trusted: true, Pilot: true, Unattended: true})
		t.Cleanup(s.Close)
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Every morning"}), StatusSettled)
		lockPhone(t, g, x.extraDev)
		mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Dinely"}), StatusLocked)
		waitNeedKind(t, g, NeedUnlock)
		none(t, x)
	})
}

// Unlock from the computer opens a Swipe lock without asking for a PIN,
// also on a gateway that has none to ask for.
func TestOpenLockFromTheComputer(t *testing.T) {
	g, x := swipeGateway(t, func(o *Options) {
		o.PIN = func(context.Context, string) (string, error) {
			t.Error("asked for the PIN")
			return fakePIN, nil
		}
	})
	lockPhone(t, g, x.extraDev)
	if err := g.Unlock("pixel"); err != nil {
		t.Fatal(err)
	}
	if got := x.enteredPINs(); len(got) != 1 || got[0] != "" || gatewaySeesLocked(g, "pixel") {
		t.Errorf("unlocked with %q", got)
	}

	g, x = swipeGateway(t)
	lockPhone(t, g, x.extraDev)
	if err := g.Unlock("pixel"); err != nil {
		t.Fatal("without a PIN source:", err)
	}
	// A PIN pad after all: nothing entered, and the next time asks for the
	// PIN.
	x.set(func(x *swipeDev) { x.asks = true })
	lockPhone(t, g, x.extraDev)
	if err := g.Unlock("pixel"); !errors.Is(err, driver.ErrPINNotEntered) {
		t.Errorf("a PIN pad: %v", err)
	}
	if g.Devices()[0].LockOpen {
		t.Error("the phone still shows that its lock asks for nothing")
	}
	if err := g.Unlock("pixel"); !errors.Is(err, ErrNoUnlock) {
		t.Errorf("without a PIN source after the PIN pad: %v", err)
	}
}
