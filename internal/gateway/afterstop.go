package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/DIYgod/pinky/internal/approval"
)

// Several conversations can share an MCP session for days, so a Stop does
// not bar it for good. But Stop is the user's emergency brake: nothing lets
// the agent back onto the phone except their Allow, however long ago the
// Stop was. phone_connect asks them with a card that names the stopped task.
//
// Deny or no answer refuses further requests for stopHold, so an agent that
// keeps trying shows one card in that time. Then it may ask again.
//
// A task handed to Pinky's own agent (phone_task_run) runs in a gateway
// session of its own, whose AgentInfo.Owner is the MCP session that handed
// it over. Stops count by owner, so one Stop, card and answer hold for the
// MCP session and all the tasks it hands over.
// Gateway.mu protects all Stop state.

const (
	stopHold      = 10 * time.Minute
	afterStopRule = "After Stop"
)

type stopStatus int

const (
	stopNone stopStatus = iota
	stopAsk
	stopRefused
)

// One stopNote per Stop, shared by all MCP sessions that inherit it.
type stopNote struct {
	session *Session              // session that held the tasks; its owner's group is barred
	device  string                // "" for Stop all, which bars every phone
	tasks   map[string]string     // the stopped tasks' titles by device id
	at      time.Time             // a stamp: ordered against sessions and other Stops (clock.go)
	phones  map[string]*stopPhone // per-device state

	// inheritUntil is set when session had closed and only its leases were
	// kept (keepLocked): newer sessions of the same local agent that start
	// before then inherit the Stop, as they would have continued the task.
	inheritUntil time.Time
}

type stopPhone struct {
	allowed bool
	refused time.Time // Deny or timeout refuses until then
	card    string    // the refused card: a retry with its id can collect the note
}

func (n *stopNote) covers(device string) bool { return n.device == "" || n.device == device }

func (n *stopNote) on(device string) stopPhone {
	if p := n.phones[device]; p != nil {
		return *p
	}
	return stopPhone{}
}

func (n *stopNote) edit(device string) *stopPhone {
	p := n.phones[device]
	if p == nil {
		if n.phones == nil {
			n.phones = map[string]*stopPhone{}
		}
		p = &stopPhone{}
		n.phones[device] = p
	}
	return p
}

// bars reports whether the user has yet to allow the agent back on device.
func (n *stopNote) bars(device string) bool {
	return n.covers(device) && !n.on(device).allowed
}

// owner is the MCP session that s works for: the one that handed Pinky the
// task s does, or s itself.
func (s *Session) owner() *Session {
	if o := s.agent.Owner; o != nil {
		return o
	}
	return s
}

// ownerInUseLocked reports whether owner, or a task it handed over, still
// has a session open.
func (g *Gateway) ownerInUseLocked(owner *Session) bool {
	for _, s := range g.sessions {
		if s.owner() == owner {
			return true
		}
	}
	return false
}

// countsFor includes the tasks an MCP session handed over, and newer MCP
// sessions of the same agent that inherit the Stop (sharedWith). A task the
// person continued is held only by the Stops since.
func (n *stopNote) countsFor(s *Session) bool {
	if s.agent.PersonContinued && !n.at.After(s.started) {
		return false
	}
	o, p := n.session.owner(), s.owner()
	return o == p || (n.sharedWith(s) && o.seq < p.seq)
}

// heldBy reports whether s itself, or an MCP session it resumes, held the
// stopped tasks, so that a late call of s may be meant for them. A task
// that was handed over makes its calls in its own session.
func (n *stopNote) heldBy(s *Session) bool {
	o := n.session
	return o == s || (o.agent.Owner == nil && s.agent.Owner == nil && n.countsFor(s))
}

// sharedWith groups MCP sessions by agent for answers. Unlike countsFor, it
// includes older MCP sessions.
func (n *stopNote) sharedWith(s *Session) bool {
	o, p := n.session.owner(), s.owner()
	if o == p {
		return true
	}
	if o.agent.Name != p.agent.Name {
		return false
	}
	return (o.agent.Resume && p.agent.Resume) ||
		(p.agent.Reconnect && p.started.Before(n.inheritUntil))
}

// inUse reports whether the Stop still holds for a session, or may for one
// yet to come. The caller holds g.mu.
func (n *stopNote) inUse() bool {
	if n.session.owner().agent.Resume || time.Now().Before(n.inheritUntil) {
		return true
	}
	for _, s := range n.session.g.sessions {
		if n.sharedWith(s) {
			return true
		}
	}
	return false
}

