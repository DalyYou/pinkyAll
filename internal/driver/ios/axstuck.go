package ios

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
)

// A stuck accessibility daemon (GitHub issue #248, 2026-11-27). An iPhone
// 18 Pro on iOS 27.2, used over Wi-Fi, answered none of over 280 screen
// reads in more than two hours: remoteAXService's handshake got no answer
// within 5 s, and the inspector walk that stands in for it timed out on
// its first focus request. Screenshots, OCR, the live picture, taps and app
// launches went on working; restarting Pinky and a new tunnel did not help.
// Both services are axauditd's. It was seen once before, after iPhone
// Mirroring: eight minutes of the same, until restarting the iPhone
// brought it back (docs/notes/ios.md).
//
// Once reads find the daemon stuck, Pinky ends axauditd, once for the run
// of silent reads, and asks the phone again (axend.go, GitHub issue #381;
// not yet tried on a phone in this state). It never presses the power key
// or restarts the phone. When reads stay silent it tells: the agent, in
// the error of each read while it lasts, to hand the phone to the person
// to restart it (axStuckError); the person, in the checkup's reading item
// (checkReading). A read finds the daemon silent when
//
//   - remoteAXService did not answer (errRAXTimeout), and the inspector did
//     not either: its session's handshake, its walk's first requests, or
//     the ping of a read without the walk (inspectorSilent);
//   - lockdown answered, and the phone is not locked: a locked phone's
//     daemon may rest (an iPhone 14 Pro on 2026-11-17), and a phone that
//     dropped answers nothing;
//
// and stuck once stuckReads such reads in a row span stuckFor, no two more
// than stuckGap apart, while the phone gives pictures (pictureFresh): a
// screenshot or a video frame within stuckPictureFresh, else a screenshot
// taken to see, at most every stuckShotEvery. Each read that says so needs
// that picture again. Any read the daemon answers, remoteAXService's or
// the inspector's, clears it.
//
// The thresholds: remoteAXService alone has paused for over a minute while
// the inspector answered (2026-11-19: no such read counts), and a phone on
// Wi-Fi drops for seconds (lockdown then fails too); the daemon stuck
// stayed so for eight minutes and for over two hours. Three reads over two
// minutes keep one or two slow reads from counting, and tell the agent
// within a few reads more; remoteAXService is dialed again every
// raxRecheckFailures (30 s), so such a run has tried it again several
// times.
const (
	stuckReads = 3
	stuckFor   = 2 * time.Minute
	stuckGap   = 5 * time.Minute

	// stuckWarnReads silent reads in a row, before the run is long enough
	// to call the daemon stuck, tell the agent it may pass (axSilentError).
	stuckWarnReads = 2

	// stuckPictureFresh is how recent a picture of the phone's says that
	// it still gives them; stuckShotEvery spaces the screenshots taken to
	// see, when nothing else took one, and stuckShotWait bounds each.
	stuckPictureFresh = time.Minute
	stuckShotEvery    = 30 * time.Second
	stuckShotWait     = 5 * time.Second

	// stuckRetry spaces the reads that ask the inspector once stuckWarnReads
	// reads in a row found the daemon silent (GitHub issue #273, an iPad
	// mini on iPadOS 27.3: 32 reads in a row over 3m15s, some 3 s apart,
	// each waiting about 5 s for the inspector). A read sooner asks it
	// nothing and says so at once (axStuck.paced). remoteAXService is still
	// dialed again every raxRecheckFailures, so an answer ends the run as
	// before.
	stuckRetry = 15 * time.Second
)

// axStuck follows the reads that find the daemon silent.
type axStuck struct {
	mu     sync.Mutex
	reads  int       // such reads in a row
	first  time.Time // when the first of them ended
	last   time.Time // when the last did
	cause  error     // what the last failed with
	since  time.Time // when the run was found to be a stuck daemon; zero: not
	shotAt time.Time // when a read last took a screenshot to see

	// end is Pinky's attempt to end axauditd in this run (axend.go), nil
	// before it. Only an answered read clears one that sent the kill: not a
	// new connection, nor a gap that begins the count again. after counts
	// the silent reads since it ended axauditd.
	end   *daemonEnd
	after int
}

// stuckRuns holds each phone's axStuck by UDID while Pinky runs. A new
// connection of a phone talks to the same daemon (GitHub issue #340: an
// iPhone 17 Pro Max on iOS 27.2.1 stayed silent for over 25 minutes, and
// each of its connections began the count anew, none lasting stuckFor),
// so it goes on with the reads of the one before. Whether they found the
// daemon stuck it forgets: the person may have restarted the iPhone, and
// the next read that finds it silent finds it stuck again. That Pinky ended
// axauditd it keeps, so that a phone that connects again and again gets no
// second kill; an attempt that sent none (the old connection may have
// broken under it) it forgets.
var stuckRuns sync.Map

