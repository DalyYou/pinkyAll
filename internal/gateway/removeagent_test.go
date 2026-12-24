package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/policy"
)

// answerNewAgent answers an agent's first connection card, once it shows.
// Tests run it in a goroutine of their own.
func answerNewAgent(t *testing.T, g *Gateway, name string, d Decision) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, n := range g.Needs() {
			if n.Rule == "New agent" && n.Agent == name {
				if err := g.Decide(n.ID, d, ""); err != nil {
					t.Error(err)
				}
				return
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Errorf("no first connection card for %s: %+v", name, g.Needs())
}

func allowNewAgent(t *testing.T, g *Gateway, name string) { answerNewAgent(t, g, name, AllowOnce) }

// agentListed returns how Agents lists an agent, and whether it does.
func agentListed(t *testing.T, g *Gateway, name string) (AgentView, bool) {
	t.Helper()
	list, err := g.Agents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.Name == name {
			return a, true
		}
	}
	return AgentView{}, false
}

// Removing an agent stops what it does, as Stop does, takes back its calls
// waiting for the person, deletes its approval, scope and Always allow
// answers, and its next phone_connect asks the person again, even from
// the session it used before.
func TestRemoveAgent(t *testing.T) {
	ctx := context.Background()
	g, dev := newTestGateway(t, func(o *Options) {
		o.TrustNewAgents = false
		o.DataDir = t.TempDir()
		o.MaxBlock = 2 * time.Second
	})
	s := g.OpenSession(agent)
	defer s.Close()
	go allowNewAgent(t, g, agent.Name)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Reorder last week's lunch"}), StatusSettled)
	g.SetAgentScope(agent.Name, Scope{Mode: ScopeApps, Apps: []string{"Dinely"}})
	grant := policy.Grant{Rule: policy.RulePhoneSettings, Agent: agent.Name, Device: "pixel", DeviceName: "Pixel 9"}
	other := policy.Grant{Rule: policy.RulePhoneSettings, Agent: "Codex", Device: "pixel", DeviceName: "Pixel 9"}
	for _, gr := range []policy.Grant{grant, other} {
		if _, err := g.policy.KeepStanding(gr); err != nil {
			t.Fatal(err)
		}
	}

	// It waits for the person on a payment when it is removed.
	cart := toCart(t, s)
	removed := make(chan struct{})
	go func() {
		defer close(removed)
		n := waitNeed(t, g)
		if n.Rule != "Payments" {
			t.Errorf("need %+v", n)
		}
		if err := g.RemoveAgent(ctx, agent.Name); err != nil {
			t.Error(err)
		}
	}()
	mustStatus(t, tap(s, ref(t, cart, "Place order · $12.80")), StatusStopped)
	<-removed // the call may return before the removal is done
	if dev.Current() != "cart" || len(g.Needs()) != 0 {
		t.Fatalf("the removal acted or left a card: screen %s, needs %+v", dev.Current(), g.Needs())
	}
	if tasks := g.Tasks(); len(tasks) == 0 || tasks[0].State != TaskStopped {
		t.Fatalf("tasks after the removal: %+v", tasks)
	}
	if d := g.Devices()[0]; d.Status != DeviceIdle {
		t.Fatalf("device after the removal: %+v", d)
	}
	// Its other calls are told it was stopped.
	mustStatus(t, s.Observe(ctx, ObserveRequest{}), StatusStopped)
	mustStatus(t, s.Act(ctx, Call{Device: "pixel"}, Action{Tool: "key", Key: "home"}), StatusStopped)

	// Gone from the list and from history; its Always allow went too.
	if a, ok := agentListed(t, g, agent.Name); ok {
		t.Fatalf("removed agent listed: %+v", a)
	}
	g.Flush()
	if _, found, err := g.store.Agent(ctx, agent.Name); err != nil || found {
		t.Fatalf("history still has the agent: %v %v", found, err)
	}
	if g.policy.Standing(policy.Grant{Rule: grant.Rule, Agent: grant.Agent, Device: grant.Device}) {
		t.Fatal("the removed agent kept its Always allow")
	}
	if !g.policy.Standing(policy.Grant{Rule: other.Rule, Agent: other.Agent, Device: other.Device}) {
		t.Fatal("another agent lost its Always allow")
	}

	// Removing it again, an agent never seen, or no name.
	for _, name := range []string{agent.Name, "Nobody", ""} {
		if err := g.RemoveAgent(ctx, name); !errors.Is(err, ErrUnknownAgent) {
			t.Fatalf("RemoveAgent(%q) = %v, want ErrUnknownAgent", name, err)
		}
	}

	// Its next phone_connect, from the same session, is a first
	// connection: the person is asked, and refusing keeps it out.
	go answerNewAgent(t, g, agent.Name, Deny)
	if res := s.Connect(ctx, ConnectRequest{Task: "Lunch, again"}); res.Status != StatusDenied || res.Rule != "New agent" {
		t.Fatalf("connect after the removal, refused: %+v", res)
	}
	if a, ok := agentListed(t, g, agent.Name); ok {
		t.Fatalf("refused agent listed: %+v", a)
	}
	// Allowed again, it connects from the same session, with the default
	// scope rather than the one it had.
	go allowNewAgent(t, g, agent.Name)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch, again"}), StatusSettled)
	if a, ok := agentListed(t, g, agent.Name); !ok || !a.Approved || a.Scope.Mode != ScopeEverything {
		t.Fatalf("agent allowed again: %+v %v", a, ok)
	}
	mustStatus(t, s.Act(ctx, Call{}, Action{Tool: "launch", App: "Chatter"}), StatusSettled)
	g.Flush()
	if rec, found, err := g.store.Agent(ctx, agent.Name); err != nil || !found || rec.ApprovedAt.IsZero() {
		t.Fatalf("history after allowing it again: %+v %v %v", rec, found, err)
	}
}

