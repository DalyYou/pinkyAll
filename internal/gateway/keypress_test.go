package gateway

import (
	"context"
	"testing"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/policy"
	"github.com/DIYgod/pinky/internal/screen"
)

// TestKeysOnAFocusedPayButtonAsk presses the focused Pay button with keys,
// as Android lets Enter and a space do: each asks as a tap on it does, is
// refused read-only, and reaches the phone only when the person allows it.
func TestKeysOnAFocusedPayButtonAsk(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t)
	s, _ := connect(t, g, "Lunch")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: demo.Dinely}), StatusSettled)
	dev.SetOverlay([]screen.Element{{Role: screen.RoleButton, Label: "Pay $12.80", Source: screen.SourceTree,
		States: []string{screen.StateFocused}, Bounds: screen.Rect{X: 100, Y: 1500, W: 800, H: 120}}})
	sent := func() int {
		n := 0
		for _, in := range dev.Inputs() {
			if in.Kind == "key" || in.Kind == "type" {
				n++
			}
		}
		return n
	}
	acts := []Action{{Tool: "key", Key: "enter"}, {Tool: "type", Text: "a b"}, {Tool: "type", Submit: true}}
	for _, act := range acts {
		asked := make(chan NeedView, 1)
		answer(t, g, Deny, func(n NeedView) { asked <- n })
		mustStatus(t, s.Act(ctx, Call{}, act), StatusDenied)
		if n := <-asked; n.Rule != "Payments" || n.Title != "Pay: “Pay $12.80”?" {
			t.Fatalf("%+v asked under %q: %q", act, n.Rule, n.Title)
		}
	}
	if err := g.Policy().SetReadOnly(g.Devices()[0].Info.ID, true); err != nil {
		t.Fatal(err)
	}
	for _, act := range acts {
		mustStatus(t, s.Act(ctx, Call{}, act), StatusBlocked)
	}
	if err := g.Policy().SetReadOnly(g.Devices()[0].Info.ID, false); err != nil {
		t.Fatal(err)
	}
	if n := sent(); n != 0 {
		t.Fatalf("%d keys reached the phone without the person's yes", n)
	}
	answer(t, g, AllowOnce, nil)
	if res := s.Act(ctx, Call{}, acts[0]); res.IsError() || res.Status == StatusBlocked {
		t.Fatalf("allowed: %+v", res)
	}
	if n := sent(); n != 1 {
		t.Fatalf("%d keys after one allowed press", n)
	}
}

// TestTypingWithNothingFocusedAsksForPay types over a payment dialog that
// gives nothing the focus: Android focuses one of its buttons on the first
// key, and a space or Enter after it presses that button, so the text asks
// as a tap on Pay does. Text that presses nothing, and text for a field,
// go through.
func TestTypingWithNothingFocusedAsksForPay(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t)
	s, _ := connect(t, g, "Lunch")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: demo.Dinely}), StatusSettled)
	button := func(label string, y int, states ...string) screen.Element {
		return screen.Element{Role: screen.RoleButton, Label: label, Source: screen.SourceTree, States: states,
			Bounds: screen.Rect{X: 100, Y: y, W: 800, H: 120}}
	}
	typed := func() int {
		n := 0
		for _, in := range dev.Inputs() {
			if in.Kind == "type" {
				n++
			}
		}
		return n
	}
	dev.SetOverlay([]screen.Element{button("Forgot password?", 1300), button("Pay $6.00", 1500)})
	for _, act := range []Action{{Tool: "type", Text: "a b"}, {Tool: "type", Text: "a\nb"}, {Tool: "type", Text: "ab", Submit: true}} {
		asked := make(chan NeedView, 1)
		answer(t, g, Deny, func(n NeedView) { asked <- n })
		mustStatus(t, s.Act(ctx, Call{}, act), StatusDenied)
		if n := <-asked; n.Rule != "Payments" || n.Title != "Pay: “Pay $6.00”?" {
			t.Fatalf("%+v asked under %q: %q", act, n.Rule, n.Title)
		}
	}
	if n := typed(); n != 0 {
		t.Fatalf("%d texts reached the phone without the person's yes", n)
	}
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "type", Text: "ab"}), StatusSettled)
	for name, over := range map[string][]screen.Element{
		"no Pay button":       {button("Cancel", 1500)},
		"a disabled one":      {button("Pay $6.00", 1500, screen.StateDisabled)},
		"a price in a text":   {{Role: screen.RoleText, Label: "Pay $6.00", Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: 1500, W: 800, H: 120}}},
		"a focused field too": {button("Pay $6.00", 1500), {Role: screen.RoleInput, Label: "Note", Source: screen.SourceTree, States: []string{screen.StateFocused}, Bounds: screen.Rect{X: 100, Y: 1100, W: 800, H: 120}}},
	} {
		dev.SetOverlay(over)
		if res := s.Act(ctx, Call{}, Action{Tool: "type", Text: "a b"}); res.Status != StatusSettled {
			t.Errorf("%s: %+v", name, res)
		}
	}
}

