package ios

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/danielpaulus/go-ios/ios/xpc"
)

// A read that remoteAXService fails for goes without the inspector walk
// when the last read it answered showed web content, and with it again
// once a read shows none. Of reads that overlap, the one that began last
// counts.
func TestReadWebRecord(t *testing.T) {
	d := &Device{}
	insp := &fakeInspector{since: time.Now().Add(-time.Minute)}
	if !d.mayWalk(insp) {
		t.Fatal("a phone not read yet counts as showing web content")
	}
	t0 := time.Now()
	page := []raxElement{{Label: "Alipay"}, {Label: "row", Web: true}}
	d.noteReadWeb(hasWeb(page), notesApp.ID, t0)
	if d.mayWalk(insp) {
		t.Fatal("a page does not count as web content")
	}
	native := []raxElement{{Label: "Settings"}, {Label: "General"}}
	d.noteReadWeb(hasWeb(native), notesApp.ID, t0.Add(-time.Second))
	if d.mayWalk(insp) {
		t.Fatal("a read that began before the page's replaced it")
	}
	d.noteReadWeb(hasWeb(native), notesApp.ID, t0.Add(time.Second))
	if !d.mayWalk(insp) {
		t.Fatal("a native screen still counts as web content")
	}
}

const settingsID = "com.apple.Preferences"

// webPhone is a fallbackPhone whose last read remoteAXService answered,
// five seconds ago, showed a web page and named app in front ("": it could
// not tell the app). The phone's app service answers every launch; Bank
// and Notes are installed and not running, so stopping them finds nothing
// to stop.
func webPhone(app string) *fallbackPhone {
	p := newFallbackPhone()
	at := time.Now().Add(-5 * time.Second)
	p.d.knewFront(notesFront, at)
	p.d.noteReadWeb(true, app, at)
	p.d.l = &link{} // without RSD: a dial of remoteAXService fails at once
	f := &fakeService{replies: []func() io.Reader{reply(launched)}}
	p.d.appDial = f.dial
	p.d.apps.byPath = map[string]driver.App{
		"/private/var/containers/Bundle/Application/B4/Bank.app": bankApp,
		"/Applications/MobileNotes.app":                          notesApp,
	}
	p.d.procsFn = func(context.Context) (map[uint64]string, error) {
		return map[uint64]string{954: "/System/Library/CoreServices/SpringBoard.app/SpringBoard"}, nil
	}
	return p
}

// walked reads the phone and reports whether the read walked; one that
// did not pinged the inspector instead.
func (p *fallbackPhone) walked(t *testing.T) bool {
	t.Helper()
	w0, p0 := p.insp.counts()
	p.read(t) // whether it found an app to name does not matter here
	w1, p1 := p.insp.counts()
	switch {
	case w1 == w0+1 && p1 == p0:
		return true
	case w1 == w0 && p1 == p0+1:
		return false
	}
	t.Fatalf("a read walked %d times and pinged %d times", w1-w0, p1-p0)
	return false
}

// fakeHID gives the phone a running stream and a HID session whose button
// presses go nowhere, and returns the count of what the presses wrote.
func (p *fallbackPhone) fakeHID() *atomic.Int32 {
	var wrote atomic.Int32
	conn, err := xpc.New(writeFunc(func(b []byte) (int, error) {
		wrote.Add(1)
		return len(b), nil
	}), readOnly{dropped()}, nil, closeFunc(func() error { return nil }))
	if err != nil {
		panic(err)
	}
	p.d.mu.Lock()
	p.d.m = &media{}
	p.d.hid = &hidSession{
		touch:   &xpcLink{name: "touch", done: make(chan struct{})},
		buttons: &xpcLink{name: indigoHIDService, conn: conn, replies: make(chan map[string]any, 16), done: make(chan struct{})},
	}
	p.d.mu.Unlock()
	return &wrote
}

// raxFailure is the failure of remoteAXService the phone repeats without
// dialing.
func (p *fallbackPhone) raxFailure() error {
	p.d.axMu.Lock()
	defer p.d.axMu.Unlock()
	return p.d.raxErr
}