// A later Stop all can replace an earlier one only if it covers every
// affected MCP session and no task or cooldown would be lost.
func (n *stopNote) supersededBy(next *stopNote) bool {
	if !n.inUse() {
		return true
	}
	if n.device != "" {
		return n.on(n.device).allowed
	}
	if next.device != "" || !next.countsFor(n.session) {
		return false
	}
	for dev := range n.tasks {
		if n.bars(dev) {
			return false
		}
	}
	for _, p := range n.phones {
		if !p.allowed && next.at.Before(p.refused) {
			return false
		}
	}
	return true
}

func (g *Gateway) noteStopLocked(s *Session, device, task string) {
	g.addStopLocked(&stopNote{session: s, device: device, tasks: map[string]string{device: task}, at: stamp()})
}

func (g *Gateway) addStopLocked(n *stopNote) {
	if s := n.session; s.closed && s.agent.Reconnect {
		n.inheritUntil = n.at.Add(g.opt.LocalResumeGrace)
	}
	kept := g.stops[:0]
	for _, x := range g.stops {
		if !x.supersededBy(n) {
			kept = append(kept, x)
		}
	}
	clear(g.stops[len(kept):])
	g.stops = append(kept, n)
}

func (g *Gateway) stopsLocked(s *Session, device string) []*stopNote {
	var out []*stopNote
	for _, n := range g.stops {
		if n.countsFor(s) && n.bars(device) {
			out = append(out, n)
		}
	}
	return out
}

// A refusal takes precedence. Otherwise ask about the latest Stop.
func (g *Gateway) stopStateLocked(s *Session, device string) (stopStatus, *stopNote) {
	now := time.Now()
	var last *stopNote
	for _, n := range g.stopsLocked(s, device) {
		if now.Before(n.on(device).refused) {
			return stopRefused, n
		}
		if last == nil || n.at.After(last.at) {
			last = n
		}
	}
	if last != nil {
		return stopAsk, last
	}
	return stopNone, nil
}

// barredLocked checks access for calls other than phone_connect.
func (g *Gateway) barredLocked(s *Session, d *device) bool {
	st, _ := g.stopStateLocked(s, d.id)
	return st != stopNone || g.removedLocked(s)
}

// Stopped reports whether a Stop keeps the session off a phone until the
// person allows it back.
func (s *Session) Stopped(deviceID string) bool {
	s.g.mu.Lock()
	defer s.g.mu.Unlock()
	st, _ := s.g.stopStateLocked(s, deviceID)
	return st != stopNone
}

// Several Stops may apply after Stop all or an HTTP reconnect.
func (g *Gateway) stoppedTaskLocked(s *Session, device string) *stopNote {
	var latest *stopNote
	for _, n := range g.stopsLocked(s, device) {
		if n.tasks[device] != "" && (latest == nil || n.at.After(latest.at)) {
			latest = n
		}
	}
	return latest
}

// A newer Stop all can cover a phone whose task ended in an earlier Stop.
func (g *Gateway) stopNoticeLocked(s *Session, d *device, st stopStatus, stop *stopNote) string {
	task := g.stoppedTaskLocked(s, d.id)
	var message string
	if task != nil {
		message = fmt.Sprintf("The user stopped “%s” on %s in Pinky %s, and the phone was released. ",
			task.tasks[d.id], d.name(), ago(task.at))
	}
	if st == stopRefused {
		if task == nil {
			message = fmt.Sprintf("The user pressed Stop all %s. ", ago(stop.at))
		}
		return message + fmt.Sprintf("The user did not approve reconnecting to %s. End the task. "+
			"If the user asks you to resume, call phone_connect at or after %s.", d.name(),
			windowEnd(time.Now(), stop.on(d.id).refused))
	}
	if task == nil {
		return ""
	}
	return message + "If that was your task, carry it on only if the user has asked you to since then, with phone_connect. " +
		"Pinky asks the user to allow it first."
}

// strayStopNoticesLocked lists the stopped tasks on phones the MCP session no longer holds.
func (g *Gateway) strayStopNoticesLocked(s *Session) string {
	var out []string
	for _, x := range g.sortedDevicesLocked() {
		if s.leases[x.id] != nil {
			continue
		}
		st, stop := g.stopStateLocked(s, x.id)
		if msg := g.stopNoticeLocked(s, x, st, stop); msg != "" {
			out = append(out, msg)
		}
	}
	return strings.Join(out, " ")
}

