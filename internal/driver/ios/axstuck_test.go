package ios

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
)

// count is how many reads in a row found the daemon silent.
func (s *axStuck) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reads
}

// stuckRun makes the phone's last two reads ones that found the daemon
// silent, the first three minutes ago and the other a minute ago.
func (p *fallbackPhone) stuckRun() {
	now := time.Now()
	s := p.d.stuck
	s.mu.Lock()
	s.reads, s.first, s.last = 2, now.Add(-3*time.Minute), now.Add(-time.Minute)
	s.mu.Unlock()
}

// stuckFound makes the phone's last four reads, over three minutes, ones
// that found the daemon stuck.
func (p *fallbackPhone) stuckFound() {
	now := time.Now()
	s := p.d.stuck
	s.mu.Lock()
	s.reads, s.first, s.last, s.cause = 4, now.Add(-4*time.Minute), now.Add(-time.Minute), errSilentWalk
	s.since = now.Add(-2 * time.Minute)
	s.mu.Unlock()
}

// retryDue moves the run back by stuckRetry, so that the next read asks
// the phone again rather than being paced.
func (p *fallbackPhone) retryDue() {
	s := p.d.stuck
	s.mu.Lock()
	s.first, s.last = s.first.Add(-stuckRetry), s.last.Add(-stuckRetry)
	s.mu.Unlock()
}

func TestAXStuckRun(t *testing.T) {
	t0 := time.Now()
	errSilent := errors.New("silent")
	var s axStuck
	step := func(at time.Duration, want bool) {
		t.Helper()
		if due, _, _ := s.silent(t0.Add(at), errSilent); due != want {
			t.Fatalf("a silent read at %v: due = %v, want %v", at, due, want)
		}
	}
	step(0, false)
	step(time.Minute, false)
	step(stuckFor-time.Second, false) // three reads, over less than stuckFor
	step(stuckFor, true)
	if newly, reads, ok := s.found(t0.Add(stuckFor)); !newly || reads != 4 || !ok {
		t.Fatalf("found = %v, %d, %v", newly, reads, ok)
	}
	if newly, _, _ := s.found(t0.Add(stuckFor)); newly {
		t.Error("found anew")
	}
	// Once found, no gap ends the run: only an answer does.
	step(stuckFor+2*stuckGap, true)
	if v := s.view(); !v.stuck || v.reads != 5 || v.lasted != stuckFor+2*stuckGap || v.cause != errSilent {
		t.Errorf("view = %+v", v)
	}
	if o := s.answered(); !o.was || o.lasted != stuckFor+2*stuckGap {
		t.Errorf("answered = %+v", o)
	}
	if s.view().stuck || s.count() != 0 {
		t.Error("an answer did not end the run")
	}
	if _, _, ok := s.found(t0); ok {
		t.Error("found a run an answer ended")
	}
	if s.answered().was {
		t.Error("an answer without a run says one was found")
	}
	// Two reads are too few, however far apart; a gap of more than
	// stuckGap before the run is found starts it again.
	step(0, false)
	step(stuckFor, false)
	step(stuckFor+stuckGap+time.Second, false)
	step(2*stuckFor+stuckGap+time.Second, false)
	step(2*stuckFor+stuckGap+2*time.Second, true)

	var m axStuck
	if !m.mayShoot(t0) || m.mayShoot(t0.Add(stuckShotEvery-time.Second)) || !m.mayShoot(t0.Add(stuckShotEvery)) {
		t.Error("the screenshots taken to see are not spaced by stuckShotEvery")
	}
}

