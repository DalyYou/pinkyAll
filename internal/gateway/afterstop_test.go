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

func waitAfterStop(t *testing.T, g *Gateway) NeedView {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		for _, n := range g.Needs() {
			if n.Rule == afterStopRule {
				return n
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Error("no After Stop card appeared")
	return NeedView{}
}

func answerAfterStop(t *testing.T, g *Gateway, d Decision) <-chan NeedView {
	t.Helper()
	ch := make(chan NeedView, 1)
	go func() {
		n := waitAfterStop(t, g)
		ch <- n
		if n.ID != "" {
			g.Decide(n.ID, d, "")
		}
	}()
	return ch
}

func denyAfterStop(t *testing.T, g *Gateway) {
	if n := waitAfterStop(t, g); n.ID != "" {
		g.Decide(n.ID, Deny, "")
	}
}

func afterStopCards(g *Gateway) int {
	n := 0
	for _, x := range g.Needs() {
		if x.Rule == afterStopRule {
			n++
		}
	}
	return n
}

func ageStops(g *Gateway, by time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, n := range g.stops {
		// A second more: a stamp may be a little ahead of the time.Now
		// that ago reads.
		n.at = n.at.Add(-by - time.Second)
		for _, p := range n.phones {
			if !p.refused.IsZero() {
				p.refused = p.refused.Add(-by)
			}
		}
	}
}

func waitDevices(t *testing.T, g *Gateway, n int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for len(g.Devices()) < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d phones, want %d", len(g.Devices()), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Allow lasts until the next Stop on this phone.
func TestAfterStopAllow(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	s, _ := connect(t, g, "Lunch")
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	cards := answerAfterStop(t, g, AllowOnce)
	res := s.Connect(ctx, ConnectRequest{Task: "Dinner"})
	if res.Status != StatusSettled || strings.Contains(res.Message, "stopped") {
		t.Fatalf("approved connect: %+v", res)
	}
	n := <-cards
	if n.Title != "Let Claude Code use Pixel 9 again?" ||
		!strings.HasPrefix(n.Detail, "You stopped “Lunch” at ") ||
		!strings.Contains(n.Detail, ". Claude Code now wants to connect for “Dinner”.\n"+
			"Allowing restores Claude Code’s access to this phone, including in other conversations. "+
			"If you deny, Claude Code cannot ask again until ") ||
		n.DeviceID != "pixel" || n.Agent != "Claude Code" {
		t.Fatalf("the card: %q %q %q %q", n.Title, n.Detail, n.DeviceID, n.Agent)
	}
	// After release, missing lease no longer means stopped, and next task needs no card.
	mustStatus(t, s.Release(ctx, ReleaseRequest{}), StatusSettled)
	if res := s.Observe(ctx, ObserveRequest{}); res.Error != ErrInvalidArgument {
		t.Fatalf("observe after allow+release = %+v, want invalid_argument", res)
	}
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Breakfast"}), StatusSettled)
	if afterStopCards(g) != 0 {
		t.Fatal("a card after the person let the MCP session in")
	}

	// A new Stop asks anew, naming the same task when continuing it.
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	cards = answerAfterStop(t, g, AllowOnce)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Breakfast"}), StatusSettled)
	if n := <-cards; !strings.HasPrefix(n.Detail, "You stopped “Breakfast” at ") || !strings.Contains(n.Detail, ". Claude Code wants to continue it.\nAllowing restores ") {
		t.Fatalf("the second card: %q", n.Detail)
	}
}

// Deny refuses retries on this MCP session (including calls without device)
// without another card for stopHold. Then it may ask again, and is still not
// let in without a yes.
func TestAfterStopDeny(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	s, _ := connect(t, g, "Lunch")
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	cards := answerAfterStop(t, g, Deny)
	res := s.Connect(ctx, ConnectRequest{Task: "Lunch"})
	if res.Status != StatusDenied || res.Rule != afterStopRule || !strings.Contains(res.Message, "End the task") {
		t.Fatalf("denied: %+v", res)
	}
	card := <-cards
	g.mu.Lock()
	until := g.stops[0].on("pixel").refused
	g.mu.Unlock()
	deadline := windowEnd(time.Now(), until)
	if !until.Equal(until.Truncate(time.Minute)) || !strings.HasSuffix(card.Detail, "until "+deadline+".") {
		t.Fatalf("retry time %v does not match card: %s", until, card.Detail)
	}
	for range 3 {
		res = s.Connect(ctx, ConnectRequest{Task: "Lunch"})
		if res.Status != StatusStopped || !strings.Contains(res.Message, "“Lunch” on Pixel 9") || !strings.Contains(res.Message, deadline) {
			t.Fatalf("after the person's no: %+v", res)
		}
	}
	if afterStopCards(g) != 0 {
		t.Fatal("a card after the person's no")
	}
	for _, c := range []Call{{Device: "pixel"}, {}} {
		res := s.Observe(ctx, ObserveRequest{Call: c})
		if res.Status != StatusStopped || !strings.Contains(res.Message, "“Lunch” on Pixel 9") || !strings.Contains(res.Message, deadline) {
			t.Fatalf("observe after deny (%+v): %+v", c, res)
		}
	}
	// Independent MCP sessions are unaffected.
	other, _ := connect(t, g, "Other window")
	mustStatus(t, other.Release(ctx, ReleaseRequest{}), StatusSettled)
	ageStops(g, stopHold+time.Minute)
	cards = answerAfterStop(t, g, AllowOnce)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Parcel"}), StatusSettled)
	if n := <-cards; n.ID == "" {
		t.Fatal("no card once the refusal ran out")
	}
}

// No answer in time counts as no, both while waiting and after the agent leaves.
func TestAfterStopTimeout(t *testing.T) {
	ctx := context.Background()
	t.Run("waiting", func(t *testing.T) {
		g, _ := newTestGateway(t, func(o *Options) {
			o.ApprovalTimeout = 80 * time.Millisecond
			o.NewAgentTimeout = 80 * time.Millisecond
		})
		s, _ := connect(t, g, "Lunch")
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		res := s.Connect(ctx, ConnectRequest{Task: "Lunch"})
		if res.Status != StatusDenied || !strings.HasPrefix(res.Note, "No answer") {
			t.Fatalf("no answer: %+v", res)
		}
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusStopped)
	})
	t.Run("while away", func(t *testing.T) {
		g, _ := newTestGateway(t, func(o *Options) {
			o.MaxBlock = 25 * time.Millisecond
			o.ApprovalTimeout = 70 * time.Millisecond
			o.NewAgentTimeout = 70 * time.Millisecond
		})
		s, _ := connect(t, g, "Lunch")
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusPending)
		time.Sleep(220 * time.Millisecond) // past timeout (70ms) and Keep (70ms)
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusStopped)
		if afterStopCards(g) != 0 {
			t.Fatal("a new card opened after an unattended timeout")
		}
	})
}