// webAt is the time of the record of web content: when its read began, or
// when Pinky last took the page's app away or brought it back. Tests place
// what they make happen by it, not by the clock: on Windows two readings
// of the clock in a row are often the same.
func (p *fallbackPhone) webAt() time.Time {
	p.d.svcMu.Lock()
	defer p.d.svcMu.Unlock()
	return p.d.readWeb.at
}

// TestLaunchesLeaveTheWebPage (#285): reads that remoteAXService fails for
// went without the walk after it showed a web page, until it answered
// again, which a heavy page can keep it from doing for good. Once Pinky
// launched another app, the page is behind it: they walk again. Once it
// launched the page's app again, the page may be back: they go without.
// A launch with a language counts alike.
func TestLaunchesLeaveTheWebPage(t *testing.T) {
	for _, c := range []struct {
		name   string
		launch func(context.Context, *Device, string) error
	}{
		{"launch", func(ctx context.Context, d *Device, id string) error { return d.LaunchID(ctx, id) }},
		{"launch with a language", func(ctx context.Context, d *Device, id string) error {
			_, err := d.LaunchLocale(ctx, id, driver.Locale{Language: "ja"})
			return err
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := webPhone(notesApp.ID)
			if p.walked(t) {
				t.Fatal("a read on the page walked")
			}
			if err := c.launch(t.Context(), p.d, settingsID); err != nil {
				t.Fatal(err)
			}
			for i := range 2 {
				if !p.walked(t) {
					t.Fatalf("read %d after another app was launched did not walk", i+1)
				}
			}
			if err := c.launch(t.Context(), p.d, notesApp.ID); err != nil {
				t.Fatal(err)
			}
			if p.walked(t) {
				t.Fatal("a read after the page's app was launched again walked")
			}
		})
	}
}

// TestFailedLaunchKeepsTheWebPage: a launch the phone refused took no app
// away.
func TestFailedLaunchKeepsTheWebPage(t *testing.T) {
	p := webPhone(notesApp.ID)
	p.d.appDial = (&fakeService{dialErr: []error{errors.New("connection refused")}}).dial
	if err := p.d.LaunchID(t.Context(), settingsID); err == nil {
		t.Fatal("the launch did not fail")
	}
	if p.walked(t) {
		t.Fatal("a read after a failed launch walked")
	}
}