// TestStuckDaemonTellsTheAgent (#248): reads that find the daemon silent
// over stuckFor, while the phone gives pictures, fail with words that tell
// the agent to hand the phone over for a restart. The log says so once,
// with the read's own error, and the checkup fails until a read is
// answered.
func TestStuckDaemonTellsTheAgent(t *testing.T) {
	newFakeAXD(t, nil) // no axauditd to end (axend_test.go has that)
	p := newFallbackPhone()
	p.insp.walkErr = errSilentWalk
	p.d.lastShot.Store(time.Now().UnixNano()) // the gateway took a screenshot lately
	p.stuckRun()
	_, _, err := p.read(t)
	var se *axStuckError
	if !errors.As(err, &se) {
		t.Fatalf("read error = %v, want the daemon stuck", err)
	}
	if se.Cause != errSilentWalk || se.For < 3*time.Minute {
		t.Errorf("stuck for %v with %v", se.For, se.Cause)
	}
	msg := err.Error()
	for _, want := range []string{
		"accessibility service (axauditd) has stopped answering",
		"screenshots and taps still work",
		"Restarting Pinky or reconnecting the iPhone does not bring it back",
		"only restarting the iPhone does",
		"Do not try to restart the iPhone yourself",
		"call phone_handoff and ask the person to restart it",
		errSilentWalk.Error(),
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("the agent's words lack %q: %s", want, msg)
		}
	}
	if p.shots.Load() != 0 {
		t.Errorf("%d screenshots, though the gateway's was fresh", p.shots.Load())
	}
	// A new session's handshake that timed out wraps the deadline.
	p.insp.walkErr = fmt.Errorf("%w: %w", errAXDaemon, context.DeadlineExceeded)
	p.retryDue()
	_, _, next := p.read(t)
	if !errors.As(next, &se) || !errors.Is(se.Cause, context.DeadlineExceeded) {
		t.Fatalf("the next read error = %v, want the daemon stuck after a deadline", next)
	}
	// The gateway puts its own words in place of an error that is one of
	// these: a deadline as a slow app, offline as a dropped phone.
	for _, err := range []error{err, next} {
		for _, e := range []error{context.DeadlineExceeded, context.Canceled, driver.ErrOffline, driver.ErrLocked, driver.ErrUnsupported} {
			if errors.Is(err, e) {
				t.Errorf("the error is %v: %v", e, err)
			}
		}
	}
	logs := p.logs.String()
	if n := strings.Count(logs, "the accessibility service stopped answering"); n != 1 {
		t.Errorf("the log says %d times that the daemon stopped: %s", n, logs)
	}
	if !strings.Contains(logs, "stuck_for=") || strings.Contains(logs, "phone_handoff") {
		t.Errorf("the reads' log lines: %s", logs)
	}
	ck := p.d.checkReading(t.Context())
	if ck.ID != driver.CheckReading || ck.Status != driver.CheckFail || ck.Fix != driver.FixRestartStuck ||
		!strings.Contains(ck.Detail, "answered none of 4 screen reads") {
		t.Errorf("checkup = %+v", ck)
	}

	p.insp.walkErr, p.insp.nodes = nil, []axNode{owned(951, "Shopping list, Heading")}
	p.retryDue()
	if s, _, err := p.read(t); err != nil || s.App != notesFront {
		t.Fatalf("read = %+v, %v", s, err)
	}
	if !strings.Contains(p.logs.String(), "the accessibility service answers again") {
		t.Errorf("the log does not say the daemon answers: %s", p.logs.String())
	}
	if ck := p.d.checkReading(t.Context()); ck.Status != driver.CheckPass {
		t.Errorf("checkup after an answer = %+v", ck)
	}
}

// TestStuckNeedsAPicture: without a picture of the phone lately, a read
// takes a screenshot to see, at most every stuckShotEvery, and does not
// read it; a phone that gives none is not found stuck. A frame of the live
// video counts as a picture.
func TestStuckNeedsAPicture(t *testing.T) {
	newFakeAXD(t, nil)
	p := newFallbackPhone()
	p.insp.walkErr = errSilentWalk
	var refuse atomic.Bool
	refuse.Store(true)
	p.d.shotFn = func(context.Context) ([]byte, error) {
		p.shots.Add(1)
		if refuse.Load() {
			return nil, errors.New("screenshot: no answer")
		}
		return testShot(), nil
	}
	p.stuckRun()
	var se *axStuckError
	for range 2 {
		p.retryDue()
		if _, _, err := p.read(t); errors.As(err, &se) || !errors.Is(err, errAXWalk) {
			t.Fatalf("read error = %v, want the walk's", err)
		}
	}
	if p.shots.Load() != 1 {
		t.Errorf("%d screenshots to see, want one within stuckShotEvery", p.shots.Load())
	}
	refuse.Store(false)
	p.d.stuck.mu.Lock()
	p.d.stuck.shotAt = time.Time{}
	p.d.stuck.mu.Unlock()
	p.retryDue()
	if _, _, err := p.read(t); !errors.As(err, &se) {
		t.Fatalf("read error = %v, want the daemon stuck", err)
	}
	if p.shots.Load() != 2 || p.ocrs.Load() != 0 {
		t.Errorf("%d screenshots to see, %d read; want two, none read", p.shots.Load(), p.ocrs.Load())
	}

	p = newFallbackPhone()
	p.insp.walkErr = errSilentWalk
	p.d.m = &media{}
	p.d.m.lastFrame.Store(time.Now().UnixNano())
	p.stuckRun()
	if _, _, err := p.read(t); !errors.As(err, &se) {
		t.Fatalf("read error = %v, want the daemon stuck", err)
	}
	if p.shots.Load() != 0 {
		t.Errorf("%d screenshots, though a video frame came lately", p.shots.Load())
	}
}

