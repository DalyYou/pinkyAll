package gateway

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/DIYgod/pinky/internal/approval"
)

// Removing an agent from Pinky (the client's Remove in Settings › Agents).
// The gateway forgets that the person allowed the agent and what it may
// do, in memory and in history's agents table, with the Always allow
// answers kept for it (policy.Engine.ForgetAgent); its sessions and tasks
// stay in Activity. What it does on a phone stops as with Stop, the tasks
// it handed Pinky's own agent too (their sessions carry its name), and its
// calls waiting for the person are withdrawn. Its next phone_connect is a
// first connection again, which the person answers on a New agent card.
//
// Agents are told apart by the name their client gives, so the removal is
// of the name. A session of the agent that is still open stays open, as
// its MCP client holds it; until the person allows the agent again, the
// session's calls other than phone_connect are told the person stopped
// it, and its phone_connect asks the person (Connect asks before it looks
// at Stops). For that, and so that a first connection already reading the
// agent from history cannot bring back the old approval before the row is
// deleted, the gateway keeps the name in memory, marked removed
// (agentState.removed), rather than dropping it. Allowing the agent again
// (allowAgent, SetAgentScope) lifts the mark. The removal also takes back
// the Stops that kept the agent's sessions off phones, and the person's
// answers to them (Gateway.stops;
// afterstop.go): once the person allows it again, it may use every phone,
// as a new agent may.

// ErrUnknownAgent is returned by RemoveAgent for an agent the gateway does
// not know, or one the person removed and has not allowed again.
var ErrUnknownAgent = errors.New("unknown agent")

// RemoveAgent removes an agent from Pinky, by name: its approval and scope
// and its Always allow answers are deleted, its leases end as with Stop,
// its calls waiting for the person are withdrawn, and its next
// phone_connect asks the person as a new agent's does. It returns
// ErrUnknownAgent for an agent that never connected, or one already
// removed.
func (g *Gateway) RemoveAgent(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return ErrUnknownAgent
	}
	// History is read before the lock: store I/O never runs under g.mu.
	stored := false
	if g.store != nil {
		_, found, err := g.store.Agent(ctx, name)
		if err != nil {
			return err
		}
		stored = found
	}
	g.mu.Lock()
	st, ok := g.agents[name]
	if (ok && st.gone()) || (!ok && !stored) {
		g.mu.Unlock()
		return ErrUnknownAgent
	}
	if !ok {
		st = &agentState{name: name}
		g.agents[name] = st
	}
	st.approved, st.scope, st.removed = false, g.opt.DefaultScope, true
	// Its tasks end as with Stop: those of its open sessions, those kept
	// for its next session (resume.go), and those Pinky's own agent does
	// for it. A call in the middle of an action learns it was stopped
	// (finish).
	tasks := 0
	for _, d := range g.devices {
		if l := d.lease; l != nil && !l.ended && l.session.agent.Name == name {
			g.endLeaseLocked(l, OutcomeStopped, "")
			tasks++
		}
	}
	// The removal holds its sessions off the phones until the person
	// allows the agent again (removedLocked); the Stops go with it.
	g.stops = slices.DeleteFunc(g.stops, func(n *stopNote) bool { return n.session.agent.Name == name })
	if g.store != nil {
		// Queued under the lock, after any SaveAgent before it.
		g.rec.do(func(ctx context.Context) error { return g.store.DeleteAgent(ctx, name) })
	}
	g.mu.Unlock()
	g.log.Info("agent removed", "agent", name, "tasks", tasks)

	// Its calls waiting for the person, its first connection's included:
	// every approval names its agent.
	gone := g.approvals.WithdrawWhere(func(i approval.Info) bool { return i.Agent == name }, OutcomeStopped)
	g.closePendingSteps(gone, OutcomeStopped)
	if err := g.policy.ForgetAgent(name); err != nil {
		g.log.Warn("remove agent: Always allow answers", "agent", name, "err", err)
	}
	g.emit(Event{Kind: EventTasks})
	g.emit(Event{Kind: EventNeeds})
	return nil
}

// gone reports whether the person removed the agent and has not allowed it
// again. The caller holds g.mu.
func (st *agentState) gone() bool { return st.removed && !st.approved }

// removedLocked reports whether the person removed s's agent and has not
// allowed it again. The caller holds g.mu.
func (g *Gateway) removedLocked(s *Session) bool {
	st, ok := g.agents[s.agent.Name]
	return ok && st.gone()
}