// Never infer a different phone for a late call, even if the stopped
// phone has been removed and there is no device name to display.
func (g *Gateway) ambiguousStopLocked(s *Session, candidates []*device) *Result {
	if len(s.leases) == 0 && len(candidates) == 0 {
		return nil
	}
	for _, n := range g.stops {
		if !n.heldBy(s) {
			continue
		}
		for dev := range n.tasks {
			if s.leases[dev] == nil && n.bars(dev) {
				g.markSharedLocked(s)
				return withNote(g.sharedResultLocked(s), g.strayStopNoticesLocked(s))
			}
		}
	}
	return nil
}

// With no lease, report a removed phone's Stop only briefly.
func (g *Gateway) stopLeftLocked(s *Session) bool {
	now := time.Now()
	for _, n := range g.stops {
		if !n.countsFor(s) || now.Sub(n.at) >= stopHold {
			continue
		}
		for dev := range n.tasks {
			if g.devices[dev] == nil && n.bars(dev) {
				return true
			}
		}
	}
	return false
}

func (g *Gateway) stoppedResultLocked(s *Session, d *device, st stopStatus, stop *stopNote) *Result {
	if g.removedLocked(s) {
		return statusResult(StatusStopped, "The user stopped the task on %s and its lease is gone. End the task.", d.name())
	}
	if msg := g.stopNoticeLocked(s, d, st, stop); msg != "" {
		return statusResult(StatusStopped, "%s", msg)
	}
	if st == stopAsk {
		return statusResult(StatusStopped, "The user pressed Stop all in Pinky. End the task. "+
			"If the user asks you to use %s again, call phone_connect: Pinky asks the user to allow it first.", d.name())
	}
	return nil
}

// stoppedNow is for calls interrupted by Stop.
const stoppedNow = "The user stopped this task in Pinky, and the phone was released. " +
	"Carry it on only if the user asks you to, with phone_connect; Pinky asks the user to allow it first."

func ago(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d/time.Hour))
	default:
		return fmt.Sprintf("%d days ago", int(d/(24*time.Hour)))
	}
}

// An answer covers this Stop and earlier ones only: a newer Stop has a card
// of its own. Decide and timeout wake waiters before recording the answer. A
// waiter may need it immediately, or there may be no waiter, so both paths
// record it.
func (g *Gateway) answerStopsLocked(s *Session, device string, at time.Time, allowed bool, until time.Time, card string) {
	for _, n := range g.stops {
		if !n.sharedWith(s) || !n.bars(device) || n.at.After(at) {
			continue
		}
		switch p := n.edit(device); {
		case allowed:
			p.allowed = true
		case until.After(p.refused):
			p.refused, p.card = until, card
		}
	}
}

type afterStopAsk struct {
	session *Session
	device  string
	at      time.Time // the Stop the card is about
	until   time.Time // the exact minute shown on the card
}

func (g *Gateway) approvalTimedOut(info approval.Info) {
	if info.Kind == approval.KindAfterStop {
		g.afterStopDecided(info, approval.Deny)
	}
}