// TestStuckCountsOnlyASilentDaemon: a read that failed otherwise neither
// counts nor ends a run: lockdown did not answer (the phone may have
// dropped), the phone is locked (its daemon may rest), or remoteAXService
// or the inspector failed for another reason; nor does a read its caller
// gave up on.
func TestStuckCountsOnlyASilentDaemon(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*fallbackPhone)
	}{
		{"lockdown failed", func(p *fallbackPhone) {
			p.d.lockedFn = func(context.Context) (bool, error) { return false, errors.New("lockdown: connection refused") }
		}},
		{"locked", func(p *fallbackPhone) {
			p.d.lockedFn = func(context.Context) (bool, error) { return true, nil }
		}},
		{"remoteAXService failed otherwise", func(p *fallbackPhone) {
			p.d.raxErr = errors.New("remote accessibility: the session ended")
		}},
		{"the inspector failed otherwise", func(p *fallbackPhone) {
			p.insp.walkErr = errors.New("StartService: InvalidService")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newFallbackPhone()
			p.insp.walkErr = errSilentWalk
			p.d.lastShot.Store(time.Now().UnixNano())
			p.stuckRun()
			c.set(p)
			_, _, err := p.read(t)
			var se *axStuckError
			if errors.As(err, &se) || p.d.stuck.count() != 2 {
				t.Errorf("read error = %v, %d silent reads; want it neither counted nor cleared", err, p.d.stuck.count())
			}
		})
	}
	p := newFallbackPhone()
	p.d.lastShot.Store(time.Now().UnixNano())
	p.stuckRun()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	st := ObserveStats{RAXError: p.d.raxErr, WalkError: errSilentWalk}
	if err := p.d.followStuck(ctx, st, errSilentWalk, true); err != errSilentWalk || p.d.stuck.count() != 2 {
		t.Errorf("a read given up on: %v, %d silent reads", err, p.d.stuck.count())
	}
}

// TestStuckClearsOnAnAnswer: a read the daemon answers ends the run, even
// when it fails: a walk with elements, of an app or not, one whose first
// element had no handle, or the ping of a read without the walk.
func TestStuckClearsOnAnAnswer(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(*fallbackPhone)
	}{
		{"elements", func(p *fallbackPhone) { p.insp.nodes = []axNode{owned(951, "Shopping list, Heading")} }},
		{"elements of no app", func(p *fallbackPhone) { p.insp.nodes = []axNode{owned(953, "Allow, Button")} }},
		{"no handle", func(p *fallbackPhone) { p.insp.walkErr = fmt.Errorf("%w: %w", errAXWalk, errAXNoHandle) }},
		{"a ping", func(p *fallbackPhone) { p.d.noteReadWeb(true, notesApp.ID, time.Now()) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newFallbackPhone()
			p.stuckFound()
			c.set(p)
			_, _, err := p.read(t)
			var se *axStuckError
			if errors.As(err, &se) {
				t.Fatalf("an answered read says the daemon is stuck: %v", err)
			}
			if p.d.stuck.view().stuck || p.d.stuck.count() != 0 {
				t.Error("an answered read did not end the run")
			}
			if !strings.Contains(p.logs.String(), "the accessibility service answers again") {
				t.Errorf("the log: %s", p.logs.String())
			}
		})
	}
}