// Decisions made while the agent is away take effect on return, including a deny note.
func TestAfterStopDecidedWhileAway(t *testing.T) {
	ctx := context.Background()
	t.Run("allow", func(t *testing.T) {
		g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 50 * time.Millisecond })
		s, _ := connect(t, g, "Lunch")
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		res := s.Connect(ctx, ConnectRequest{Task: "Lunch"})
		if res.Status != StatusPending || res.Rule != afterStopRule || res.ApprovalID == "" {
			t.Fatalf("pending: %+v", res)
		}
		if again := s.Connect(ctx, ConnectRequest{Task: "Lunch"}); again.ApprovalID != res.ApprovalID || afterStopCards(g) != 1 {
			t.Fatalf("asked twice: %s and %s, %d cards", res.ApprovalID, again.ApprovalID, afterStopCards(g))
		}
		if err := g.Decide(res.ApprovalID, AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"", res.ApprovalID} {
			retry := s.Connect(ctx, ConnectRequest{Call: Call{ApprovalID: id}, Task: "Lunch"})
			mustStatus(t, retry, StatusSettled)
			if strings.Contains(retry.Message, "stopped") {
				t.Fatalf("unexpected reminder after Allow: %s", retry.Message)
			}
		}
	})
	t.Run("deny with note", func(t *testing.T) {
		g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 50 * time.Millisecond })
		s, _ := connect(t, g, "Lunch")
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		res := s.Connect(ctx, ConnectRequest{Task: "Lunch"})
		mustStatus(t, res, StatusPending)
		if err := g.Decide(res.ApprovalID, Deny, "wait until tonight"); err != nil {
			t.Fatal(err)
		}
		retry := s.Connect(ctx, ConnectRequest{Call: Call{ApprovalID: res.ApprovalID}, Task: "Lunch"})
		if retry.Status != StatusDenied || retry.Rule != afterStopRule || retry.Note != "wait until tonight" {
			t.Fatalf("retry with approval_id after deny with note: %+v", retry)
		}

		// The old ID must not return a note for a different Stop on the same phone.
		ageStops(g, stopHold+time.Minute)
		again := s.Connect(ctx, ConnectRequest{Task: "Dinner"})
		if again.Status != StatusPending || again.ApprovalID == res.ApprovalID {
			t.Fatalf("asking again after the refusal ran out: %+v", again)
		}
		if err := g.Decide(again.ApprovalID, AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Dinner"}), StatusSettled)
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		next := s.Connect(ctx, ConnectRequest{Task: "Dinner"})
		mustStatus(t, next, StatusPending)
		if err := g.Decide(next.ApprovalID, Deny, "different reason"); err != nil {
			t.Fatal(err)
		}
		stale := s.Connect(ctx, ConnectRequest{Call: Call{ApprovalID: res.ApprovalID}, Task: "Dinner"})
		mustStatus(t, stale, StatusStopped)
		if stale.Note != "" {
			t.Fatalf("stale denial note: %q", stale.Note)
		}
	})
}

// TakeOver on the phone keeps the card open; TakeOver on the card itself answers no.
func TestAfterStopTakeOver(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 50 * time.Millisecond })
	s, _ := connect(t, g, "Lunch")
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	res := s.Connect(ctx, ConnectRequest{Task: "Lunch"})
	mustStatus(t, res, StatusPending)
	if err := g.TakeOver("pixel"); err != nil {
		t.Fatal(err)
	}
	if afterStopCards(g) != 1 {
		t.Fatalf("cards after TakeOver = %d, want 1", afterStopCards(g))
	}
	if err := g.Decide(res.ApprovalID, TakeOver, ""); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusStopped)
}