// TestStopEndsTheWebPage (#285): once Pinky stopped the page's app (or
// found it not running), the page is gone: reads walk again. A stop of any
// app also has the next read ask remoteAXService again at once, instead of
// repeating its failure for raxRecheckFailures: the stop may be what lets
// it answer, as stopping a heavy page's app did in the issue.
func TestStopEndsTheWebPage(t *testing.T) {
	p := webPhone(notesApp.ID)
	redialed := func(st ObserveStats) bool {
		return st.RAXError != nil && !errors.Is(st.RAXError, errRAXTimeout) && strings.Contains(st.RAXError.Error(), raxService)
	}
	if p.walked(t) {
		t.Fatal("a read on the page walked")
	}

	if err := p.d.StopApp(t.Context(), bankApp.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.raxFailure(); err != nil {
		t.Fatalf("remoteAXService's failure is kept after a stop: %v", err)
	}
	w0, p0 := p.insp.counts()
	_, st, _ := p.read(t)
	if !redialed(st) {
		t.Errorf("the read after the stop: remoteAXService %v, want a new dial's error", st.RAXError)
	}
	if w, pings := p.insp.counts(); w != w0 || pings != p0+1 {
		t.Error("a read after another app was stopped walked")
	}

	p.d.axMu.Lock()
	p.d.raxErr, p.d.raxFailedAt = errRAXTimeout, time.Now()
	p.d.axMu.Unlock()
	if err := p.d.StopApp(t.Context(), notesApp.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.raxFailure(); err != nil {
		t.Fatalf("remoteAXService's failure is kept after a stop: %v", err)
	}
	w0, _ = p.insp.counts()
	_, st, _ = p.read(t)
	if !redialed(st) {
		t.Errorf("the read after the stop: remoteAXService %v, want a new dial's error", st.RAXError)
	}
	if w, _ := p.insp.counts(); w != w0+1 {
		t.Fatal("a read after the page's app was stopped did not walk")
	}
	if !p.walked(t) {
		t.Fatal("the next read did not walk")
	}

	// A stop that failed changes nothing.
	p = webPhone(notesApp.ID)
	if err := p.d.StopApp(t.Context(), "com.example.gone"); !errors.Is(err, driver.ErrNotFound) {
		t.Fatalf("stopping an app not installed: %v", err)
	}
	if !errors.Is(p.raxFailure(), errRAXTimeout) || p.walked(t) {
		t.Error("a failed stop let reads dial remoteAXService or walk")
	}
}

// TestHomeLeavesTheWebPage (#285): once Pinky pressed Home, the page is
// behind the home screen: reads walk again. A press that failed changes
// nothing.
func TestHomeLeavesTheWebPage(t *testing.T) {
	p := webPhone(notesApp.ID)
	wrote := p.fakeHID()
	if p.walked(t) {
		t.Fatal("a read on the page walked")
	}
	p.d.mu.Lock()
	buttons := p.d.hid.buttons
	p.d.mu.Unlock()
	close(buttons.done) // the press fails: its connection is gone, and no new one connects without RSD
	if err := p.d.Key(t.Context(), driver.KeyHome); err == nil {
		t.Fatal("Home did not fail")
	}
	if p.walked(t) {
		t.Fatal("a read after a failed Home walked")
	}

	p = webPhone(notesApp.ID)
	wrote = p.fakeHID()
	if err := p.d.Key(t.Context(), driver.KeyHome); err != nil {
		t.Fatal(err)
	}
	if wrote.Load() == 0 {
		t.Fatal("Home was not pressed")
	}
	if !p.walked(t) {
		t.Fatal("a read after Home did not walk")
	}
}

// TestWebPageMayBeBack (#285): after Pinky took the page's app away, reads
// go without the walk again once the app may be back: the inspector
// session was told of it coming to the foreground since, or began to
// listen since (it may have missed that), or stopped listening. Other
// apps' states change nothing, and neither does the app's own once it is
// out of the foreground again: iOS reports the apps it wakes in the
// background in the foreground too.
func TestWebPageMayBeBack(t *testing.T) {
	const ms = time.Millisecond
	for _, c := range []struct {
		name string
		set  func(f *fakeInspector, left time.Time) // left: when Pinky took the app away
		walk bool
	}{
		{"nothing since", func(*fakeInspector, time.Time) {}, true},
		{"it came to the foreground since", func(f *fakeInspector, left time.Time) {
			f.apps = []axApp{{id: notesApp.ID, pid: 951, state: appForeground, at: left.Add(ms)}}
		}, false},
		{"it was in the foreground before", func(f *fakeInspector, left time.Time) {
			f.apps = []axApp{{id: notesApp.ID, pid: 951, state: appForeground, at: left.Add(-ms)}}
		}, true},
		{"it left the foreground since", func(f *fakeInspector, left time.Time) {
			f.apps = []axApp{{id: notesApp.ID, pid: 951, state: 4, at: left.Add(ms)}}
		}, true},
		{"another app came", func(f *fakeInspector, left time.Time) {
			f.apps = []axApp{{id: bankApp.ID, pid: 950, state: appForeground, at: left.Add(ms)}}
		}, true},
		{"the session began to listen since", func(f *fakeInspector, left time.Time) { f.since = left.Add(ms) }, false},
		{"the session stopped listening", func(f *fakeInspector, _ time.Time) { f.closed = true }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := webPhone(notesApp.ID)
			if err := p.d.LaunchID(t.Context(), settingsID); err != nil {
				t.Fatal(err)
			}
			left := p.webAt()
			p.insp.mu.Lock()
			c.set(p.insp, left)
			p.insp.mu.Unlock()
			if got := p.walked(t); got != c.walk {
				t.Errorf("walked = %v, want %v", got, c.walk)
			}
		})
	}
}

// TestWalkFindsTheWebPageApp: after Pinky took the page's app away, a walk
// that finds that app's elements says it is back: the next reads go
// without the walk. One that finds another app's does not.
func TestWalkFindsTheWebPageApp(t *testing.T) {
	p := webPhone(notesApp.ID)
	if err := p.d.LaunchID(t.Context(), settingsID); err != nil {
		t.Fatal(err)
	}
	p.insp.nodes = []axNode{owned(950, "Rates"), owned(950, "Loans")}
	if !p.walked(t) || !p.walked(t) {
		t.Fatal("reads that found Bank did not walk")
	}
	p.insp.nodes = []axNode{owned(951, "Shopping list, Heading")}
	if !p.walked(t) {
		t.Fatal("the read did not walk")
	}
	p.insp.nodes = nil
	if p.walked(t) {
		t.Fatal("a read after a walk found the page's app walked")
	}
}

// TestUnnamedWebPageHolds: a page whose app the read could not tell holds
// the walk back whatever Pinky does, until remoteAXService answers. A stop
// still has the next read ask remoteAXService at once.
func TestUnnamedWebPageHolds(t *testing.T) {
	p := webPhone("")
	p.fakeHID()
	for _, c := range []struct {
		name string
		do   func(context.Context, *Device) error
	}{
		{"a launch", func(ctx context.Context, d *Device) error { return d.LaunchID(ctx, settingsID) }},
		{"Home", func(ctx context.Context, d *Device) error { return d.Key(ctx, driver.KeyHome) }},
		{"a stop", func(ctx context.Context, d *Device) error { return d.StopApp(ctx, notesApp.ID) }},
	} {
		if err := c.do(t.Context(), p.d); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p.walked(t) {
			t.Fatalf("a read after %s, on a page of an app not named, walked", c.name)
		}
	}
	p.d.axMu.Lock()
	p.d.raxErr, p.d.raxFailedAt = errRAXTimeout, time.Now()
	p.d.axMu.Unlock()
	if err := p.d.StopApp(t.Context(), notesApp.ID); err != nil {
		t.Fatal(err)
	}
	if err := p.raxFailure(); err != nil {
		t.Fatalf("remoteAXService's failure is kept after a stop: %v", err)
	}
}

// TestOverlappingReadsKeepTheLeaving (#285): a read remoteAXService
// answered that began before Pinky took the page's app away, and ended
// after, does not bring the page back, nor does a walk of the app that
// began before; a read that began after does.
func TestOverlappingReadsKeepTheLeaving(t *testing.T) {
	p := webPhone(notesApp.ID)
	if err := p.d.LaunchID(t.Context(), settingsID); err != nil {
		t.Fatal(err)
	}
	left := p.webAt()
	began := left.Add(-time.Millisecond)
	p.d.noteReadWeb(true, notesApp.ID, began)
	p.d.walkNamed(notesApp.ID, began)
	if !p.walked(t) {
		t.Fatal("a read that began before the launch undid it")
	}
	p.d.noteReadWeb(true, notesApp.ID, left.Add(time.Millisecond))
	if p.walked(t) {
		t.Fatal("a read on the page that began after the launch did not count")
	}
}

// TestSameInstantKeepsTheWebPage: on Windows the clock moves in steps of
// about 15.6 ms, so what comes right after Pinky took the page's app away
// often bears the same time. What began at that instant counts as after
// it: a read on the page or a walk that found the app, which brings it
// back, and the app coming to the foreground or the session beginning to
// listen, which say it may be back. Reads then go without the walk.
func TestSameInstantKeepsTheWebPage(t *testing.T) {
	for _, c := range []struct {
		name string
		then func(p *fallbackPhone, left time.Time)
	}{
		{"the app came to the foreground", func(p *fallbackPhone, left time.Time) {
			p.insp.mu.Lock()
			p.insp.apps = []axApp{{id: notesApp.ID, pid: 951, state: appForeground, at: left}}
			p.insp.mu.Unlock()
		}},
		{"the session began to listen", func(p *fallbackPhone, left time.Time) {
			p.insp.mu.Lock()
			p.insp.since = left
			p.insp.mu.Unlock()
		}},
		{"a read on the page began", func(p *fallbackPhone, left time.Time) {
			p.d.noteReadWeb(true, notesApp.ID, left)
		}},
		{"a walk that found the app began", func(p *fallbackPhone, left time.Time) {
			p.d.walkNamed(notesApp.ID, left)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := webPhone(notesApp.ID)
			if err := p.d.LaunchID(t.Context(), settingsID); err != nil {
				t.Fatal(err)
			}
			c.then(p, p.webAt())
			if p.walked(t) {
				t.Errorf("%s as the launch was booked, and a read walked", c.name)
			}
		})
	}
}

// A web page was on screen before an app switch. The inspector answers
// its ping but cannot name the new app. A timed-out handshake used to
// keep that read failing for 30 s, with the recorder trying every 2 s.
func TestWebReadRetriesSilentHandshake(t *testing.T) {
	p := newWindowPhone()
	d := p.d
	d.rax = nil
	d.noteReadWeb(true, bankApp.ID, time.Now())
	dials := 0
	d.raxDialFn = func(context.Context, time.Duration) (*raxSession, error) {
		dials++
		if dials == 1 {
			return nil, errRAXTimeout
		}
		return p.session(), nil
	}
	for _, age := range []time.Duration{0, 6 * time.Second} {
		if age > 0 {
			d.raxFailedAt = time.Now().Add(-age)
		}
		s, st, err := p.read(t)
		if s != nil || st.Source != "picture" || !errors.Is(err, errRAXTimeout) || !errors.Is(err, errAppUnknown) {
			t.Fatalf("read after %v: %+v, %q, %v", age, s, st.Source, err)
		}
		r, ok := errors.AsType[driver.RetryAfterError](err)
		want := 10*time.Second - age
		if !ok || r.RetryAfter() > want || r.RetryAfter() < want-time.Second {
			t.Fatalf("read after %v: %v, want a wait of about %v", age, err, want)
		}
	}
	if dials != 1 || p.shots.Load() != 0 || p.ocrs.Load() != 0 || d.stuck.count() != 0 {
		t.Fatalf("while unknown: %d dials, %d shots, %d OCRs, %d silent reads", dials, p.shots.Load(), p.ocrs.Load(), d.stuck.count())
	}
	d.raxFailedAt = time.Now().Add(-11 * time.Second)
	p.observe(t, true, mayCapture)
	if dials != 2 || p.shots.Load() != 1 {
		t.Fatalf("after recovery: %d dials, %d pictures", dials, p.shots.Load())
	}
}

func TestWebReadRetriesEarlyOnlyOnce(t *testing.T) {
	p := webPhone("")
	p.d.forgetFront(time.Now())
	p.d.raxErr = nil
	dials := 0
	p.d.raxDialFn = func(context.Context, time.Duration) (*raxSession, error) {
		dials++
		return nil, errRAXTimeout
	}
	for i, age := range []time.Duration{0, 11 * time.Second, 11 * time.Second, 31 * time.Second} {
		p.d.raxFailedAt = time.Now().Add(-age)
		_, _, err := p.read(t)
		want := []int{1, 2, 2, 3}[i]
		if r, ok := errors.AsType[driver.RetryAfterError](err); !ok || dials != want || i > 0 && r.RetryAfter() < 18*time.Second {
			t.Fatalf("read %d: %v, %d dials, want %d", i, err, dials, want)
		}
	}
}

// The shortcut needs both an answered ping and an unknown app. In
// particular a silent inspector still goes through followStuck.
func TestWebRetryLeavesOtherReadsAlone(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(*fallbackPhone)
	}{
		{"known app", func(p *fallbackPhone) { p.d.knewFront(notesFront, time.Now()) }},
		{"silent inspector", func(p *fallbackPhone) { p.insp.pingErr = errAXDaemon }},
		{"walk", func(p *fallbackPhone) { p.d.noteReadWeb(false, "", time.Now()) }},
		{"lock state unknown", func(p *fallbackPhone) {
			p.d.lockedFn = func(context.Context) (bool, error) { return false, io.EOF }
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := webPhone(notesApp.ID)
			p.d.forgetFront(time.Now())
			p.d.raxErr = nil
			p.d.raxDialFn = func(context.Context, time.Duration) (*raxSession, error) {
				return nil, errRAXTimeout
			}
			c.setup(p)
			_, _, err := p.read(t)
			if _, ok := errors.AsType[driver.RetryAfterError](err); ok {
				t.Fatalf("unexpected retry: %v", err)
			}
			p.d.raxFailedAt = time.Now().Add(-15 * time.Second)
			if _, _, held := p.d.raxHeld(false); !held {
				t.Fatal("the read shortened the hold")
			}
		})
	}
}