// TestCheckReading: the checkup item says what reads found, and asks the
// phone nothing.
func TestCheckReading(t *testing.T) {
	p := newFallbackPhone()
	if ck := p.d.checkReading(t.Context()); ck.ID != driver.CheckReading || ck.Status != driver.CheckPass || ck.Fix != "" {
		t.Errorf("checkup of a phone read well = %+v", ck)
	}
	p.stuckRun()
	if ck := p.d.checkReading(t.Context()); ck.Status != driver.CheckPass {
		t.Errorf("checkup of a run not found stuck = %+v", ck)
	}
	p.stuckFound()
	ck := p.d.checkReading(t.Context())
	if ck.ID != driver.CheckReading || ck.Status != driver.CheckFail || ck.Fix != driver.FixRestartStuck {
		t.Errorf("checkup of a stuck daemon = %+v", ck)
	}
	for _, want := range []string{"axauditd", "answered none of 4 screen reads over 3m0s", "only restarting the iPhone", errSilentWalk.Error()} {
		if !strings.Contains(ck.Detail, want) {
			t.Errorf("the detail lacks %q: %s", want, ck.Detail)
		}
	}
	if walks, pings := p.insp.counts(); walks+pings+int(p.shots.Load()) != 0 {
		t.Errorf("the checkup asked the phone: %d walks, %d pings, %d screenshots", walks, pings, p.shots.Load())
	}
}

// TestSilentDaemonWarnsEarly: from the second silent read in a row, before
// the daemon can be found stuck, a read says that the service may come
// back and to read less often (GitHub issue #273), in words the gateway
// passes on as they are; a read the daemon answers ends it.
func TestSilentDaemonWarnsEarly(t *testing.T) {
	p := newFallbackPhone()
	p.insp.walkErr = errSilentWalk
	p.d.lastShot.Store(time.Now().UnixNano())
	if _, _, err := p.read(t); err == nil || !strings.Contains(err.Error(), errSilentWalk.Error()) ||
		strings.Contains(err.Error(), "did not answer the last") {
		t.Fatalf("the first silent read: %v", err)
	}
	_, _, err := p.read(t)
	var se *axSilentError
	if !errors.As(err, &se) || se.Reads != 2 || se.Cause != errSilentWalk {
		t.Fatalf("the second silent read: %v", err)
	}
	var stuck *axStuckError
	if errors.As(err, &stuck) {
		t.Fatalf("found stuck after two reads: %v", err)
	}
	msg := err.Error()
	for _, want := range []string{
		"did not answer the last 2 screen reads",
		"often answers again within a minute or two",
		"Wait about 15 seconds before the next read",
		errSilentWalk.Error(),
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("the agent's words lack %q: %s", want, msg)
		}
	}
	if strings.Contains(msg, "restart") {
		t.Errorf("an early warning speaks of restarting: %s", msg)
	}
	for _, e := range []error{context.DeadlineExceeded, context.Canceled, driver.ErrOffline, driver.ErrLocked, driver.ErrUnsupported} {
		if errors.Is(err, e) {
			t.Errorf("the error is %v: %v", e, err)
		}
	}
	if logs := p.logs.String(); !strings.Contains(logs, "silent_reads=2") || strings.Contains(logs, "Wait about") {
		t.Errorf("the reads' log lines: %s", logs)
	}
	if ck := p.d.checkReading(t.Context()); ck.Status != driver.CheckPass {
		t.Errorf("checkup after two silent reads = %+v", ck)
	}

	p.insp.walkErr, p.insp.nodes = nil, []axNode{owned(951, "Shopping list, Heading")}
	p.retryDue()
	if _, _, err := p.read(t); err != nil || p.d.stuck.count() != 0 {
		t.Fatalf("an answered read: %v, %d silent reads", err, p.d.stuck.count())
	}
}