// An iPhone presses nothing on a space, and often names no focused field.
func TestTypingWithNothingFocusedOnAnIPhone(t *testing.T) {
	ctx := context.Background()
	dev := demo.NewDevice("iphone", "iPhone", driver.IOS)
	g, _ := newTestGateway(t, func(o *Options) { o.Providers = []driver.Provider{demo.NewProvider(driver.IOS, dev)} })
	s, _ := connect(t, g, "Lunch")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: demo.Dinely}), StatusSettled)
	dev.SetOverlay([]screen.Element{{Role: screen.RoleButton, Label: "Pay $6.00", Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: 1500, W: 800, H: 120}}})
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "type", Text: "a b"}), StatusSettled)
}

// TestAllowedStepHidesNoPayment: an action that may press several buttons
// asks for each of them. Allowing Call or Delete for the task does not let a
// Pay button go through, neither one that typed text may press nor one around
// the button the finger is on, and the card names the payment.
func TestAllowedStepHidesNoPayment(t *testing.T) {
	for _, label := range []string{"Call", "Delete"} {
		t.Run(label, func(t *testing.T) { allowedStepHidesNoPayment(t, label) })
	}
}

func allowedStepHidesNoPayment(t *testing.T, label string) {
	ctx := context.Background()
	g, dev := newTestGateway(t)
	if err := g.Policy().SetPreset(policy.PresetCommits); err != nil {
		t.Fatal(err)
	}
	s, _ := connect(t, g, "Lunch")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: demo.Dinely}), StatusSettled)
	button := func(label string, r screen.Rect) screen.Element {
		return screen.Element{Role: screen.RoleButton, Label: label, Source: screen.SourceTree, Bounds: r}
	}
	other, on := button(label, screen.Rect{X: 100, Y: 1300, W: 200, H: 120}), &screen.Point{X: 200, Y: 1360}
	below, around := button("Pay $6.00", screen.Rect{X: 100, Y: 1500, W: 800, H: 120}), button("Pay $6.00", screen.Rect{X: 100, Y: 1290, W: 800, H: 140})
	typed, tapped := Action{Tool: "type", Text: "a b"}, Action{Tool: "tap", Point: on}
	asksForPay := func(when string, act Action) {
		t.Helper()
		asked := make(chan NeedView, 1)
		answer(t, g, Deny, func(n NeedView) { asked <- n })
		mustStatus(t, s.Act(ctx, Call{}, act), StatusDenied)
		if n := <-asked; n.Rule != "Payments" || n.Title != "Pay: “Pay $6.00”?" {
			t.Fatalf("%s: %s asked under %q: %q", when, act.Tool, n.Rule, n.Title)
		}
	}
	dev.SetOverlay([]screen.Element{other, below})
	asksForPay("before", typed)
	dev.SetOverlay([]screen.Element{around, other})
	asksForPay("before", tapped)

	dev.SetOverlay([]screen.Element{other})
	answer(t, g, AllowTask, nil)
	mustStatus(t, s.Act(ctx, Call{}, tapped), StatusSettled)
	dev.SetOverlay([]screen.Element{other})
	mustStatus(t, s.Act(ctx, Call{}, tapped), StatusSettled) // allowed for the task

	dev.SetOverlay([]screen.Element{other, below})
	asksForPay(label+" allowed", typed)
	dev.SetOverlay([]screen.Element{around, other})
	asksForPay(label+" allowed", tapped)
}

// TestAllowedPaymentHidesNoCall is the other way round: Pay is allowed for the
// task, and text that may press Call or Pay still asks, for the call.
func TestAllowedPaymentHidesNoCall(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t)
	if err := g.Policy().SetPreset(policy.PresetCommits); err != nil {
		t.Fatal(err)
	}
	s, _ := connect(t, g, "Lunch")
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: demo.Dinely}), StatusSettled)
	button := func(label string, y int) screen.Element {
		return screen.Element{Role: screen.RoleButton, Label: label, Source: screen.SourceTree, Bounds: screen.Rect{X: 100, Y: y, W: 800, H: 120}}
	}
	call, pay := button("Call", 1300), button("Pay $6.00", 1500)
	typed := Action{Tool: "type", Text: "a b"}
	dev.SetOverlay([]screen.Element{pay})
	answer(t, g, AllowTask, nil)
	mustStatus(t, s.Act(ctx, Call{}, typed), StatusSettled)
	dev.SetOverlay([]screen.Element{pay})
	mustStatus(t, s.Act(ctx, Call{}, typed), StatusSettled) // allowed for the task
	for _, els := range [][]screen.Element{{call, pay}, {pay, call}} {
		dev.SetOverlay(els)
		answer(t, g, Deny, nil)
		mustStatus(t, s.Act(ctx, Call{}, typed), StatusDenied)
	}
}