// A run nobody started has nobody to ask.
func TestAfterStopUnattended(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	s := g.OpenSession(AgentInfo{Name: "Pinky", Unattended: true, Trusted: true})
	t.Cleanup(s.Close)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Morning check"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Morning check"}), StatusStopped)
	if afterStopCards(g) != 0 {
		t.Fatal("a card for a run nobody started")
	}
}

// For a resuming agent, Stops and answers hold for the original and newer MCP sessions (not earlier ones).
func TestAfterStopResume(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	first := call(t, g, grok)
	mustStatus(t, first.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	first.Close()
	answerAfterStop(t, g, AllowOnce)
	mustStatus(t, call(t, g, grok).Connect(ctx, ConnectRequest{Task: "Lunch, again"}), StatusSettled)
	mustStatus(t, call(t, g, grok).Release(ctx, ReleaseRequest{Call: Call{Device: "pixel"}}), StatusSettled)
	if res := call(t, g, grok).Observe(ctx, ObserveRequest{}); res.Error != ErrInvalidArgument {
		t.Fatalf("resume observe after allow+release = %+v, want invalid_argument", res)
	}
	mustStatus(t, call(t, g, grok).Connect(ctx, ConnectRequest{Task: "Dinner"}), StatusSettled)
	if afterStopCards(g) != 0 {
		t.Fatal("a card after the person let the agent in")
	}

	// Deny applies to the original and newer MCP sessions.
	g2, _ := newTestGateway(t)
	earlier := call(t, g2, grok)
	s := call(t, g2, grok)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	if err := g2.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	next := call(t, g2, grok)
	answerAfterStop(t, g2, Deny)
	mustStatus(t, next.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusDenied)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusStopped)
	mustStatus(t, next.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusStopped)
	if afterStopCards(g2) != 0 {
		t.Fatal("a card after the person's no")
	}
	mustStatus(t, earlier.Connect(ctx, ConnectRequest{Task: "Earlier"}), StatusSettled)
	mustStatus(t, earlier.Release(ctx, ReleaseRequest{Call: Call{Device: "pixel"}}), StatusSettled)
	mustStatus(t, call(t, g2, AgentInfo{Name: "Codex (remote)", Resume: true}).Connect(ctx, ConnectRequest{Task: "Other"}), StatusSettled)
	mustStatus(t, call(t, g2, AgentInfo{Name: "Codex (remote)", Resume: true}).Release(ctx, ReleaseRequest{Call: Call{Device: "pixel"}}), StatusSettled)
	ageStops(g2, stopHold+time.Minute)
	answerAfterStop(t, g2, AllowOnce)
	mustStatus(t, next.Connect(ctx, ConnectRequest{Task: "After hold"}), StatusSettled)
}

// An agent on this computer whose client dropped its MCP session left its
// task for the next one (resume.go). A Stop then holds for the sessions that
// could have continued it.
func TestAfterStopKeptLocalTask(t *testing.T) {
	ctx := context.Background()
	local := AgentInfo{Name: "Claude", Reconnect: true}
	stops := map[string]func(*Gateway) error{
		"Stop":     func(g *Gateway) error { return g.Stop("pixel") },
		"Stop all": func(g *Gateway) error { return g.StopAll() },
	}
	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			g, _ := newTestGateway(t)
			first := call(t, g, local)
			mustStatus(t, first.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
			first.Close()
			if err := stop(g); err != nil {
				t.Fatal(err)
			}
			next := call(t, g, local)
			if res := next.Observe(ctx, ObserveRequest{}); res.Status != StatusStopped || !strings.Contains(res.Message, "“Lunch”") {
				t.Errorf("observe from the next session = %+v, want stopped with the task's name", res)
			}
			cards := answerAfterStop(t, g, Deny)
			mustStatus(t, next.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusDenied)
			if n := <-cards; !strings.HasPrefix(n.Detail, "You stopped “Lunch” at ") {
				t.Errorf("the card: %q", n.Detail)
			}
			// Opening yet another session does not go around the no.
			next.Close()
			last := call(t, g, local)
			mustStatus(t, last.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusStopped)
			// A Stop of another agent's task does not replace this one.
			codex := call(t, g, AgentInfo{Name: "Codex", Reconnect: true})
			mustStatus(t, codex.Connect(ctx, ConnectRequest{Task: "Other"}), StatusSettled)
			if err := g.Stop("pixel"); err != nil {
				t.Fatal(err)
			}
			mustStatus(t, last.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusStopped)
			ageStops(g, stopHold+time.Minute)
			answerAfterStop(t, g, AllowOnce)
			mustStatus(t, last.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
			mustStatus(t, last.Release(ctx, ReleaseRequest{}), StatusSettled)
			mustStatus(t, call(t, g, local).Connect(ctx, ConnectRequest{Task: "Dinner"}), StatusSettled)
			if afterStopCards(g) != 0 {
				t.Error("a card after the person let the agent in")
			}
		})
	}

	// The client may open the new session before the Stop. An older session
	// could not have continued the task, nor could one that starts later
	// than the task would have waited.
	t.Run("which sessions", func(t *testing.T) {
		const grace = 300 * time.Millisecond
		g, _ := newTestGateway(t, func(o *Options) { o.LocalResumeGrace = grace })
		older := call(t, g, local)
		first := call(t, g, local)
		mustStatus(t, first.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
		newer := call(t, g, local)
		first.Close()
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		if older.Stopped("pixel") || !newer.Stopped("pixel") {
			t.Errorf("stopped: older session %t, newer %t; want only the newer", older.Stopped("pixel"), newer.Stopped("pixel"))
		}
		if task := call(t, g, AgentInfo{Name: "Pinky", Owner: newer}); !task.Stopped("pixel") {
			t.Error("a task the newer session hands over goes around the Stop")
		}
		time.Sleep(grace + 50*time.Millisecond)
		if later := call(t, g, local); later.Stopped("pixel") || !newer.Stopped("pixel") {
			t.Errorf("stopped after the grace: a later session %t, the newer %t; want only the newer", later.Stopped("pixel"), newer.Stopped("pixel"))
		}
	})

	// A session that was open at the Stop holds it by itself: the agent's
	// other sessions, and later ones, are not affected.
	t.Run("open session", func(t *testing.T) {
		g, _ := newTestGateway(t)
		first := call(t, g, local)
		mustStatus(t, first.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		first.Close()
		mustStatus(t, call(t, g, local).Connect(ctx, ConnectRequest{Task: "Dinner"}), StatusSettled)
	})
}

// Removing the agent takes back its Stops and the person's no.
func TestAfterStopRemovedAgent(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	s, _ := connect(t, g, "Lunch")
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	answerAfterStop(t, g, Deny)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusDenied)
	if err := g.RemoveAgent(ctx, agent.Name); err != nil {
		t.Fatal(err)
	}
	g.allowAgent(agent)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
}