// TestStuckRunOutlivesTheConnection (GitHub issue #340): an iPhone 17 Pro
// Max on iOS 27.2.1 stayed silent for over 25 minutes, but each
// connection of it (phone_connect again, the cable, the tunnel) began the
// count anew and none lasted the two minutes. A connection of the same
// phone goes on with the reads of the one before; the checkup of a new
// connection says nothing stuck until a read finds it so again (the
// person may have restarted the iPhone meanwhile), and the first that
// does says so at once. Another phone begins with nothing.
func TestStuckRunOutlivesTheConnection(t *testing.T) {
	newFakeAXD(t, nil)
	info := driver.Info{ID: "00008150-0001STUCKAGAIN"}
	p := newFallbackPhone()
	p.d.stuck = newDevice(info, fakeLink(), nil).stuck
	p.stuckFound()

	again := newDevice(info, fakeLink(), nil)
	if ck := again.checkReading(t.Context()); ck.Status != driver.CheckPass {
		t.Errorf("the checkup of a new connection, before any read = %+v", ck)
	}
	q := newFallbackPhone()
	q.d.stuck = again.stuck
	q.insp.walkErr = errSilentWalk
	q.d.lastShot.Store(time.Now().UnixNano())
	_, _, err := q.read(t)
	var se *axStuckError
	if !errors.As(err, &se) || se.For < 4*time.Minute {
		t.Fatalf("the first silent read of a new connection: %v", err)
	}
	if ck := again.checkReading(t.Context()); ck.Status != driver.CheckFail ||
		!strings.Contains(ck.Detail, "answered none of 5 screen reads") {
		t.Errorf("checkup = %+v", ck)
	}

	if n := newDevice(driver.Info{ID: "00008150-0002OTHERPHONE"}, fakeLink(), nil).stuck.count(); n != 0 {
		t.Errorf("another phone begins with %d silent reads", n)
	}
}

// TestSilentDaemonPacesReads (GitHub issue #273, an iPad mini on iPadOS
// 27.3: 32 silent reads in a row over 3m15s, some 3 s apart): once two
// reads in a row found the daemon silent, a read within stuckRetry of the
// last asks the inspector nothing, does not count, and says so at once, in
// the words of the run: the early warning, or the daemon stuck. The first
// read after stuckRetry asks again; an answer then ends the run.
func TestSilentDaemonPacesReads(t *testing.T) {
	p := newFallbackPhone()
	p.insp.walkErr = errSilentWalk
	p.d.lastShot.Store(time.Now().UnixNano())
	for range 2 {
		p.read(t)
	}
	walks, pings := p.insp.counts()
	_, st, err := p.read(t)
	var se *axSilentError
	if !errors.As(err, &se) || se.Wait <= 0 || se.Wait > stuckRetry || se.Reads != 2 {
		t.Fatalf("a read within stuckRetry: %v", err)
	}
	if w, pg := p.insp.counts(); w != walks || pg != pings || p.d.stuck.count() != 2 || st.Source != "paced" {
		t.Errorf("a paced read asked the phone: %d walks, %d pings (before %d, %d), %d silent reads, source %q",
			w, pg, walks, pings, p.d.stuck.count(), st.Source)
	}
	for _, want := range []string{"Pinky did not ask the phone again for this read", "at most every 15 seconds, next in 15 seconds"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the paced read's words lack %q: %s", want, err)
		}
	}
	if logs := p.logs.String(); !strings.Contains(logs, "paced=15s") {
		t.Errorf("the log does not mark the paced read: %s", logs)
	}

	p.retryDue()
	if _, _, err := p.read(t); !errors.As(err, &se) || se.Wait != 0 || se.Reads != 3 {
		t.Fatalf("a read after stuckRetry: %v", err)
	}
	if w, _ := p.insp.counts(); w == walks {
		t.Error("a read after stuckRetry did not ask the phone")
	}

	p.stuckFound()
	p.d.stuck.mu.Lock()
	p.d.stuck.last = time.Now()
	p.d.stuck.mu.Unlock()
	_, _, err = p.read(t)
	var stuck *axStuckError
	if !errors.As(err, &stuck) || stuck.Wait <= 0 || !strings.Contains(err.Error(), "Pinky did not ask the phone again") {
		t.Fatalf("a paced read of a stuck daemon: %v", err)
	}

	p.insp.walkErr, p.insp.nodes = nil, []axNode{owned(951, "Shopping list, Heading")}
	p.retryDue()
	if _, _, err := p.read(t); err != nil || p.d.stuck.count() != 0 {
		t.Fatalf("an answered read: %v, %d silent reads", err, p.d.stuck.count())
	}
}