func (g *Gateway) afterStopDecided(info approval.Info, d approval.Decision) {
	ask, ok := info.Data.(afterStopAsk)
	if !ok {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.answerStopsLocked(ask.session, ask.device, ask.at, d.Allows(), ask.until, info.ID)
}

// The binding names the Stop and the card refused before, so that asking
// again after a refusal opens a new card.
func (s *Session) afterStopBinding(device string, at time.Time, refused string) approval.Binding {
	o := s.owner()
	id := o.id
	if o.agent.Resume {
		id = "agent:" + o.agent.Name
	}
	return approval.Binding{Session: id, Device: device, Tool: "phone_connect",
		Args: "after stop " + at.Format(time.RFC3339Nano) + " " + refused}
}

// A retry with the refused card's approval ID can still collect the user's note.
func (s *Session) refusedAfterStop(id string, d *device, card string, fallback *Result) *Result {
	if id != "" && id == card {
		if info, _ := s.g.approvals.Get(id); info.Decision == approval.Deny {
			return &Result{Status: StatusDenied, Rule: afterStopRule, Note: info.Note,
				Message: fmt.Sprintf(afterStopDenied, s.agent.Name, d.name())}
		}
	}
	return fallback
}

// Call approveAfterStop without g.mu. On nil, Connect rechecks access.
func (s *Session) approveAfterStop(ctx context.Context, c Call, d *device, title string) *Result {
	g := s.g
	g.mu.Lock()
	st, stop := g.stopStateLocked(s, d.id)
	if st != stopAsk {
		g.mu.Unlock()
		return nil // answered or run out meanwhile: Connect looks again
	}
	at, name := stop.at, d.name()
	when, stopped := at, ""
	if task := g.stoppedTaskLocked(s, d.id); task != nil {
		when, stopped = task.at, task.tasks[d.id]
	}
	// OpenOnce finds the same card even if the caller lost its approval ID.
	b := s.afterStopBinding(d.id, at, stop.on(d.id).card)
	g.mu.Unlock()
	now := time.Now()
	stamp := windowEnd(now, when)
	var detail string
	switch {
	case stopped == "":
		detail = fmt.Sprintf("You pressed Stop all at %s. %s now wants to connect for “%s”.", stamp, s.agent.Name, title)
	case stopped == title:
		detail = fmt.Sprintf("You stopped “%s” at %s. %s wants to continue it.", title, stamp, s.agent.Name)
	default:
		detail = fmt.Sprintf("You stopped “%s” at %s. %s now wants to connect for “%s”.", stopped, stamp, s.agent.Name, title)
	}
	// Round up once so the displayed minute and the actual retry time agree.
	until := now.Add(max(stopHold, g.newAgentTimeout()))
	if minute := until.Truncate(time.Minute); minute.Before(until) {
		until = minute.Add(time.Minute)
	}
	detail += fmt.Sprintf("\nAllowing restores %s’s access to this phone, including in other conversations. "+
		"If you deny, %s cannot ask again until %s.", s.agent.Name, s.agent.Name, windowEnd(now, until))
	info := g.approvals.OpenOnce(approval.Request{
		Kind: approval.KindAfterStop, Binding: b, Rule: afterStopRule, Agent: s.agent.Name, DeviceName: name,
		Title:   fmt.Sprintf("Let %s use %s again?", s.agent.Name, name),
		Detail:  detail,
		Timeout: g.newAgentTimeout(),
		Data:    afterStopAsk{session: s, device: d.id, at: at, until: until},
	})
	id := info.ID
	out, err := g.waitApproval(ctx, nil, id, info, c.Progress)
	if errors.Is(err, errTaken) {
		// Another caller took the answer. Check the saved decision, then the Stop.
		if done, gerr := g.approvals.Get(id); !errors.Is(gerr, approval.ErrUnknown) && done.State != approval.Open {
			out = approval.Outcome{State: done.State, Decision: done.Decision, Note: done.Note, TimedOut: done.TimedOut, Reason: done.Reason}
		} else {
			g.mu.Lock()
			st, _ := g.stopStateLocked(s, d.id)
			g.mu.Unlock()
			if st == stopNone {
				return nil
			}
			return &Result{Status: StatusDenied, Rule: afterStopRule, Message: fmt.Sprintf(afterStopDenied, s.agent.Name, name)}
		}
	} else if err != nil {
		// The card belongs to the Stop. Other conversations may still be waiting,
		// including callers that already received approval_pending.
		return errResult(ErrInternal, "The call was cancelled.")
	}
	switch {
	case out.State == approval.Open:
		left := max(time.Until(info.Deadline), 0)
		return &Result{Status: StatusPending, ApprovalID: id, Rule: afterStopRule,
			Message: fmt.Sprintf("The user stopped %s's task on %s, so connecting to it again needs the user's yes in Pinky, within %s. "+
				"Repeat phone_connect with approval_id %q: it returns as soon as the user answers. "+
				"If you must end your turn instead, ask the user to tell you once it is allowed, then call phone_connect again; once allowed, it connects without asking.",
				s.agent.Name, name, approval.Human(left), id)}
	case out.State == approval.Used:
		g.afterStopDecided(info, out.Decision)
		if out.Decision.Allows() {
			return nil
		}
	}
	return &Result{Status: StatusDenied, Rule: afterStopRule, Note: denyNote(out), Message: fmt.Sprintf(afterStopDenied, s.agent.Name, name)}
}

const afterStopDenied = "The user did not let %s use %s again after stopping its task. End the task, and do not connect to it again unless the user asks you to."
