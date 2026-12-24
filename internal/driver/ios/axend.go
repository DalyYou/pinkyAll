package ios

import (
	"context"
	"fmt"
	"time"

	goios "github.com/danielpaulus/go-ios/ios"

	"github.com/DIYgod/pinky/internal/driver"
)

// Ending a stuck accessibility daemon (GitHub issue #381, 2026-12-23).
// Once reads find axauditd stuck (axstuck.go), Pinky ends it through DVT's
// process control, once for the run of silent reads, before it tells the
// person to restart the phone; launchd starts a new one for the next
// client. On the reporter's iPhone the same kill worked for sessions left
// on the phone (axorphan.go), but whether it brings a daemon in this state
// back is not known: it has not been tried on a phone.
//
// The attempt belongs to the run (axStuck.end), so every connection of the
// phone and every read that waits shares it, and only a read the daemon
// answered lets a later run have another. The cleanup of a session left on
// the phone takes the same turn (claimOrphan): together they end axauditd
// at most once in a run. The read that began the attempt waits for it, as
// do the reads that find the daemon stuck meanwhile, and then asks the
// phone again (observeWithStats), or says to read again (axEndedError)
// when too little of its time is left.
const (
	// stuckEndWait bounds an attempt: the process list, the lock state, the
	// kill and the look afterwards.
	stuckEndWait = 15 * time.Second
	// stuckAgainWait is what a read must have left to ask the phone again
	// after an attempt: remoteAXService's first answer (raxAnswerWait), the
	// inspector's handshake and its first request, 5 s each.
	stuckAgainWait = 15 * time.Second
	// stuckEndedRetry is when to read again after a read that did not.
	stuckEndedRetry = 3 * time.Second
)

// daemonEnd is an attempt to end axauditd during a run of silent reads.
// Its fields are set under the run's mu before done closes.
type daemonEnd struct {
	done  chan struct{}
	sent  bool      // the kill was sent, whatever came of it
	ended bool      // axauditd is gone
	again bool      // nothing was sent, and a later read may try
	at    time.Time // when the attempt was over
}

// claimEnd returns the attempt a read that began at began waits for: a new
// one, which is the caller's to make (mine), the one under way, or one that
// ended axauditd after the read began. It returns nil when the run had its
// attempt, or an answer ended the run.
func (s *axStuck) claimEnd(began time.Time) (e *daemonEnd, mine bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.reads == 0:
		return nil, false
	case s.end == nil:
		s.end, s.after = &daemonEnd{done: make(chan struct{})}, 0
		return s.end, true
	case s.end.at.IsZero(), s.end.ended && began.Before(s.end.at):
		return s.end, false
	}
	return nil, false
}

// claimOrphan is claimEnd for the cleanup of a session left on the phone
// (endOrphan). ok is false while one is under way, and when the run had its
// attempt and reads went on finding the daemon silent within stuckGap.
// Without a run that goes on, there is nothing to claim: e is nil.
func (s *axStuck) claimOrphan(now time.Time) (e *daemonEnd, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.end != nil && s.end.at.IsZero():
		return nil, false
	case s.reads == 0, now.Sub(s.last) > stuckGap:
		return nil, true
	case s.end != nil && s.end.sent:
		return nil, false
	}
	s.end, s.after = &daemonEnd{done: make(chan struct{})}, 0
	return s.end, true
}

// finish ends the attempt e with what came of it. again gives the run its
// attempt back: nothing was sent, and a later read may try.
func (s *axStuck) finish(e *daemonEnd, sent, ended, again bool, at time.Time) {
	s.mu.Lock()
	e.sent, e.ended, e.again, e.at = sent, ended, again && !sent, at
	if e.again && s.end == e {
		s.end = nil
	}
	s.mu.Unlock()
	close(e.done)
}

// holds reports whether e is still the run's attempt: no read was answered
// since it was claimed.
func (s *axStuck) holds(e *daemonEnd) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.end == e
}

// endedSince returns the attempt that ended axauditd after a read that
// began at began, and how long the run had lasted. Such a read asked the
// axauditd that is gone, or its connection broke with it: it tells nothing
// of the new one.
func (s *axStuck) endedSince(began time.Time) (*daemonEnd, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.end == nil || !s.end.ended || !began.Before(s.end.at) {
		return nil, 0
	}
	return s.end, s.last.Sub(s.first)
}

