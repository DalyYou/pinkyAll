package ios

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	goios "github.com/danielpaulus/go-ios/ios"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// silentPhone is a fallbackPhone whose axauditd (process 321 of a fake
// process list) answers neither service, and gave a picture lately. With
// heals set, ending axauditd brings the inspector back. dials counts the
// connections to remoteAXService, which never answers.
type silentPhone struct {
	*fallbackPhone
	axd   *fakeAXD
	dials atomic.Int32
	heals atomic.Bool
}

func newSilentPhone(t *testing.T) *silentPhone {
	p := &silentPhone{fallbackPhone: newFallbackPhone(), axd: newFakeAXD(t, map[uint64]string{
		90: "/usr/libexec/backboardd", 321: testAXAuditd})}
	p.insp.walkErr = errSilentWalk
	p.d.lastShot.Store(time.Now().UnixNano())
	p.d.raxDialFn = func(context.Context, time.Duration) (*raxSession, error) {
		p.dials.Add(1)
		return nil, fmt.Errorf("%w within 5s", errRAXTimeout)
	}
	p.axd.beforeKill = p.killed
	return p
}

func (p *silentPhone) killed() {
	if p.heals.Load() {
		p.answer(true)
	}
}

// answer has the inspector answer, or fall silent.
func (p *silentPhone) answer(on bool) {
	p.insp.mu.Lock()
	defer p.insp.mu.Unlock()
	p.insp.walkErr, p.insp.nodes = errSilentWalk, nil
	if on {
		p.insp.walkErr, p.insp.nodes = nil, []axNode{owned(951, "Shopping list, Heading")}
	}
}

func (p *silentPhone) kills() []uint64 {
	_, k := p.axd.counts()
	return k
}

// wantStuck fails unless err tells the agent to have the phone restarted,
// and says that ending axauditd did not help just when ended is set.
func wantStuck(t *testing.T, err error, ended bool) {
	t.Helper()
	var se *axStuckError
	if !errors.As(err, &se) {
		t.Fatalf("read error = %v, want the daemon stuck", err)
	}
	if se.Ended != ended || strings.Contains(err.Error(), "Pinky already restarted that service, which did not help.") != ended ||
		!strings.Contains(err.Error(), "ask the person to restart it") {
		t.Errorf("ended %v, want %v: %v", se.Ended, ended, err)
	}
}

// TestStuckDaemonIsEnded (#381): the read that finds the daemon stuck has
// Pinky end axauditd and asks the phone again at once, both services, past
// the paced wait and remoteAXService's recheck wait.
func TestStuckDaemonIsEnded(t *testing.T) {
	p := newSilentPhone(t)
	p.heals.Store(true)
	p.stuckRun()
	s, _, err := p.read(t)
	if err != nil || s.App != notesFront {
		t.Fatalf("read = %+v, %v; want the screen after axauditd was ended", s, err)
	}
	if k := p.kills(); !slices.Equal(k, []uint64{321}) {
		t.Errorf("ended %v, want 321 once", k)
	}
	if walks, _ := p.insp.counts(); walks != 2 || p.dials.Load() != 1 {
		t.Errorf("%d walks and %d dials of remoteAXService, want 2 and 1", walks, p.dials.Load())
	}
	logs := p.logs.String()
	for _, want := range []string{"axauditd is stuck; ending it once", "ended the stuck axauditd",
		"answers again: ending axauditd brought it back", "read again after Pinky ended axauditd"} {
		if strings.Count(logs, want) != 1 {
			t.Errorf("want one line with %q in\n%s", want, logs)
		}
	}
	if strings.Contains(logs, "only restarting the phone") {
		t.Errorf("the log asks for a restart:\n%s", logs)
	}
	if ck := p.d.checkReading(t.Context()); ck.Status != driver.CheckPass || p.d.stuck.count() != 0 {
		t.Errorf("checkup = %+v, %d silent reads", ck, p.d.stuck.count())
	}
}