// stuckRunOf is the axStuck of the phone with UDID id, for a new
// connection of it.
func stuckRunOf(id string) *axStuck {
	v, _ := stuckRuns.LoadOrStore(id, new(axStuck))
	s := v.(*axStuck)
	s.mu.Lock()
	s.since = time.Time{}
	if s.end != nil && !s.end.at.IsZero() && !s.end.sent {
		s.end = nil
	}
	s.mu.Unlock()
	return s
}

// stuckOver is a run that an answer ended.
type stuckOver struct {
	was     bool          // it was found stuck
	lasted  time.Duration // how long reads found the daemon silent
	endedAt time.Time     // when Pinky ended axauditd in it; zero: it did not
	mended  bool          // no read was silent since then
}

// answered ends a run: the daemon answered a read.
func (s *axStuck) answered() stuckOver {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reads == 0 {
		return stuckOver{}
	}
	o := stuckOver{was: !s.since.IsZero(), lasted: s.last.Sub(s.first)}
	if s.end != nil && s.end.ended {
		o.endedAt, o.mended = s.end.at, s.after == 0
	}
	s.reads, s.first, s.last, s.cause, s.since = 0, time.Time{}, time.Time{}, nil, time.Time{}
	s.end, s.after = nil, 0
	return o
}

// silent counts a read that found the daemon silent, ending at now with
// err. due says the run is long enough to call the daemon stuck, or was
// found so; reads is how many reads it holds, and lasted how long it has
// run.
func (s *axStuck) silent(now time.Time, err error) (due bool, reads int, lasted time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reads == 0 || (s.since.IsZero() && now.Sub(s.last) > stuckGap) {
		s.reads, s.first, s.since = 0, now, time.Time{}
	}
	s.reads++
	s.last, s.cause = now, err
	if s.end != nil && s.end.ended {
		s.after++
	}
	lasted = now.Sub(s.first)
	return !s.since.IsZero() || (s.reads >= stuckReads && lasted >= stuckFor), s.reads, lasted
}

// found marks the run as a stuck daemon; newly says it was not before, and
// reads is how many reads found it silent. ok is false when a read the
// daemon answered ended the run meanwhile: then nothing is marked.
func (s *axStuck) found(now time.Time) (newly bool, reads int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reads == 0 {
		return false, 0, false
	}
	if s.since.IsZero() {
		s.since, newly = now, true
	}
	return newly, s.reads, true
}

// stuckPace is what a read that does not ask the phone says (paced).
type stuckPace struct {
	wait   time.Duration // until a read asks the phone again
	reads  int
	lasted time.Duration
	stuck  bool // the run was found to be a stuck daemon
	ended  bool // Pinky ended axauditd in it, which did not help
	cause  error
}

// paced reports whether a read at now should not ask the inspector: the
// run holds stuckWarnReads silent reads or more, and the last of them
// ended less than stuckRetry ago. Such a read does not count. Once Pinky
// ended axauditd, the first read asks the new one at once.
func (s *axStuck) paced(now time.Time) (stuckPace, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reads < stuckWarnReads || now.Sub(s.last) >= stuckRetry || now.Before(s.last) ||
		s.end != nil && s.end.ended && s.after == 0 {
		return stuckPace{}, false
	}
	return stuckPace{wait: stuckRetry - now.Sub(s.last), reads: s.reads, lasted: s.last.Sub(s.first),
		stuck: !s.since.IsZero(), ended: s.end != nil && s.end.ended, cause: s.cause}, true
}

// pacedError is the error of a read that did not ask the phone (paced).
func (d *Device) pacedError(p stuckPace) error {
	dev := deviceWord(d.info.Model)
	if p.stuck {
		return &axStuckError{For: p.lasted, Cause: p.cause, Device: dev, Wait: p.wait, Ended: p.ended}
	}
	return &axSilentError{Reads: p.reads, For: p.lasted, Cause: p.cause, Device: dev, Wait: p.wait}
}

// mayShoot claims the next screenshot taken to see, at most one every
// stuckShotEvery.
func (s *axStuck) mayShoot(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.shotAt) < stuckShotEvery {
		return false
	}
	s.shotAt = now
	return true
}

// stuckView is what reads found, for the checkup.
type stuckView struct {
	stuck  bool
	ended  bool // Pinky ended axauditd in the run, which did not help
	reads  int
	lasted time.Duration
	cause  error
}

func (s *axStuck) view() stuckView {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.since.IsZero() {
		return stuckView{}
	}
	return stuckView{stuck: true, ended: s.end != nil && s.end.ended, reads: s.reads, lasted: s.last.Sub(s.first), cause: s.cause}
}

