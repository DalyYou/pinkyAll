package gateway

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// lockDev is a demo phone whose LockReporter answers what the test says,
// while its screen reads still show the demo's own lock.
type lockDev struct {
	*demo.Device

	mu     sync.Mutex
	asks   int
	answer func(ctx context.Context) (bool, error) // nil: the demo's lock
	keys   []driver.Key                            // the keys pressed (Key)
	during func()                                  // runs once in the next screen read, after it saw the lock
}

func (x *lockDev) Observe(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, error) {
	s, err := x.Device.Observe(ctx, opt)
	x.mu.Lock()
	during := x.during
	x.during = nil
	x.mu.Unlock()
	if during != nil {
		during()
	}
	return s, err
}

func (x *lockDev) duringRead(f func()) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.during = f
}

func (x *lockDev) Key(ctx context.Context, k driver.Key) error {
	x.mu.Lock()
	x.keys = append(x.keys, k)
	x.mu.Unlock()
	return x.Device.Key(ctx, k)
}

func (x *lockDev) keysPressed() []driver.Key {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]driver.Key(nil), x.keys...)
}

func (x *lockDev) Locked(ctx context.Context) (bool, error) {
	x.mu.Lock()
	x.asks++
	answer := x.answer
	x.mu.Unlock()
	if answer == nil {
		return x.Device.Locked(ctx)
	}
	return answer(ctx)
}

func (x *lockDev) setAnswer(f func(ctx context.Context) (bool, error)) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.answer, x.asks = f, 0
}

func (x *lockDev) askCount() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.asks
}

type lockDevProvider struct {
	*demo.Provider
	x *lockDev
}

func (p lockDevProvider) Open(context.Context, string) (driver.Device, error) { return p.x, nil }