// TestStillStuckAfterTheEnd: when the new axauditd does not answer either,
// the read says to restart the phone, and that Pinky's try did not help;
// later reads of the run end nothing more. A run after an answered read
// has a try of its own.
func TestStillStuckAfterTheEnd(t *testing.T) {
	p := newSilentPhone(t)
	p.stuckRun()
	_, _, err := p.read(t)
	wantStuck(t, err, true)
	for range 3 {
		p.retryDue()
		_, _, err = p.read(t)
		wantStuck(t, err, true)
	}
	if _, st, err := p.read(t); st.Source != "paced" {
		t.Errorf("a read right after: source %q, %v; want it paced", st.Source, err)
	} else {
		wantStuck(t, err, true)
	}
	if k := p.kills(); !slices.Equal(k, []uint64{321}) {
		t.Fatalf("ended %v, want 321 once", k)
	}
	if ck := p.d.checkReading(t.Context()); ck.Fix != driver.FixRestartStuck ||
		!strings.Contains(ck.Detail, "Pinky already restarted that service, which did not help; only restarting the iPhone") {
		t.Errorf("checkup = %+v", ck)
	}

	p.answer(true)
	p.retryDue()
	if _, _, err := p.read(t); err != nil {
		t.Fatal(err)
	}
	if logs := p.logs.String(); strings.Contains(logs, "brought it back") || !strings.Contains(logs, "the accessibility service answers again") {
		t.Errorf("an answer long after the try: %s", logs)
	}
	p.answer(false)
	p.stuckRun()
	p.read(t)
	if k := p.kills(); !slices.Equal(k, []uint64{321, 322}) {
		t.Errorf("ended %v, want one each run", k)
	}
}

// TestReconnectEndsNothingAgain: a phone that connects again and again
// while its daemon is stuck, or whose run begins again after a gap, gets no
// second kill.
func TestReconnectEndsNothingAgain(t *testing.T) {
	info := driver.Info{ID: "00008150-0381RECONNECT"}
	t.Cleanup(func() { stuckRuns.Delete(info.ID) })
	p := newSilentPhone(t)
	connect := func() { p.d.stuck = newDevice(info, fakeLink(), nil).stuck }
	connect()
	p.stuckRun()
	_, _, err := p.read(t)
	wantStuck(t, err, true)
	for range 3 {
		connect()
		p.retryDue()
		_, _, err := p.read(t)
		wantStuck(t, err, true)
	}
	connect()
	p.d.stuck.mu.Lock()
	p.d.stuck.last = time.Now().Add(-stuckGap - time.Minute)
	p.d.stuck.mu.Unlock()
	p.read(t) // begins the count again
	if n := p.d.stuck.count(); n != 1 {
		t.Fatalf("%d silent reads after a gap, want 1", n)
	}
	p.stuckRun()
	_, _, err = p.read(t)
	wantStuck(t, err, true)
	if k := p.kills(); !slices.Equal(k, []uint64{321}) {
		t.Fatalf("ended %v, want 321 once", k)
	}
}

// TestReconnectMayTryAfterNoKill: an attempt that sent no kill, as when the
// connection broke under it, is forgotten by the next connection.
func TestReconnectMayTryAfterNoKill(t *testing.T) {
	info := driver.Info{ID: "00008150-0381NOKILL"}
	t.Cleanup(func() { stuckRuns.Delete(info.ID) })
	p := newSilentPhone(t)
	p.heals.Store(true)
	p.d.stuck = newDevice(info, fakeLink(), nil).stuck
	p.axd.listErr = errors.New("the tunnel closed")
	p.stuckRun()
	_, _, err := p.read(t)
	wantStuck(t, err, false)
	p.axd.listErr = nil
	p.d.stuck = newDevice(info, fakeLink(), nil).stuck
	p.retryDue()
	if _, _, err := p.read(t); err != nil || len(p.kills()) != 1 {
		t.Fatalf("read on the new connection: %v, ended %v", err, p.kills())
	}
}