// Concurrent calls share one card; one cancelling does not withdraw the other's card.
func TestAfterStopConcurrent(t *testing.T) {
	ctx := context.Background()
	t.Run("one card and allow", func(t *testing.T) {
		g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
		s, _ := connect(t, g, "Lunch")
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		const calls = 12
		results := make(chan *Result, calls)
		start := make(chan struct{})
		for i := range calls {
			go func() {
				<-start
				results <- s.Connect(ctx, ConnectRequest{Task: fmt.Sprintf("Task %d", i)})
			}()
		}
		close(start)
		ids := map[string]bool{}
		for range calls {
			res := <-results
			mustStatus(t, res, StatusPending)
			ids[res.ApprovalID] = true
		}
		if len(ids) != 1 || afterStopCards(g) != 1 {
			t.Fatalf("%d approval ids, %d cards, want one", len(ids), afterStopCards(g))
		}
	})
	t.Run("two waiters allow", func(t *testing.T) {
		g, _ := newTestGateway(t)
		s, _ := connect(t, g, "Lunch")
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		results := make(chan *Result, 2)
		go func() { results <- s.Connect(ctx, ConnectRequest{Task: "Task A"}) }()
		n := waitAfterStop(t, g)
		waiting := make(chan struct{}, 1)
		go func() {
			results <- s.Connect(ctx, ConnectRequest{Task: "Task B", Call: Call{
				Progress: func(float64, float64, string) { waiting <- struct{}{} },
			}})
		}()
		select {
		case <-waiting:
		case <-time.After(3 * time.Second):
			t.Fatal("second caller did not reach the card")
		}
		if err := g.Decide(n.ID, AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
		r1, r2 := <-results, <-results
		settled, held := 0, 0
		for _, r := range []*Result{r1, r2} {
			switch {
			case r.Status == StatusSettled:
				settled++
			case r.Error == ErrLeaseHeld:
				held++
			default:
				t.Fatalf("unexpected concurrent result: %+v", r)
			}
		}
		if settled != 1 || held != 1 {
			t.Fatalf("want 1 settled and 1 lease_held, got %+v and %+v", r1, r2)
		}
	})
	t.Run("cancel after another caller got pending", func(t *testing.T) {
		g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
		s, _ := connect(t, g, "Lunch")
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		first := s.Connect(ctx, ConnectRequest{Task: "Task A"})
		mustStatus(t, first, StatusPending)
		wait, cancel := context.WithCancel(ctx)
		defer cancel()
		second := s.Connect(wait, ConnectRequest{Task: "Task B", Call: Call{
			Progress: func(float64, float64, string) { cancel() },
		}})
		if second.Error != ErrInternal || afterStopCards(g) != 1 {
			t.Fatalf("cancelled call: %+v, cards: %d", second, afterStopCards(g))
		}
		if err := g.Decide(first.ApprovalID, AllowOnce, ""); err != nil {
			t.Fatal(err)
		}
		mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Task A"}), StatusSettled)
	})
}

// However long ago the Stop was, calls hear of it and phone_connect asks.
// Only Allow ends it.
func TestAfterStopHoweverLate(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
	s, _ := connect(t, g, "Lunch")
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	for _, age := range []struct {
		by  time.Duration
		ago string
	}{{0, "just now"}, {3 * time.Hour, "3 h ago"}, {72 * time.Hour, "3 days ago"}} {
		ageStops(g, age.by)
		for _, c := range []Call{{Device: "pixel"}, {}} {
			res := s.Observe(ctx, ObserveRequest{Call: c})
			if res.Status != StatusStopped || !strings.Contains(res.Message, "The user stopped “Lunch” on Pixel 9 in Pinky "+age.ago) ||
				!strings.Contains(res.Message, "with phone_connect") || !strings.Contains(res.Message, "Pinky asks the user to allow it first") {
				t.Fatalf("a call %s (%+v): %+v", age.ago, c, res)
			}
		}
	}
	asked := s.Connect(ctx, ConnectRequest{Task: "Lunch, as asked"})
	mustStatus(t, asked, StatusPending)
	g.mu.Lock()
	at := g.stops[0].at
	g.mu.Unlock()
	if n := waitAfterStop(t, g); !strings.HasPrefix(n.Detail, "You stopped “Lunch” at "+at.Local().Format("2006-01-02 15:04")+". ") {
		t.Fatalf("the card days later: %q", n.Detail)
	}
	if err := g.Decide(asked.ApprovalID, AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	res := s.Connect(ctx, ConnectRequest{Task: "Lunch, as asked"})
	if res.Status != StatusSettled || strings.Contains(res.Message, "stopped") {
		t.Fatalf("connecting once allowed: %+v", res)
	}
	mustStatus(t, s.Release(ctx, ReleaseRequest{}), StatusSettled)
	if res := s.Observe(ctx, ObserveRequest{}); res.Error != ErrInvalidArgument {
		t.Fatalf("a call after Allow and release: %+v", res)
	}
}

// An ambiguous call must not affect another phone.
func TestStopNoticeOtherPhone(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) {
		o.Providers = append(o.Providers, demo.NewProvider(driver.IOS, demo.NewDevice("iphone", "iPhone 17", driver.IOS)))
	})
	s := g.OpenSession(agent)
	t.Cleanup(s.Close)
	waitDevices(t, g, 2)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "iphone"}, Task: "Mail"}), StatusSettled)
	res := s.Observe(ctx, ObserveRequest{})
	if res.Error != ErrInvalidArgument || !strings.Contains(res.Message, "pass device") || !strings.Contains(res.Message, "The user stopped “Lunch” on Pixel 9") {
		t.Fatalf("a call without device: %+v", res)
	}
	if res := s.Release(ctx, ReleaseRequest{}); res.Error != ErrInvalidArgument || !strings.Contains(res.Message, "pass device") {
		t.Fatalf("phone_release without device: %+v", res)
	}
	mustStatus(t, s.Observe(ctx, ObserveRequest{Call: Call{Device: "iphone"}}), StatusSettled)
	mustStatus(t, s.Observe(ctx, ObserveRequest{Call: Call{Device: "pixel"}}), StatusStopped)
}