// TestStuckWordsNameTheIPad (GitHub issue #273): on an iPad the agent's
// words and the checkup name the iPad.
func TestStuckWordsNameTheIPad(t *testing.T) {
	newFakeAXD(t, nil)
	p := newFallbackPhone()
	p.d.info.Model = "iPad14,1"
	p.insp.walkErr = errSilentWalk
	p.d.lastShot.Store(time.Now().UnixNano())
	p.stuckRun()
	_, _, err := p.read(t)
	var se *axStuckError
	if !errors.As(err, &se) {
		t.Fatalf("read error = %v, want the daemon stuck", err)
	}
	ck := p.d.checkReading(t.Context())
	for _, msg := range []string{err.Error(), ck.Detail} {
		if strings.Contains(msg, "iPhone") || !strings.Contains(msg, "restarting the iPad") {
			t.Errorf("words on an iPad: %s", msg)
		}
	}
	for _, want := range []string{"the iPad's accessibility service", "reconnecting the iPad", "Do not try to restart the iPad yourself"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the agent's words lack %q: %s", want, err)
		}
	}
	if w := (&axSilentError{Reads: 2, Cause: errSilentWalk, Device: "iPad"}).Error(); !strings.HasPrefix(w, "the iPad's accessibility service did not answer") {
		t.Errorf("the early warning on an iPad: %s", w)
	}
}

// TestPacedReadsLogOnce (GitHub issue #381): a caller that read again at
// once while reads were paced logged a line every 20 to 40 ms for the 15 s
// of the wait. Only the first paced read after a read that asked the phone
// is logged; the next read that asks counts the ones left out, and the
// paced read after it is logged again.
func TestPacedReadsLogOnce(t *testing.T) {
	p := newFallbackPhone()
	p.insp.walkErr = errSilentWalk
	p.d.lastShot.Store(time.Now().UnixNano())
	for range 2 {
		p.read(t)
	}
	lines := func(src string) int { return strings.Count(p.logs.String(), "source="+src) }
	inspected := lines("inspector")
	const paced = 50
	for range paced {
		_, st, err := p.read(t)
		var se *axSilentError
		if st.Source != "paced" || !errors.As(err, &se) || se.Wait <= 0 {
			t.Fatalf("a read within stuckRetry: source %q, %v", st.Source, err)
		}
	}
	if n := lines("paced"); n != 1 {
		t.Fatalf("%d paced reads logged %d lines, want 1:\n%s", paced, n, p.logs.String())
	}

	p.retryDue()
	p.read(t)
	if n := lines("inspector"); n != inspected+1 {
		t.Fatalf("the read after stuckRetry logged %d lines, want 1:\n%s", n-inspected, p.logs.String())
	}
	if want := fmt.Sprintf("paced_reads_not_logged=%d", paced-1); !strings.Contains(p.logs.String(), want) {
		t.Errorf("the read after stuckRetry does not count the paced reads left out (%s):\n%s", want, p.logs.String())
	}
	p.read(t)
	if n := lines("paced"); n != 2 {
		t.Errorf("the first paced read after a read that asked the phone was not logged: %d lines", n)
	}
}

// The words of a read while the daemon does not answer say how long until
// a read asks the phone again (driver.RetryAfterError): the paced wait, or
// all of stuckRetry after a read that asked.
func TestSilentReadRetryAfter(t *testing.T) {
	for _, c := range []struct {
		err  error
		want time.Duration
	}{
		{&axSilentError{Reads: 2, Wait: 4 * time.Second}, 4 * time.Second},
		{&axSilentError{Reads: 2}, stuckRetry},
		{&axStuckError{Wait: 9 * time.Second}, 9 * time.Second},
		{&axStuckError{}, stuckRetry},
		{&axEndedError{}, stuckEndedRetry},
	} {
		r, ok := errors.AsType[driver.RetryAfterError](fmt.Errorf("reading: %w", c.err))
		if !ok {
			t.Errorf("%T is no driver.RetryAfterError", c.err)
		} else if got := r.RetryAfter(); got != c.want {
			t.Errorf("%+v: RetryAfter %v, want %v", c.err, got, c.want)
		}
	}
}