// TestStuckDaemonNotEnded: no kill for a locked phone or one locked by the
// time of the kill, for a stall shorter than stuckFor, without a picture,
// or unless exactly one axauditd is listed; the read then ends as it did
// before Pinky ended anything, and so does one whose kill failed.
func TestStuckDaemonNotEnded(t *testing.T) {
	for _, c := range []struct {
		name  string
		set   func(*silentPhone)
		stuck bool // the read says the daemon is stuck
		kills int
		log   string
	}{
		{"locked", func(p *silentPhone) {
			p.d.lockedFn = func(context.Context) (bool, error) { return true, nil }
		}, false, 0, ""},
		{"locked meanwhile", func(p *silentPhone) {
			// After the look before the inspector and the one beside it.
			var n atomic.Int32
			p.d.lockedFn = func(context.Context) (bool, error) { return n.Add(1) > 2, nil }
		}, false, 0, "did not end the stuck axauditd: the phone is locked"},
		{"a short stall", func(p *silentPhone) {
			p.d.stuck.first = time.Now().Add(-100 * time.Second)
		}, false, 0, ""},
		{"no picture", func(p *silentPhone) {
			p.d.lastShot.Store(0)
			p.d.shotFn = func(context.Context) ([]byte, error) { return nil, errors.New("no answer") }
		}, false, 0, ""},
		{"no axauditd", func(p *silentPhone) { delete(p.axd.procs, 321) }, true, 0, "its pid is unknown"},
		{"two axauditd", func(p *silentPhone) { p.axd.procs[400] = testAXAuditd }, true, 0, "more than one axauditd"},
		{"no process list", func(p *silentPhone) { p.axd.listErr = errors.New("no app service") }, true, 0, "no app service"},
		{"the kill fails", func(p *silentPhone) { p.axd.killErr = errors.New("not permitted") }, true, 1, "could not end the stuck axauditd"},
		{"it survives", func(p *silentPhone) { p.axd.keep = true }, true, 1, "still runs after Pinky ended it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newSilentPhone(t)
			p.stuckRun()
			c.set(p)
			_, _, err := p.read(t)
			if c.stuck {
				wantStuck(t, err, false)
			} else if se := (*axStuckError)(nil); errors.As(err, &se) {
				t.Errorf("found stuck: %v", err)
			}
			if len(p.kills()) != c.kills {
				t.Fatalf("ended %v, want %d", p.kills(), c.kills)
			}
			if !strings.Contains(p.logs.String(), c.log) {
				t.Errorf("no line with %q in\n%s", c.log, p.logs)
			}
			if c.kills == 1 { // a kill that failed counts as the run's
				p.retryDue()
				p.read(t)
				if len(p.kills()) != 1 {
					t.Errorf("ended %v", p.kills())
				}
			}
		})
	}
}

// gatheredInspector holds its first walks until n of them are under way.
type gatheredInspector struct {
	*fakeInspector
	n  atomic.Int32
	in sync.WaitGroup
}

func (g *gatheredInspector) walk(ctx context.Context, lim walkLimits) ([]axNode, bool, error) {
	nodes, whole, err := g.fakeInspector.walk(ctx, lim)
	if g.n.Add(-1) >= 0 {
		g.in.Done()
		g.in.Wait()
	}
	return nodes, whole, err
}

// TestConcurrentReadsEndTheDaemonOnce: reads that find the daemon stuck at
// the same time share one kill, wait for it, and each asks the phone again.
func TestConcurrentReadsEndTheDaemonOnce(t *testing.T) {
	p := newSilentPhone(t)
	p.heals.Store(true)
	const n = 6
	g := &gatheredInspector{fakeInspector: p.insp}
	g.n.Store(n)
	g.in.Add(n)
	p.d.inspect = g
	p.stuckRun()
	opt := driver.ObserveOptions{MayCapture: func(s *screen.Screen) bool { return mayCapture(s) }}
	errs := make(chan error, n)
	for range n {
		go func() {
			_, err := p.d.Observe(t.Context(), opt)
			errs <- err
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Errorf("a read: %v", err)
		}
	}
	if k := p.kills(); !slices.Equal(k, []uint64{321}) {
		t.Errorf("ended %v, want 321 once", k)
	}
}

// TestShortReadSaysToReadAgain: a read with too little time left to ask the
// phone again says that Pinky restarted the service and to read again
// shortly; the next read is not paced.
func TestShortReadSaysToReadAgain(t *testing.T) {
	p := newSilentPhone(t)
	p.heals.Store(true)
	p.stuckRun()
	ctx, cancel := context.WithTimeout(t.Context(), stuckAgainWait-time.Second)
	defer cancel()
	_, _, err := p.d.ObserveWithStats(ctx, p.opt())
	var ee *axEndedError
	if !errors.As(err, &ee) || ee.RetryAfter() != stuckEndedRetry || len(p.kills()) != 1 {
		t.Fatalf("read error = %v, ended %v", err, p.kills())
	}
	for _, want := range []string{"Pinky just restarted that service (not the iPhone)", "read the screen again in about 3 seconds", errSilentWalk.Error()} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the agent's words lack %q: %s", want, err)
		}
	}
	for _, e := range []error{context.DeadlineExceeded, context.Canceled, driver.ErrOffline} {
		if errors.Is(err, e) {
			t.Errorf("the error is %v", e)
		}
	}
	if logs := p.logs.String(); !strings.Contains(logs, "axauditd_ended=true") || strings.Contains(logs, "read the screen again") {
		t.Errorf("the read's log line: %s", logs)
	}
	// A read from before the end that fails only now asked the old one.
	n := p.d.stuck.count()
	st := ObserveStats{RAXError: errRAXTimeout, WalkError: errSilentWalk, began: time.Now().Add(-10 * time.Second)}
	if err := p.d.followStuck(t.Context(), st, errSilentWalk, true); !errors.As(err, &ee) || p.d.stuck.count() != n {
		t.Errorf("a read from before the end: %v, %d silent reads, want %d", err, p.d.stuck.count(), n)
	}
	if _, st, err := p.read(t); err != nil {
		t.Fatalf("the next read: source %q, %v", st.Source, err)
	}
}

