package gateway

import (
	"context"
	"testing"

	"github.com/DIYgod/pinky/internal/policy"
	"github.com/DIYgod/pinky/internal/screen"
)

// A step with a position says how large the screen it is on was, while it
// waits for the person, once it ran, when it was refused, and in the
// history: a recording's picture is smaller, and the client places the
// step's outline on it by this.
func TestStepKeepsItsScreen(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t, func(o *Options) { o.DataDir = t.TempDir() })
	if err := g.Policy().SetPreset(policy.PresetEvery); err != nil {
		t.Fatal(err)
	}
	s, _ := connect(t, g, "Calculator")
	dev.Show("calc")
	obs := s.Observe(ctx, ObserveRequest{})
	want := screen.Size{W: obs.Screen.Width, H: obs.Screen.Height}
	last := func() StepView {
		t.Helper()
		steps := g.Tasks()[0].Steps
		return steps[len(steps)-1]
	}
	check := func(what string, st StepView) {
		t.Helper()
		if st.Target.Empty() || st.Screen != want {
			t.Errorf("%s: %q has target %v on a screen of %v, want %v", what, st.Text, st.Target, st.Screen, want)
		}
	}
	var waiting StepView
	answer(t, g, AllowOnce, func(NeedView) {
		waitFor(t, "the waiting step", func() bool { return last().Status == string(StatusPending) })
		waiting = last()
	})
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "tap", Ref: ref(t, obs, "7")}), StatusSettled)
	check("waiting", waiting)
	check("done", last())

	dev.Show("account")
	obs = s.Observe(ctx, ObserveRequest{})
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "type", Ref: ref(t, obs, "Password"), Text: "hunter2"}), StatusBlocked)
	check("refused", last())

	s.Release(ctx, ReleaseRequest{})
	g.Flush()
	tasks, err := g.History(ctx, HistoryQuery{})
	if err != nil || len(tasks) != 1 {
		t.Fatalf("history: %d tasks, %v", len(tasks), err)
	}
	n := 0
	for _, st := range tasks[0].Steps {
		if !st.Target.Empty() {
			check("history", st)
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d steps with a target in the history, want 2", n)
	}
}