// daemonAnswered clears what reads found: one was answered.
func (d *Device) daemonAnswered() {
	o := d.stuck.answered()
	attrs := []any{"device", d.info.ID, "after", o.lasted.Round(time.Second)}
	if !o.endedAt.IsZero() {
		attrs = append(attrs, "axauditd_ended_ago", time.Since(o.endedAt).Round(time.Second))
	}
	switch {
	case o.mended:
		logTo(d.log).Info("iphone: the accessibility service answers again: ending axauditd brought it back", attrs...)
	case o.was || !o.endedAt.IsZero():
		logTo(d.log).Info("iphone: the accessibility service answers again", attrs...)
	}
}

// followStuck follows a read that remoteAXService failed and the inspector
// stood in for, which ended with err; lockdownOK says lockdown answered,
// unlocked. It returns err, or while the daemon is stuck the error that
// tells the agent. The first read that finds it stuck has Pinky end
// axauditd and waits for that; axEndedError then says that the phone can be
// asked again (axend.go).
func (d *Device) followStuck(ctx context.Context, st ObserveStats, err error, lockdownOK bool) error {
	if ctx.Err() != nil {
		return err
	}
	if err == nil || st.heard {
		d.daemonAnswered()
		return err
	}
	if !lockdownOK || !errors.Is(st.RAXError, errRAXTimeout) || !inspectorSilent(st.WalkError) {
		return err // something else failed: it neither counts nor clears
	}
	if e, lasted := d.stuck.endedSince(st.began); e != nil {
		d.askAfresh(e.at)
		return &axEndedError{For: lasted, Cause: err, Device: deviceWord(d.info.Model)}
	}
	due, silent, lasted := d.stuck.silent(time.Now(), err)
	// A recorder can ask again as soon as an action finishes. Without
	// the wait, its walk counts as the second silent read and moves the
	// next probe past the agent's retry.
	if silent == 1 && errors.Is(st.WalkError, errAXWalk) {
		return d.retryDial(st.RAXError, err)
	}
	if !due && silent >= stuckWarnReads {
		return &axSilentError{Reads: silent, For: lasted, Cause: err, Device: deviceWord(d.info.Model)}
	}
	if !due || !d.pictureFresh(ctx) {
		return err
	}
	if e, mine := d.stuck.claimEnd(st.began); e != nil {
		if mine {
			go d.endStuck(e, lasted, silent)
		}
		select {
		case <-e.done:
		case <-ctx.Done():
			return err
		}
		if e.ended {
			// The attempt may have been another connection's of the phone.
			d.askAfresh(e.at)
			return &axEndedError{For: lasted, Cause: err, Device: deviceWord(d.info.Model)}
		}
		if e.again {
			return err // the phone is locked by now, say: no reason to have it restarted
		}
	}
	newly, reads, ok := d.stuck.found(time.Now())
	if !ok {
		return err
	}
	ended := d.stuck.view().ended
	if newly {
		logTo(d.log).Warn("iphone: the accessibility service stopped answering; only restarting the phone brings it back",
			"device", d.info.ID, "for", lasted.Round(time.Second), "reads", reads, "axauditd_ended", ended, "err", err)
	}
	return &axStuckError{For: lasted, Cause: err, Device: deviceWord(d.info.Model), Ended: ended}
}

// inspectorSilent reports whether the inspector's error says the daemon
// did not answer: its session's handshake or a ping, or a walk's first
// requests. A walk whose first element had no handle got an answer.
func inspectorSilent(err error) bool {
	return errors.Is(err, errAXDaemon) || (errors.Is(err, errAXWalk) && !errors.Is(err, errAXNoHandle))
}

// pictureFresh reports whether the phone gave a picture lately: a
// screenshot or a frame of the live video, else one it gives now. That
// picture is not looked at, kept or passed on: it only shows that the
// phone is there and its accessibility is not.
func (d *Device) pictureFresh(ctx context.Context) bool {
	now := time.Now()
	last := unixTime(d.lastShot.Load())
	d.mu.Lock()
	if d.m != nil {
		if f := unixTime(d.m.lastFrame.Load()); f.After(last) {
			last = f
		}
	}
	d.mu.Unlock()
	if now.Sub(last) < stuckPictureFresh {
		return true
	}
	if !d.stuck.mayShoot(now) {
		return false
	}
	c, cancel := context.WithTimeout(ctx, stuckShotWait)
	defer cancel()
	_, err := d.ScreenshotPNG(c)
	return err == nil
}