// TestEndOutlivesItsRead: the attempt goes on when the read that began it
// is given up, and the next read finds its outcome.
func TestEndOutlivesItsRead(t *testing.T) {
	p := newSilentPhone(t)
	p.heals.Store(true)
	p.stuckRun()
	ctx, cancel := context.WithCancel(t.Context())
	p.axd.beforeKill = func() { cancel(); p.killed() }
	if _, _, err := p.d.ObserveWithStats(ctx, p.opt()); err == nil {
		t.Fatal("a read given up on gave a screen")
	}
	eventually(t, "the end of axauditd", testWait, func() bool {
		return strings.Contains(p.logs.String(), "ended the stuck axauditd") && !p.d.stuck.unfinished()
	})
	if _, _, err := p.read(t); err != nil || len(p.kills()) != 1 {
		t.Fatalf("the next read: %v, ended %v", err, p.kills())
	}
}

func (s *axStuck) unfinished() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.end != nil && s.end.at.IsZero()
}

// TestAnsweredBeforeTheKill: a read answered while Pinky looks for the
// process keeps axauditd alive.
func TestAnsweredBeforeTheKill(t *testing.T) {
	p := newSilentPhone(t)
	p.stuckRun()
	list := axProcesses // the fake's; newFakeAXD puts the real one back
	axProcesses = func(ctx context.Context, e goios.DeviceEntry) (map[uint64]string, error) {
		p.d.daemonAnswered()
		return list(ctx, e)
	}
	p.read(t)
	if len(p.kills()) != 0 || !strings.Contains(p.logs.String(), "did not end axauditd: it answered a read meanwhile") {
		t.Errorf("ended %v:\n%s", p.kills(), p.logs)
	}
}

// TestOneEndForRunAndOrphan: in one run of silent reads, the cleanup of a
// session left on the phone and the end of a stuck daemon kill axauditd
// once together, whichever comes first; what the cleanup left goes after a
// read was answered.
func TestOneEndForRunAndOrphan(t *testing.T) {
	setup := func(t *testing.T) (*silentPhone, func(pid int), *logBuffer) {
		udid, logs := raxTestUDID(t)
		t.Cleanup(func() { stuckRuns.Delete(udid) })
		p := newSilentPhone(t)
		p.d.stuck = stuckRunOf(udid)
		e := goios.DeviceEntry{Properties: goios.DeviceProperties{SerialNumber: udid}}
		return p, func(pid int) {
			if pid != 0 {
				noteOrphan(udid, pid, "no goodbye within 1s", nil)
			}
			endOrphan(context.Background(), e, raxLog(udid))
		}, logs
	}
	t.Run("the stuck daemon first", func(t *testing.T) {
		p, orphan, logs := setup(t)
		p.stuckRun()
		p.read(t)
		orphan(322)
		if k := p.kills(); !slices.Equal(k, []uint64{321}) || !strings.Contains(logs.String(), "not ending axauditd again") {
			t.Fatalf("ended %v:\n%s", k, logs)
		}
		p.d.daemonAnswered()
		orphan(0)
		if k := p.kills(); !slices.Equal(k, []uint64{321, 322}) {
			t.Errorf("ended %v after an answered read", k)
		}
	})
	t.Run("the cleanup first", func(t *testing.T) {
		p, orphan, _ := setup(t)
		p.stuckRun()
		orphan(321)
		_, _, err := p.read(t)
		wantStuck(t, err, true)
		if k := p.kills(); !slices.Equal(k, []uint64{321}) {
			t.Errorf("ended %v", k)
		}
	})
	t.Run("the cleanup ended nothing", func(t *testing.T) {
		p, orphan, _ := setup(t)
		p.stuckRun()
		orphan(300) // gone
		_, _, err := p.read(t)
		wantStuck(t, err, true)
		if k := p.kills(); !slices.Equal(k, []uint64{321}) {
			t.Errorf("ended %v", k)
		}
	})
}