// endStuck makes the attempt e. It runs apart from the read that claimed
// it, whose caller may give up.
func (d *Device) endStuck(e *daemonEnd, lasted time.Duration, reads int) {
	ctx, cancel := context.WithTimeout(context.Background(), stuckEndWait)
	defer cancel()
	sent, ended, again := d.endSilentDaemon(ctx, e, lasted, reads)
	at := time.Now()
	if ended {
		d.askAfresh(at)
	}
	d.stuck.finish(e, sent, ended, again, at)
}

// endSilentDaemon ends the phone's axauditd when a fresh process list shows
// exactly one, the phone is still unlocked, and no read was answered
// meanwhile.
func (d *Device) endSilentDaemon(ctx context.Context, e *daemonEnd, lasted time.Duration, reads int) (sent, ended, again bool) {
	log := logTo(d.log)
	attrs := []any{"device", d.info.ID, "for", lasted.Round(time.Second), "reads", reads}
	var entry goios.DeviceEntry
	if l := d.cur(); l != nil {
		entry = l.entry
	}
	pid, err := axauditdPID(ctx, entry, axProcesses)
	if err != nil {
		log.Warn("iphone: did not end the stuck axauditd: its pid is unknown", append(attrs, "err", err)...)
		return false, false, false
	}
	attrs = append(attrs, "axauditd", pid)
	if locked, err := d.Locked(ctx); err != nil || locked {
		log.Info("iphone: did not end the stuck axauditd: the phone is locked, or did not say", append(attrs, "locked", locked, "err", err)...)
		return false, false, true
	}
	if !d.stuck.holds(e) {
		log.Info("iphone: did not end axauditd: it answered a read meanwhile", attrs...)
		return false, false, true
	}
	log.Warn("iphone: axauditd is stuck; ending it once so that iOS starts a new one", attrs...)
	runs, unchecked, err := endAXAuditd(ctx, entry, pid)
	switch {
	case err != nil:
		log.Warn("iphone: could not end the stuck axauditd", append(attrs, "err", err)...)
		return true, false, false
	case runs:
		log.Warn("iphone: the stuck axauditd still runs after Pinky ended it", attrs...)
		return true, false, false
	case unchecked != nil:
		attrs = append(attrs, "unchecked", unchecked)
	}
	log.Info("iphone: ended the stuck axauditd; reads ask the phone again", attrs...)
	return true, true, false
}

// askAfresh has the next read ask the axauditd that iOS starts after the
// one Pinky ended by at: remoteAXService without waiting out
// raxRecheckFailures, and the inspector on a session of its own. A
// remoteAXService session of the old one is dropped as every session whose
// connection ended is (raxHeld).
func (d *Device) askAfresh(at time.Time) {
	d.axMu.Lock()
	if !d.raxFailedAt.After(at) {
		d.raxErr, d.raxFailedAt = nil, time.Time{}
	}
	var old *axSession
	if d.ax != nil && d.ax.since.Before(at) {
		old, d.ax = d.ax, nil
	}
	d.axMu.Unlock()
	if old != nil {
		go old.Close() // it says goodbye first, to a daemon that is gone
	}
}

// axEndedError is the error of a read that found the daemon stuck, once
// Pinky ended it, when the read has not asked the new one. Like
// axStuckError it wraps nothing.
type axEndedError struct {
	For    time.Duration // how long reads found the daemon silent
	Cause  error         // what the read failed with
	Device string        // "iPhone" or "iPad" (deviceWord); empty: iPhone
}

func (e *axEndedError) Error() string {
	return fmt.Sprintf("the %s's accessibility service (axauditd) answered no screen read for %s, so Pinky just restarted "+
		"that service (not the %[1]s). This read did not ask the new one: read the screen again in about %[3]d seconds. "+
		"If the service still does not answer, that read says what to do. (last error: %[4]v)",
		orIPhone(e.Device), e.For.Round(time.Second), int(stuckEndedRetry/time.Second), e.Cause)
}

// RetryAfter implements driver.RetryAfterError. The next read asks the
// phone (axStuck.paced), so it is short.
func (e *axEndedError) RetryAfter() time.Duration { return stuckEndedRetry }

var _ driver.RetryAfterError = (*axEndedError)(nil)