// axStuckError is a read's error while the daemon is stuck: what the agent
// reads (the gateway passes it on), with the read's own error last. It
// wraps nothing, so that the gateway puts no words of its own for a
// deadline or a dropped phone in place of these.
type axStuckError struct {
	For    time.Duration // how long reads have found the daemon silent
	Cause  error         // what the read failed with
	Device string        // "iPhone" or "iPad" (deviceWord); empty: iPhone
	Wait   time.Duration // the read did not ask the phone (paced): until one does
	Ended  bool          // Pinky ended the daemon, and the new one does not answer either
}

func (e *axStuckError) Error() string {
	dev := orIPhone(e.Device)
	tried := ""
	if e.Ended {
		tried = "Pinky already restarted that service, which did not help. "
	}
	return fmt.Sprintf("the %[1]s's accessibility service (axauditd) has stopped answering: screen reads have failed for %[2]s, "+
		"while screenshots and taps still work. %[5]sRestarting Pinky or reconnecting the %[1]s does not bring it back; "+
		"only restarting the %[1]s does. Do not try to restart the %[1]s yourself: call phone_handoff and ask the person "+
		"to restart it, then read the screen again.%[3]s (last error: %[4]v)", dev, e.For.Round(time.Second), pacedWords(e.Wait), e.Cause, tried)
}

// axSilentError is a read's error once stuckWarnReads reads in a row found
// the daemon silent, before it is found stuck (GitHub issue #273: an iPhone
// 17 on iOS 27.3 answered none of 24 reads over 84 s in a long list of a
// third-party app, each read taking 3 to 11 s, and the agent read again at
// once each time with nothing to tell it what went on). It says that the
// service may come back, and to read less often meanwhile. Like
// axStuckError it wraps nothing: the gateway would put its own words for
// a deadline in place of these.
type axSilentError struct {
	Reads  int           // reads in a row that found the daemon silent
	For    time.Duration // since the first of them
	Cause  error         // what the read failed with
	Device string        // "iPhone" or "iPad" (deviceWord); empty: iPhone
	Wait   time.Duration // the read did not ask the phone (paced): until one does
}

func (e *axSilentError) Error() string {
	return fmt.Sprintf("the %s's accessibility service did not answer the last %d screen reads (over %s), "+
		"by either of the two ways Pinky reads the screen. It often answers again within a minute or two. "+
		"Wait about %d seconds before the next read rather than reading again at once: each read waits several seconds "+
		"for the service. If it does not answer for over two minutes, the read says what to do.%s (last error: %v)",
		orIPhone(e.Device), e.Reads, e.For.Round(time.Second), int(stuckRetry/time.Second), pacedWords(e.Wait), e.Cause)
}

// RetryAfter implements driver.RetryAfterError: until the next read that
// asks the phone. A read that asked it and found the daemon silent (Wait
// 0) starts the wait anew.
func (e *axStuckError) RetryAfter() time.Duration { return pacedRetry(e.Wait) }

// RetryAfter implements driver.RetryAfterError, as for axStuckError.
func (e *axSilentError) RetryAfter() time.Duration { return pacedRetry(e.Wait) }

func pacedRetry(wait time.Duration) time.Duration {
	if wait > 0 {
		return wait
	}
	return stuckRetry
}

var (
	_ driver.RetryAfterError = (*axStuckError)(nil)
	_ driver.RetryAfterError = (*axSilentError)(nil)
)

func orIPhone(dev string) string {
	if dev == "" {
		return "iPhone"
	}
	return dev
}

// pacedWords says that a read did not ask the phone (paced); nothing for a
// read that did.
func pacedWords(wait time.Duration) string {
	if wait <= 0 {
		return ""
	}
	return fmt.Sprintf(" Pinky did not ask the phone again for this read: while the service does not answer, it asks at most "+
		"every %d seconds, next in %d seconds.", int(stuckRetry/time.Second), int((wait+time.Second-1)/time.Second))
}

// checkReading says whether screen reads found the accessibility daemon
// stuck. It asks the phone nothing: the reads found it, Pinky ended the
// daemon once by then (axend.go), and what is left is to say to restart the
// phone.
func (d *Device) checkReading(context.Context) driver.Check {
	c := driver.Check{ID: driver.CheckReading}
	v := d.stuck.view()
	if !v.stuck {
		c.Status, c.Detail = driver.CheckPass, "no screen read found the accessibility service (axauditd) stuck"
		return c
	}
	c.Status, c.Fix = driver.CheckFail, driver.FixRestartStuck
	dev := deviceWord(d.info.Model)
	tried := ""
	if v.ended {
		tried = "Pinky already restarted that service, which did not help; "
	}
	c.Detail = fmt.Sprintf("the accessibility service (axauditd) answered none of %d screen reads over %s, while the %s gave pictures; "+
		"%sonly restarting the %s brings it back (last error: %v)", v.reads, v.lasted.Round(time.Second), dev, tried, dev, v.cause)
	return c
}