// An agent known only from history, as after a restart, is removed too:
// its stored approval does not come back.
func TestRemoveAgentFromHistory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	g, _ := newTestGateway(t, func(o *Options) { o.TrustNewAgents = false; o.DataDir = dir; o.MaxBlock = 2 * time.Second })
	codex := AgentInfo{Name: "Codex", Client: "codex 1.0"}
	s := g.OpenSession(codex)
	go allowNewAgent(t, g, codex.Name)
	mustStatus(t, s.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	s.CloseNow()
	g.Close()

	g, _ = newTestGateway(t, func(o *Options) { o.TrustNewAgents = false; o.DataDir = dir; o.MaxBlock = 30 * time.Millisecond })
	if a, ok := agentListed(t, g, codex.Name); !ok || !a.Approved {
		t.Fatalf("stored agent: %+v %v", a, ok)
	}
	if err := g.RemoveAgent(ctx, codex.Name); err != nil {
		t.Fatal(err)
	}
	// At once, before history has deleted the row.
	s = g.OpenSession(codex)
	defer s.Close()
	if res := s.Connect(ctx, ConnectRequest{Task: "Lunch"}); res.Status != StatusPending || res.Rule != "New agent" {
		t.Fatalf("connect after removing a stored agent: %+v", res)
	}
	if a, ok := agentListed(t, g, codex.Name); ok {
		t.Fatalf("removed agent listed: %+v", a)
	}
}

// A remote agent's lease kept for its next session ends with the removal,
// and the removal's Stop does not keep the agent off the phone once the
// person allows it again.
func TestRemoveRemoteAgent(t *testing.T) {
	ctx := context.Background()
	remote := AgentInfo{Name: "Codex (remote)", Client: "codex 1.0", Resume: true}
	g, _ := newTestGateway(t, func(o *Options) { o.TrustNewAgents = false; o.MaxBlock = 2 * time.Second })
	first := call(t, g, remote)
	go allowNewAgent(t, g, remote.Name)
	mustStatus(t, first.Connect(ctx, ConnectRequest{Task: "Lunch"}), StatusSettled)
	first.Close() // the lease waits for its next session
	if d := g.Devices()[0]; d.Status == DeviceIdle {
		t.Fatal("the lease was not kept")
	}
	if err := g.RemoveAgent(ctx, remote.Name); err != nil {
		t.Fatal(err)
	}
	if d := g.Devices()[0]; d.Status != DeviceIdle {
		t.Fatalf("the kept lease outlived the removal: %+v", d)
	}
	if res := call(t, g, remote).Act(ctx, Call{}, Action{Tool: "key", Key: "home"}); res.Status != StatusStopped {
		t.Fatalf("a new session's call after the removal: %+v", res)
	}
	// Asked again, not held off for stopHold.
	go allowNewAgent(t, g, remote.Name)
	mustStatus(t, call(t, g, remote).Connect(ctx, ConnectRequest{Task: "Lunch, again"}), StatusSettled)
}

// A first connection waiting for the person when the agent is removed is
// withdrawn: the agent is told it was not allowed.
func TestRemoveAgentWaitingForApproval(t *testing.T) {
	ctx := context.Background()
	g, _ := newTestGateway(t, func(o *Options) { o.TrustNewAgents = false; o.MaxBlock = 2 * time.Second })
	s := g.OpenSession(AgentInfo{Name: "Codex"})
	defer s.Close()
	done := make(chan *Result, 1)
	go func() { done <- s.Connect(ctx, ConnectRequest{Task: "Lunch"}) }()
	waitNeed(t, g)
	if err := g.RemoveAgent(ctx, "Codex"); err != nil {
		t.Fatal(err)
	}
	if res := <-done; res.Status != StatusDenied || res.Rule != "New agent" {
		t.Fatalf("connect waiting when the agent was removed: %+v", res)
	}
	if n := g.Needs(); len(n) != 0 {
		t.Fatalf("needs after the removal: %+v", n)
	}
}