// Newer MCP sessions of a resuming agent inherit the Stop, however late.
func TestAfterStopResumeLate(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
	first := call(t, g, grok)
	mustStatus(t, first.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	first.Close()
	ageStops(g, 48*time.Hour)
	res := call(t, g, grok).Observe(ctx, ObserveRequest{Call: Call{Device: "pixel"}})
	if res.Status != StatusStopped || !strings.Contains(res.Message, "The user stopped “Lunch” on Pixel 9") {
		t.Fatalf("a newer MCP session's call: %+v", res)
	}
	asked := call(t, g, grok).Connect(ctx, ConnectRequest{Task: "Dinner"})
	mustStatus(t, asked, StatusPending)
	if err := g.Decide(asked.ApprovalID, AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, call(t, g, grok).Connect(ctx, ConnectRequest{Task: "Dinner"}), StatusSettled)
	mustStatus(t, call(t, g, grok).Observe(ctx, ObserveRequest{Call: Call{Device: "pixel"}}), StatusSettled)
}

// Stop all records one Stop per MCP session, names only running tasks, and tracks each phone independently.
func TestAfterStopAll(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) {
		o.Providers = append(o.Providers,
			demo.NewProvider(driver.IOS, demo.NewDevice("iphone", "iPhone 17", driver.IOS)),
			demo.NewProvider(driver.IOS, demo.NewDevice("ipad", "iPad", driver.IOS)),
		)
	})
	waitDevices(t, g, 3)
	s := call(t, g, grok)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}), StatusSettled)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "iphone"}, Task: "Mail"}), StatusSettled)
	if err := g.StopAll(); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	n := len(g.stops)
	g.mu.Unlock()
	if n != 1 {
		t.Fatalf("Stops after StopAll = %d, want 1", n)
	}
	cards := answerAfterStop(t, g, AllowOnce)
	mustStatus(t, call(t, g, grok).Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Dinner"}), StatusSettled)
	if c := <-cards; !strings.HasPrefix(c.Detail, "You stopped “Lunch” at ") || !strings.Contains(c.Detail, ". Grok Bot (remote) now wants to connect for “Dinner”.\nAllowing restores ") {
		t.Fatalf("pixel card after StopAll: %q", c.Detail)
	}
	// Allowing Pixel leaves iPhone still barred.
	g.mu.Lock()
	st, _ := g.stopStateLocked(s, "iphone")
	g.mu.Unlock()
	if st != stopAsk {
		t.Fatalf("iphone state after allowing pixel = %v, want stopAsk", st)
	}
	cards = answerAfterStop(t, g, AllowOnce)
	mustStatus(t, call(t, g, grok).Connect(ctx, ConnectRequest{Call: Call{Device: "ipad"}, Task: "Notes"}), StatusSettled)
	if c := <-cards; !strings.HasPrefix(c.Detail, "You pressed Stop all at ") || !strings.Contains(c.Detail, ". Grok Bot (remote) now wants to connect for “Notes”.\nAllowing restores ") {
		t.Fatalf("ipad card after StopAll: %q", c.Detail)
	}
}