// TestAskAfreshDropsTheOldInspector: the inspector's session of the
// axauditd that is gone is dropped and closed, a newer one kept.
func TestAskAfreshDropsTheOldInspector(t *testing.T) {
	udid, _ := raxTestUDID(t)
	newFakeAXD(t, map[uint64]string{321: testAXAuditd})
	s := dialTestRAX(t, listenRAX(t, udid, &raxPhone{}))
	at := time.Now()
	old := &axSession{conn: s.conn, ch: s.ch, done: make(chan struct{}), since: at.Add(-time.Second)}
	d := &Device{log: discard, ax: old, raxErr: errRAXTimeout, raxFailedAt: at.Add(-time.Second)}
	d.askAfresh(at)
	if d.ax != nil || d.raxErr != nil {
		t.Errorf("kept the old session (%v) or the failure (%v)", d.ax != nil, d.raxErr)
	}
	select {
	case <-old.done:
	case <-time.After(testWait):
		t.Error("the old session was not closed")
	}
	d.ax, d.raxErr, d.raxFailedAt = &axSession{since: at.Add(time.Second)}, errRAXTimeout, at.Add(time.Second)
	d.askAfresh(at)
	if d.ax == nil || d.raxErr == nil {
		t.Error("dropped what came after the end")
	}
}

// TestTimedOutSessionLogsItsGoodbye (#381): how the goodbye of a session
// ended that a request without an answer broke is logged at Info, however
// it ended; another session's at Debug.
func TestTimedOutSessionLogsItsGoodbye(t *testing.T) {
	for _, c := range []struct {
		name    string
		phone   *raxPhone
		timeout bool
		drop    bool // the phone closes the connection before the goodbye
		want    string
	}{
		{"answered", &raxPhone{answer: true, bye: -1}, true, false, `level=INFO msg="iphone: remoteAXService took the goodbye"`},
		{"closed", &raxPhone{}, true, false, `level=INFO msg="iphone: remoteAXService session ended"`},
		{"closed before", &raxPhone{}, true, true, `level=INFO msg="iphone: remoteAXService's connection ended before the goodbye"`},
		{"no goodbye", &raxPhone{bye: -1}, true, false, `level=WARN msg="iphone: remoteAXService did not end the session"`},
		{"no timeout", &raxPhone{answer: true, bye: -1}, false, false, `level=DEBUG msg="iphone: remoteAXService took the goodbye"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			udid, logs := raxTestUDID(t)
			newFakeAXD(t, map[uint64]string{321: testAXAuditd})
			s := dialTestRAX(t, listenRAX(t, udid, c.phone))
			waitDaemonRead(t, s)
			c.phone.conn(t, 0).waitYes(t)
			if c.timeout {
				ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
				defer cancel()
				if _, err := s.frontmostApp(ctx); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("a request the phone leaves unanswered: %v", err)
				}
			}
			if c.drop {
				c.phone.conn(t, 0).drop()
				<-s.conn.Closed()
			}
			s.Close()
			eventually(t, c.want, testWait, func() bool { return strings.Contains(logs.String(), c.want) })
			if want := fmt.Sprintf("request_timed_out=%v", c.timeout); !strings.Contains(logs.String(), want) {
				t.Errorf("no %s in\n%s", want, logs)
			}
		})
	}
}

// A read of the new axauditd may end in the clock tick the old one was ended
// in, as on Windows: it counts all the same, and the next read is paced.
func TestSilentReadInTheTickOfTheEnd(t *testing.T) {
	s, at := new(axStuck), time.Now()
	for range stuckReads {
		s.silent(at, errRAXTimeout)
	}
	e, mine := s.claimEnd(at)
	if !mine {
		t.Fatal("no attempt")
	}
	s.finish(e, true, true, false, at)
	if _, paced := s.paced(at); paced {
		t.Error("the first read after the end is paced")
	}
	s.silent(at, errRAXTimeout)
	if _, paced := s.paced(at); !paced {
		t.Error("a read after the new axauditd was silent too is not paced")
	}
}