// newLockGateway runs a gateway that never polls the lock state on its
// own, so only reads and actions learn it.
func newLockGateway(t *testing.T) (*Gateway, *lockDev) {
	t.Helper()
	x := &lockDev{Device: demo.NewDevice("pixel", "Pixel 9", driver.Android)}
	g, err := New(Options{
		Providers: []driver.Provider{lockDevProvider{demo.NewProvider(driver.Android, x.Device), x}},
		Policy:    testPolicy(t), TrustNewAgents: true, DataDir: t.TempDir(), NoScreenshots: true,
		ApprovalTimeout: 3 * time.Second, MaxBlock: 2 * time.Second, SettleMax: 200 * time.Millisecond,
		PollInterval: 5 * time.Millisecond, DiscoverEvery: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	return g, x
}

// lockedThenCached locks the phone and lets an action learn it, so the
// gateway's cached state says locked.
func lockedThenCached(t *testing.T, g *Gateway, x *lockDev, s *Session, r int) {
	t.Helper()
	x.SetLocked(true)
	mustStatus(t, tap(s, r), StatusLocked)
	if !cachedLocked(g) {
		t.Fatal("the gateway did not record the lock")
	}
}

// cachedLocked reports the gateway's cached lock state of the phone.
func cachedLocked(g *Gateway) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.devices["pixel"].locked
}

// TestActionRightAfterOutsideUnlock unlocks the phone outside Pinky (a
// script, or the person) between two actions: the next action goes ahead
// at once, without waiting for the lock poll to notice.
func TestActionRightAfterOutsideUnlock(t *testing.T) {
	g, x := newLockGateway(t)
	s, first := connect(t, g, "Lunch")
	dinely := ref(t, first, "Dinely")
	lockedThenCached(t, g, x, s, dinely)
	x.SetLocked(false) // unlocked by a script; no poll runs
	res := tap(s, dinely)
	if res.IsError() || res.Status == StatusLocked {
		t.Fatalf("an action right after an outside unlock: %+v", res)
	}
	if cachedLocked(g) {
		t.Fatal("the gateway still records the phone locked")
	}
}

// TestFreshLockReadKeepsLockedPhoneLocked: the fresh read never lets an
// action through on a phone it cannot positively see unlocked.
func TestFreshLockReadKeepsLockedPhoneLocked(t *testing.T) {
	saved := freshLockTimeout
	freshLockTimeout = 100 * time.Millisecond
	t.Cleanup(func() { freshLockTimeout = saved })

	cases := []struct {
		name   string
		answer func(*Gateway) func(ctx context.Context) (bool, error)
	}{
		{"says locked", func(*Gateway) func(context.Context) (bool, error) {
			return func(context.Context) (bool, error) { return true, nil }
		}},
		{"read fails", func(*Gateway) func(context.Context) (bool, error) {
			return func(context.Context) (bool, error) { return false, errors.New("dumpsys failed") }
		}},
		{"read times out", func(*Gateway) func(context.Context) (bool, error) {
			return func(ctx context.Context) (bool, error) {
				<-ctx.Done()
				return false, ctx.Err()
			}
		}},
		{"locked again meanwhile", func(g *Gateway) func(context.Context) (bool, error) {
			// The poll records locked while the fresh read was out, and
			// the read answers unlocked: nothing tells which came last.
			return func(context.Context) (bool, error) {
				g.mu.Lock()
				d := g.devices["pixel"]
				g.mu.Unlock()
				g.setLocked(d, true)
				return false, nil
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, x := newLockGateway(t)
			s, first := connect(t, g, "Lunch")
			dinely := ref(t, first, "Dinely")
			lockedThenCached(t, g, x, s, dinely)
			// The screen reads would show it unlocked; only the lock read
			// decides, and it does not say unlocked.
			x.SetLocked(false)
			x.setAnswer(tc.answer(g))
			start := time.Now()
			mustStatus(t, tap(s, dinely), StatusLocked)
			if x.askCount() != 1 {
				t.Fatalf("the lock was read %d times, want once", x.askCount())
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Fatalf("the refusal took %s", took)
			}
		})
	}
}

// TestFreshLockReadOnlyWhenCachedLocked: an action on a phone the gateway
// sees unlocked does not ask for the lock state.
func TestFreshLockReadOnlyWhenCachedLocked(t *testing.T) {
	g, x := newLockGateway(t)
	s, first := connect(t, g, "Lunch")
	x.setAnswer(nil)
	res := tap(s, ref(t, first, "Dinely"))
	if res.IsError() || res.Status == StatusLocked {
		t.Fatalf("tap: %+v", res)
	}
	if n := x.askCount(); n != 0 {
		t.Fatalf("an action on an unlocked phone read the lock %d times", n)
	}
}

// The lock poll drops an answer older than a state recorded while the phone
// answered: the phone was unlocked, or locked, meanwhile.
func TestLockPollDropsAStaleAnswer(t *testing.T) {
	g, x := newLockGateway(t)
	g.mu.Lock()
	d := g.devices["pixel"]
	g.mu.Unlock()
	for _, now := range []bool{false, true} {
		g.setLocked(d, !now)
		x.setAnswer(func(context.Context) (bool, error) {
			g.setLocked(d, now)
			return !now, nil
		})
		g.checkLock(t.Context(), d)
		if cachedLocked(g) != now {
			t.Errorf("the old answer locked=%v replaced the state recorded after it", !now)
		}
		// With nothing recorded meanwhile, the answer counts.
		x.setAnswer(func(context.Context) (bool, error) { return !now, nil })
		g.checkLock(t.Context(), d)
		if cachedLocked(g) == now {
			t.Errorf("the next answer, locked=%v, was dropped", !now)
		}
	}
}

// overlapPoll makes the next lock read a poll's, asked before the caller's
// own: it answers old only once the caller's read is out, which answers now.
// It returns once the poll has asked; wait returns once the poll is done.
func overlapPoll(t *testing.T, g *Gateway, x *lockDev, old, now bool) (wait func()) {
	t.Helper()
	g.mu.Lock()
	d := g.devices["pixel"]
	g.mu.Unlock()
	asked, answer, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	x.setAnswer(func(context.Context) (bool, error) {
		close(asked)
		<-answer
		return old, nil
	})
	go func() {
		defer close(done)
		g.checkLock(context.Background(), d)
	}()
	<-asked
	var once sync.Once
	x.setAnswer(func(context.Context) (bool, error) {
		once.Do(func() { close(answer) })
		<-done
		return now, nil
	})
	return func() { <-done }
}

// A poll's older answer that lands while a newer question is out does not
// cost the newer one its answer.
func TestNewerLockAnswerCounts(t *testing.T) {
	for _, now := range []bool{false, true} {
		g, x := newLockGateway(t)
		g.mu.Lock()
		d := g.devices["pixel"]
		g.mu.Unlock()
		wait := overlapPoll(t, g, x, !now, now)
		g.checkLock(t.Context(), d)
		wait()
		if cachedLocked(g) != now {
			t.Errorf("the newer answer, locked=%v, was dropped for the poll's older one", now)
		}
	}
}

// TestUnlockBeatsAnOlderPoll: a poll that asked before Unlock from the
// computer, and answers after it, does not leave the phone shown as locked,
// even when the read after the unlock fails.
func TestUnlockBeatsAnOlderPoll(t *testing.T) {
	for _, fails := range []bool{false, true} {
		g, x := newLockGateway(t)
		g.opt.PIN = func(context.Context, string) (string, error) { return demo.PIN, nil }
		g.mu.Lock()
		d := g.devices["pixel"]
		g.mu.Unlock()
		x.SetLocked(true)
		g.setLocked(d, true)
		asked, answer, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
		x.setAnswer(func(context.Context) (bool, error) {
			close(asked)
			<-answer
			return true, nil
		})
		go func() {
			defer close(done)
			g.checkLock(context.Background(), d)
		}()
		<-asked
		var once sync.Once
		x.setAnswer(func(ctx context.Context) (bool, error) {
			locked, err := x.Device.Locked(ctx)
			if err != nil || locked {
				return locked, err // before the PIN is entered
			}
			once.Do(func() { close(answer) })
			<-done
			if fails {
				return false, errors.New("dumpsys failed")
			}
			return false, nil
		})
		if err := g.Unlock("pixel"); err != nil {
			t.Fatal(err)
		}
		<-done
		if cachedLocked(g) {
			t.Errorf("read after the unlock fails=%v: the phone still shows as locked", fails)
		}
	}
}

// TestUnlockDuringScreenRead: a screen read that saw the lock screen, and
// ends after the unlock was recorded, does not bring the lock back.
func TestUnlockDuringScreenRead(t *testing.T) {
	reads := map[string]func(*Gateway, *lockDev, *device){
		"observe":  func(g *Gateway, _ *lockDev, d *device) { _, _ = g.observe(context.Background(), d, false) },
		"readLock": func(g *Gateway, x *lockDev, d *device) { g.readLock(context.Background(), d, x) },
	}
	for name, read := range reads {
		t.Run(name, func(t *testing.T) {
			g, x := newLockGateway(t)
			g.mu.Lock()
			d := g.devices["pixel"]
			g.mu.Unlock()
			x.SetLocked(true)
			g.setLocked(d, true)
			x.duringRead(func() {
				x.SetLocked(false)
				g.setLocked(d, false)
			})
			read(g, x, d)
			if cachedLocked(g) {
				t.Error("the read's old answer replaced the unlock")
			}
		})
	}
}

// TestLockSeenByLongRead: a read that saw the lock screen, while a poll asked
// after it began had recorded the phone unlocked, does not lose the lock.
func TestLockSeenByLongRead(t *testing.T) {
	g, x := newLockGateway(t)
	g.mu.Lock()
	d := g.devices["pixel"]
	g.mu.Unlock()
	x.SetLocked(true)
	x.duringRead(func() { g.setLocked(d, false) }) // the poll's, from before the lock
	if _, err := g.observe(t.Context(), d, false); err != nil {
		t.Fatal(err)
	}
	if !cachedLocked(g) {
		t.Error("the lock the read saw was lost")
	}
}

// TestPollAskedAfterFreshRead: a poll asked after an action's fresh lock read
// counts, even when the fresh read's answer is recorded first.
func TestPollAskedAfterFreshRead(t *testing.T) {
	g, x := newLockGateway(t)
	connect(t, g, "Lunch")
	g.mu.Lock()
	d := g.devices["pixel"]
	l := d.lease
	g.mu.Unlock()
	g.setLocked(d, true)
	g.mu.Lock()
	seq := d.lockSeq
	g.mu.Unlock()
	asked, answer, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	x.setAnswer(func(context.Context) (bool, error) {
		x.setAnswer(func(context.Context) (bool, error) {
			close(asked)
			<-answer
			return true, nil // locked again
		})
		go func() {
			defer close(done)
			g.checkLock(context.Background(), d)
		}()
		<-asked
		return false, nil
	})
	if !g.unlockedNow(l, seq) {
		t.Error("the fresh read did not clear the lock")
	}
	close(answer)
	<-done
	if !cachedLocked(g) {
		t.Error("the poll's newer answer was dropped for the fresh read's older one")
	}
}

// TestStaleLockedReadAsksBriefly: a screen that is read already does not wait
// long for a phone that does not say whether it is locked.
func TestStaleLockedReadAsksBriefly(t *testing.T) {
	saved := freshLockTimeout
	freshLockTimeout = 100 * time.Millisecond
	t.Cleanup(func() { freshLockTimeout = saved })
	g, x := newLockGateway(t)
	g.mu.Lock()
	d := g.devices["pixel"]
	g.mu.Unlock()
	x.SetLocked(true)
	x.duringRead(func() { g.setLocked(d, false) })
	x.setAnswer(func(ctx context.Context) (bool, error) {
		<-ctx.Done()
		return false, ctx.Err()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s, err := g.observe(ctx, d, false)
	if err != nil || !s.Locked {
		t.Fatalf("the read: %+v, %v", s, err)
	}
	if ctx.Err() != nil {
		t.Error("the lock question took all the time the read had left")
	}
	if n := x.askCount(); n != 1 {
		t.Errorf("the lock was asked for %d times, want once", n)
	}
}

// TestRecordingStartedDuringLockedRead: a recording that starts while a read
// sees the lock screen drops what it holds, though the phone was unlocked
// before the read ended.
func TestRecordingStartedDuringLockedRead(t *testing.T) {
	g, x := newLockGateway(t)
	connect(t, g, "Lunch")
	g.mu.Lock()
	d := g.devices["pixel"]
	g.mu.Unlock()
	x.SetLocked(true)
	g.setLocked(d, true)
	var v *taskVideo
	x.duringRead(func() {
		g.SetRecording(true)
		g.mu.Lock()
		v = d.video
		g.mu.Unlock()
		x.SetLocked(false)
		g.setLocked(d, false)
	})
	if _, err := g.observe(t.Context(), d, false); err != nil {
		t.Fatal(err)
	}
	if v == nil {
		t.Fatal("no recording started")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.paused {
		t.Error("the recording keeps what it got while the lock screen showed")
	}
}