// An old approval must never lift a newer Stop.
func TestAfterStopOldCardNewStop(t *testing.T) {
	windowsClock(t) // everything in one tick
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
	earlier := call(t, g, grok)
	first := call(t, g, grok)
	mustStatus(t, first.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	old := call(t, g, grok).Connect(ctx, ConnectRequest{Task: "Lunch"})
	mustStatus(t, old, StatusPending)
	mustStatus(t, earlier.Connect(ctx, ConnectRequest{Task: "Mail"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	if err := g.Decide(old.ApprovalID, AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	if res := earlier.Connect(ctx, ConnectRequest{Task: "Mail"}); res.Status != StatusPending || res.ApprovalID == old.ApprovalID {
		t.Fatalf("after the later Stop, with the earlier Stop's card allowed: %+v", res)
	}
}

// After Stop all, each phone has its own answer.
func TestAfterStopAllPerPhone(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) {
		o.Providers = append(o.Providers, demo.NewProvider(driver.IOS, demo.NewDevice("iphone", "iPhone 17", driver.IOS)))
		o.MaxBlock = 20 * time.Millisecond
	})
	s := g.OpenSession(agent)
	t.Cleanup(s.Close)
	waitDevices(t, g, 2)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}), StatusSettled)
	if err := g.StopAll(); err != nil {
		t.Fatal(err)
	}
	asked := s.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"})
	mustStatus(t, asked, StatusPending)
	if err := g.Decide(asked.ApprovalID, Deny, ""); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}), StatusStopped)
	other := s.Connect(ctx, ConnectRequest{Call: Call{Device: "iphone"}, Task: "Mail"})
	if other.Status != StatusPending || other.ApprovalID == asked.ApprovalID {
		t.Fatalf("the other phone after a no for the first: %+v", other)
	}
	if err := g.Decide(other.ApprovalID, AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "iphone"}, Task: "Mail"}), StatusSettled)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}), StatusStopped)
}

// A phone removed with its task running leaves a Stop no card can answer:
// calls hear of it only for stopHold.
func TestStopNoticeRemovedPhone(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	s, _ := connect(t, g, "Lunch")
	if err := g.RemoveDevice(ctx, "pixel", RemoveOptions{}); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusStopped)
	ageStops(g, stopHold+time.Second)
	if res := s.Observe(ctx, ObserveRequest{}); res.Status == StatusStopped {
		t.Fatalf("a call long after the phone was removed: %+v", res)
	}
}

func stopTestPhones(t *testing.T) *Gateway {
	t.Helper()
	g, _ := newTestGateway(t, func(o *Options) {
		o.Providers = append(o.Providers, demo.NewProvider(driver.IOS, demo.NewDevice("iphone", "iPhone 17", driver.IOS)))
		o.MaxBlock = 30 * time.Millisecond
	})
	waitDevices(t, g, 2)
	return g
}

// The order in which Stop all visits two MCP sessions must not change who can reconnect.
func TestAfterStopAllRemotePhones(t *testing.T) {
	g := stopTestPhones(t)
	first, second := call(t, g, grok), call(t, g, grok)
	ctx := context.Background()
	pixel := ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}
	iphone := ConnectRequest{Call: Call{Device: "iphone"}, Task: "Mail"}
	mustStatus(t, first.Connect(ctx, pixel), StatusSettled)
	mustStatus(t, second.Connect(ctx, iphone), StatusSettled)
	if err := g.StopAll(); err != nil {
		t.Fatal(err)
	}
	a := first.Connect(ctx, pixel)
	mustStatus(t, a, StatusPending)
	if b := second.Connect(ctx, pixel); b.ApprovalID != a.ApprovalID {
		t.Fatalf("expected one card for Pixel, got %+v and %+v", a, b)
	}
	b := second.Connect(ctx, iphone)
	mustStatus(t, b, StatusPending)
	if a.ApprovalID == b.ApprovalID || afterStopCards(g) != 2 {
		t.Fatal("expected separate cards for the two phones")
	}
	if err := g.Decide(b.ApprovalID, AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, second.Connect(ctx, iphone), StatusSettled)
	mustStatus(t, first.Connect(ctx, pixel), StatusPending)
}

// A second Stop all on iPhone must preserve the earlier Pixel task and its timestamp.
func TestAfterStopAllRepeated(t *testing.T) {
	for _, a := range []AgentInfo{agent, grok} {
		t.Run(a.Name, func(t *testing.T) {
			g := stopTestPhones(t)
			ctx := context.Background()
			first := call(t, g, a)
			pixel := ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}
			iphone := ConnectRequest{Call: Call{Device: "iphone"}, Task: "Mail"}
			mustStatus(t, first.Connect(ctx, pixel), StatusSettled)
			if err := g.StopAll(); err != nil {
				t.Fatal(err)
			}
			ageStops(g, 48*time.Hour)
			g.mu.Lock()
			when := g.stops[0].at.Local().Format("2006-01-02 15:04")
			g.mu.Unlock()
			next := first
			if a.Resume {
				next = call(t, g, a)
			}
			allowPhone := func() {
				t.Helper()
				r := next.Connect(ctx, iphone)
				mustStatus(t, r, StatusPending)
				if err := g.Decide(r.ApprovalID, AllowOnce, ""); err != nil {
					t.Fatal(err)
				}
				mustStatus(t, next.Connect(ctx, iphone), StatusSettled)
			}
			allowPhone()
			if err := g.StopAll(); err != nil {
				t.Fatal(err)
			}
			allowPhone()
			if res := next.Release(ctx, ReleaseRequest{}); res.Error != ErrInvalidArgument {
				t.Fatalf("ambiguous release: %+v", res)
			}
			mustStatus(t, next.Observe(ctx, ObserveRequest{Call: iphone.Call}), StatusSettled)
			mustStatus(t, next.Connect(ctx, pixel), StatusPending)
			if card := waitAfterStop(t, g); !strings.Contains(card.Detail, "“Lunch” at "+when) {
				t.Fatalf("lost the earlier Stop: %q", card.Detail)
			}
			mustStatus(t, first.Connect(ctx, pixel), StatusPending)
		})
	}
}