// On a USB iPad the first handshake timed out, then the inspector spent
// another 3 s waiting for focus. The agent's retry 16 s later still used
// the old connection error, even on a phone ready to answer a fresh dial.
func TestSilentWalkRetriesHandshake(t *testing.T) {
	p := newWindowPhone()
	d := p.d
	d.rax = nil
	p.insp.walkErr = errSilentWalk
	dials := 0
	d.raxDialFn = func(context.Context, time.Duration) (*raxSession, error) {
		dials++
		if dials == 1 {
			return nil, fmt.Errorf("%w within 5s", errRAXTimeout)
		}
		return p.session(), nil
	}
	s, st, err := p.read(t)
	if s != nil || st.Source != "inspector" || !errors.Is(err, errAXWalk) || d.stuck.count() != 1 {
		t.Fatalf("first read = %+v, %s, %v", s, st.Source, err)
	}
	if r, ok := errors.AsType[driver.RetryAfterError](err); !ok || r.RetryAfter() > stuckRetry || r.RetryAfter() < stuckRetry-time.Second {
		t.Errorf("first error %v, want the remaining retry delay", err)
	}
	if _, _, held := d.raxHeld(false); !held || dials != 1 || p.shots.Load() != 0 || p.ocrs.Load() != 0 {
		t.Fatalf("while unknown: held %t, %d dials, %d pictures, %d OCRs", held, dials, p.shots.Load(), p.ocrs.Load())
	}
	d.raxFailedAt = d.raxFailedAt.Add(-stuckRetry - time.Second)
	p.retryDue()
	p.observe(t, true, mayCapture)
	if walks, _ := p.insp.counts(); dials != 2 || walks != 1 || d.stuck.count() != 0 || p.shots.Load() != 1 {
		t.Fatalf("after recovery: %d dials, %d walks, %d silent, %d pictures", dials, walks, d.stuck.count(), p.shots.Load())
	}
}

func TestSilentWalkKeepsRepeatedTimeout(t *testing.T) {
	p := newFallbackPhone()
	p.d.raxErr = nil
	p.insp.walkErr = errSilentWalk
	dials := 0
	p.d.raxDialFn = func(context.Context, time.Duration) (*raxSession, error) {
		dials++
		return nil, errRAXTimeout
	}
	p.read(t)
	p.d.raxFailedAt = time.Now().Add(-stuckRetry - time.Second)
	p.retryDue()
	_, _, err := p.read(t)
	if se, ok := errors.AsType[*axSilentError](err); !ok || se.Reads != 2 || dials != 2 {
		t.Fatalf("second read: %v after %d dials", err, dials)
	}
	p.d.raxFailedAt = time.Now().Add(-stuckRetry - time.Second)
	if _, _, held := p.d.raxHeld(false); !held {
		t.Fatal("shortened a second handshake timeout")
	}
}

// Time spent waiting for the inspector does not come out of the
// recorder's wait. A late walk must leave a replacement dial alone.
func TestSilentWalkWaitsFromTheWalk(t *testing.T) {
	d := newFallbackPhone().d
	timeout := &raxDialTimeout{error: errRAXTimeout, first: true, hold: raxRecheckFailures}
	d.raxErr, d.raxFailedAt = timeout, time.Now().Add(-3*time.Second)
	st := ObserveStats{RAXError: timeout, WalkError: errSilentWalk}
	err := d.followStuck(t.Context(), st, errSilentWalk, true)
	r, ok := errors.AsType[driver.RetryAfterError](err)
	if !ok || r.RetryAfter() < stuckRetry-time.Second || r.RetryAfter() > stuckRetry {
		t.Fatalf("after a 3 s walk: %v, want a full wait", err)
	}
	if timeout.hold < 3*time.Second+stuckRetry || timeout.hold > 4*time.Second+stuckRetry {
		t.Fatalf("hold from the handshake = %v", timeout.hold)
	}
	d.daemonAnswered()
	next := &raxDialTimeout{error: errRAXTimeout, first: true, hold: raxRecheckFailures}
	d.raxErr, d.raxFailedAt = next, time.Now()
	if err := d.followStuck(t.Context(), st, errSilentWalk, true); err != errSilentWalk || next.hold != raxRecheckFailures {
		t.Fatalf("late walk: %v, new hold %v", err, next.hold)
	}
}