func TestStopRemovedPhoneRequiresDevice(t *testing.T) {
	for _, tool := range []string{"observe", "release"} {
		t.Run(tool, func(t *testing.T) {
			g := stopTestPhones(t)
			s := call(t, g, agent)
			ctx := context.Background()
			mustStatus(t, s.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}), StatusSettled)
			if err := g.RemoveDevice(ctx, "pixel", RemoveOptions{}); err != nil {
				t.Fatal(err)
			}
			ageStops(g, 24*time.Hour)
			phone := Call{Device: "iphone"}
			mustStatus(t, s.Connect(ctx, ConnectRequest{Call: phone, Task: "Mail"}), StatusSettled)
			var res *Result
			if tool == "release" {
				res = s.Release(ctx, ReleaseRequest{})
			} else {
				res = s.Observe(ctx, ObserveRequest{})
			}
			if res.Error != ErrInvalidArgument || !strings.Contains(res.Message, "pass device") {
				t.Fatalf("ambiguous %s: %+v", tool, res)
			}
			mustStatus(t, s.Observe(ctx, ObserveRequest{Call: phone}), StatusSettled)
		})
	}
}

// Rejecting an ambiguous call must leave the other phone with its current MCP session.
func TestAfterStopBeforeAdoption(t *testing.T) {
	g := stopTestPhones(t)
	ctx := context.Background()
	first := call(t, g, grok)
	mustStatus(t, first.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	phone := Call{Device: "iphone"}
	mustStatus(t, first.Connect(ctx, ConnectRequest{Call: phone, Task: "Mail"}), StatusSettled)
	if r := call(t, g, grok).Release(ctx, ReleaseRequest{}); r.Error != ErrInvalidArgument {
		t.Fatalf("ambiguous release: %+v", r)
	}
	if r := call(t, g, grok).Observe(ctx, ObserveRequest{}); r.Error != ErrInvalidArgument {
		t.Fatalf("ambiguous observe: %+v", r)
	}
	mustStatus(t, first.Observe(ctx, ObserveRequest{Call: phone}), StatusSettled)
}

// handOver opens the session of a task that owner handed Pinky's own agent,
// as mcp.Server.ConnectFor does.
func handOver(t *testing.T, g *Gateway, owner *Session, f ...func(*AgentInfo)) *Session {
	t.Helper()
	a := owner.Agent()
	a.Resume, a.Reconnect, a.Pilot, a.Owner = false, false, true, owner
	for _, x := range f {
		x(&a)
	}
	return call(t, g, a)
}

func personContinued(a *AgentInfo) { a.PersonContinued = true }

// A Stop holds between an MCP session and the tasks it hands over, in both
// directions and between two of the tasks, with one card and one answer.
func TestAfterStopHandedOver(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name            string
		stopped, barred func(owner, task, next *Session) *Session
	}{
		{"session to task", func(o, _, _ *Session) *Session { return o }, func(_, _, n *Session) *Session { return n }},
		{"task to session", func(_, x, _ *Session) *Session { return x }, func(o, _, _ *Session) *Session { return o }},
		{"task to task", func(_, x, _ *Session) *Session { return x }, func(_, _, n *Session) *Session { return n }},
	} {
		for _, all := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, all %v", c.name, all), func(t *testing.T) {
				g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
				owner := call(t, g, agent)
				task, next := handOver(t, g, owner), handOver(t, g, owner)
				stopped, barred := c.stopped(owner, task, next), c.barred(owner, task, next)
				mustStatus(t, stopped.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
				stop := func() error { return g.Stop("pixel") }
				if all {
					stop = g.StopAll
				}
				if err := stop(); err != nil {
					t.Fatal(err)
				}
				asked := barred.Connect(ctx, ConnectRequest{Task: "Dinner"})
				mustStatus(t, asked, StatusPending)
				again := stopped.Connect(ctx, ConnectRequest{Task: "Lunch"})
				if again.ApprovalID != asked.ApprovalID || afterStopCards(g) != 1 {
					t.Fatalf("cards %s and %s, %d open; want one", asked.ApprovalID, again.ApprovalID, afterStopCards(g))
				}
				if err := g.Decide(asked.ApprovalID, Deny, ""); err != nil {
					t.Fatal(err)
				}
				for _, s := range []*Session{owner, task, next} {
					mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Dinner"}), StatusStopped)
				}
				if afterStopCards(g) != 0 {
					t.Fatal("a card after the person's no")
				}
				// Another MCP session of the agent, and its tasks, are apart.
				other := call(t, g, agent)
				for _, s := range []*Session{other, handOver(t, g, other)} {
					mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Other window"}), StatusSettled)
					mustStatus(t, s.Release(ctx, ReleaseRequest{}), StatusSettled)
				}
				ageStops(g, stopHold+time.Minute)
				asked = barred.Connect(ctx, ConnectRequest{Task: "Dinner"})
				mustStatus(t, asked, StatusPending)
				if err := g.Decide(asked.ApprovalID, AllowOnce, ""); err != nil {
					t.Fatal(err)
				}
				for _, s := range []*Session{owner, task, next} {
					mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Dinner"}), StatusSettled)
					mustStatus(t, s.Release(ctx, ReleaseRequest{}), StatusSettled)
				}
			})
		}
	}
}

// For a remote agent, whose client may open a session for every call, a
// Stop of a task it handed over holds for its newer sessions and their tasks.
func TestAfterStopHandedOverResume(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
	first := call(t, g, grok)
	task := handOver(t, g, first)
	mustStatus(t, task.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	first.Close()
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	task.Close()
	asked := call(t, g, grok).Connect(ctx, ConnectRequest{Task: "Dinner"})
	mustStatus(t, asked, StatusPending)
	next := handOver(t, g, call(t, g, grok))
	if res := next.Connect(ctx, ConnectRequest{Task: "Dinner"}); res.ApprovalID != asked.ApprovalID {
		t.Fatalf("a task of a newer session: %+v", res)
	}
	if err := g.Decide(asked.ApprovalID, AllowOnce, ""); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, next.Connect(ctx, ConnectRequest{Task: "Dinner"}), StatusSettled)
}

// The person's own Continue needs no card, and is no Allow for the agent; a
// new Stop of the continued task holds again. Unattended runs have nobody to ask.
func TestAfterStopPersonContinued(t *testing.T) {
	windowsClock(t) // everything in one tick
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
	owner := call(t, g, agent)
	mustStatus(t, handOver(t, g, owner).Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, handOver(t, g, owner, func(a *AgentInfo) { a.Unattended = true }).Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusStopped)
	s := handOver(t, g, owner, personContinued)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	mustStatus(t, s.Observe(ctx, ObserveRequest{Call: Call{Device: "pixel"}}), StatusSettled)
	if afterStopCards(g) != 0 || !owner.Stopped("pixel") {
		t.Fatalf("%d cards, the agent stopped: %v", afterStopCards(g), owner.Stopped("pixel"))
	}
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	mustStatus(t, s.Observe(ctx, ObserveRequest{Call: Call{Device: "pixel"}}), StatusStopped)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusPending)
}

// The MCP session may end before a task it handed over: the card stays while
// the task waits, and the Stop holds, also after a later Stop elsewhere.
func TestAfterStopOwnerCloses(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.MaxBlock = 30 * time.Millisecond })
	owner := call(t, g, agent)
	mustStatus(t, owner.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	task := handOver(t, g, owner)
	asked := task.Connect(ctx, ConnectRequest{Task: "Dinner"})
	mustStatus(t, asked, StatusPending)
	owner.Close()
	if afterStopCards(g) != 1 {
		t.Fatal("the card went with the session that handed the task over")
	}
	other, _ := connect(t, g, "Other window")
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	if res := task.Connect(ctx, ConnectRequest{Task: "Dinner"}); res.ApprovalID != asked.ApprovalID {
		t.Fatalf("after another session's Stop: %+v", res)
	}
	task.Close()
	if afterStopCards(g) != 0 {
		t.Fatal("a card nobody is left for")
	}
	other.Close()
}

// A Stop on one phone leaves the calls of the session, or of its task, on
// another phone alone, also without device: each makes its own calls.
func TestAfterStopHandedOverOtherPhone(t *testing.T) {
	ctx := context.Background()
	for _, taskStopped := range []bool{true, false} {
		g := stopTestPhones(t)
		owner := call(t, g, agent)
		stopped, working := handOver(t, g, owner), owner
		if !taskStopped {
			stopped, working = working, stopped
		}
		mustStatus(t, stopped.Connect(ctx, ConnectRequest{Call: Call{Device: "pixel"}, Task: "Lunch"}), StatusSettled)
		mustStatus(t, working.Connect(ctx, ConnectRequest{Call: Call{Device: "iphone"}, Task: "Mail"}), StatusSettled)
		if err := g.Stop("pixel"); err != nil {
			t.Fatal(err)
		}
		mustStatus(t, working.Observe(ctx, ObserveRequest{}), StatusSettled)
		mustStatus(t, working.Observe(ctx, ObserveRequest{Call: Call{Device: "pixel"}}), StatusStopped)
		mustStatus(t, working.Release(ctx, ReleaseRequest{}), StatusSettled)
	}
}

// Removing the agent clears the Stops of the tasks it handed over.
func TestAfterStopHandedOverRemoved(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t)
	owner := call(t, g, agent)
	mustStatus(t, handOver(t, g, owner).Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	if err := g.Stop("pixel"); err != nil {
		t.Fatal(err)
	}
	if !owner.Stopped("pixel") {
		t.Fatal("the Stop does not hold for the session")
	}
	if err := g.RemoveAgent(ctx, agent.Name); err != nil {
		t.Fatal(err)
	}
	g.allowAgent(agent)
	mustStatus(t, owner.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
}
