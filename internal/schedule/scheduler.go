package schedule

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// ErrClosed is returned when a task is started on a closed Scheduler.
var ErrClosed = errors.New("schedule: scheduler is closed")

// Host runs scheduled tasks: desktop Pinky or Pinky on the phone.
type Host interface {
	// Check says whether the schedule's phone can take its task now: ""
	// when it can, or why not, one of the Skip constants. SkipBusy and
	// SkipInUse wait (Scheduler.Wait) before the time is skipped, and
	// SkipOffline waits less (Scheduler.Connect); the others skip it at
	// once.
	Check(s Schedule) string
	// Run does the schedule's task and returns r with how it ended (End,
	// Summary, Met and what it used). It blocks until the task ends, or
	// until ctx does.
	Run(ctx context.Context, s Schedule, r Run) Run
	// Report hears each run that ended or was skipped, as recorded; the
	// host tells the person when r.Notify is set.
	Report(s Schedule, r Run)
}

// Defaults of a Scheduler.
const (
	// DefaultGrace: a time due longer ago than this, while Pinky was not
	// running or the computer slept, is not run late but reported missed.
	DefaultGrace = 30 * time.Minute
	// DefaultWait: a time due while the phone is busy or in the person's
	// hands waits this long for it, from when Pinky finds it due, then is
	// skipped.
	DefaultWait = 15 * time.Minute
	// DefaultConnect: a time due while the phone is not connected waits
	// this long for it, as Pinky may be connecting to it: after Pinky
	// starts or the computer wakes, when late times are found, or after a
	// drop on Wi-Fi. A phone that is away is told of soon, so that the
	// person can still connect it and run the task.
	DefaultConnect = 3 * time.Minute
	// retry is how soon a time that waits is looked at again.
	retry = time.Minute
)

// Scheduler runs a Store's schedules through a Host, one task at a time.
type Scheduler struct {
	Store   *Store
	Grace   time.Duration
	Wait    time.Duration
	Connect time.Duration
	Log     *slog.Logger // nil: none

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	closed  bool
	running string          // the schedule whose task runs
	waits   map[string]wait // by schedule, the due times that wait for the phone or the running task
	ended   []func()
}

// wait is a due time that waits, and since when: later than it was due when
// Pinky was not running then, or the computer slept. away is since when the
// phone has not been connected; zero while it is.
type wait struct{ due, since, away time.Time }

// New returns a Scheduler for st.
func New(st *Store) *Scheduler {
	ctx, cancel := context.WithCancel(context.Background())
	return &Scheduler{Store: st, Grace: DefaultGrace, Wait: DefaultWait, Connect: DefaultConnect, ctx: ctx, cancel: cancel}
}

// OnEnded calls f, from any goroutine, when a scheduled task ends: a time
// that waited for it may run now.
func (sc *Scheduler) OnEnded(f func()) {
	sc.mu.Lock()
	sc.ended = append(sc.ended, f)
	sc.mu.Unlock()
}

// Running returns the schedule whose task runs.
func (sc *Scheduler) Running() (string, bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.running, sc.running != ""
}

// Tick handles the times due at now: it reports those missed while Pinky
// was not running, skips those the phone cannot take, and starts the task
// of one in the background. It returns when to tick again: the next time
// due, or soon while a time waits; zero when nothing is due again.
func (sc *Scheduler) Tick(now time.Time, h Host) time.Time {
	sc.mu.Lock()
	if sc.closed {
		sc.mu.Unlock()
		return time.Time{}
	}
	before := sc.waits
	sc.mu.Unlock()
	waits := map[string]wait{}
	for _, d := range sc.Store.dueAt(now) {
		s := d.s
		// A time Pinky has been waiting with is late by its wait alone.
		w, ok := before[s.ID]
		ok = ok && w.due.Equal(d.at)
		late := now.Sub(d.at)
		if ok {
			late = now.Sub(w.since)
		} else {
			w = wait{due: d.at, since: now}
		}
		skip := func(why string) {
			r := Run{Due: d.at, Missed: d.missed, End: Skipped, Reason: why, Ended: now}
			if got, rec, err := sc.Store.finish(s, r); err == nil {
				h.Report(got, rec)
			} else {
				// Keep an existing wait on retry. Starting a new one here
				// would give a missed time a fresh grace period.
				if ok && !errors.Is(err, errNotDue) && !errors.Is(err, ErrNotFound) {
					waits[s.ID] = w
				}
				sc.unsaved(s, err)
			}
		}
		if late > sc.Grace {
			skip(SkipNotRunning)
			continue
		}
		sc.mu.Lock()
		busy := sc.running != ""
		sc.mu.Unlock()
		if busy {
			// Another schedule's task runs, which is the phone being busy
			// (SkipBusy): the time waits for it, as one Host.Check says is
			// busy waits, and is skipped with that reason after Wait. It is
			// not one Pinky was not running for: the person is told of a
			// skip as one (the skip reasons in docs/notes/schedules.md), and
			// Pinky ran.
			if now.Sub(w.since) < sc.Wait {
				// Nobody looked at the phone: how long it has been away
				// counts anew.
				w.away = time.Time{}
				waits[s.ID] = w
				continue
			}
			skip(SkipBusy)
			continue
		}
		why := h.Check(s)
		if why != SkipOffline {
			w.away = time.Time{}
		} else if w.away.IsZero() {
			w.away = now
		}
		switch {
		case why == "":
			if err := sc.start(h, s, Run{Due: d.at, Missed: d.missed}, now); err != nil {
				// Still due when the start could not be saved: the next
				// tick tries again, and knows how long this one waited.
				waits[s.ID] = w
				sc.unsaved(s, err)
			}
		case (why == SkipBusy || why == SkipInUse || why == SkipOffline && now.Sub(w.away) < sc.Connect) && now.Sub(w.since) < sc.Wait:
			waits[s.ID] = w
		default:
			skip(why)
		}
	}
	sc.mu.Lock()
	sc.waits = waits
	sc.mu.Unlock()
	return sc.NextTick(now)
}

// NextTick is when Tick should run next after now; zero when nothing is
// due again.
func (sc *Scheduler) NextTick(now time.Time) time.Time {
	next := sc.Store.NextDue(now)
	sc.mu.Lock()
	waiting := len(sc.waits) > 0
	sc.mu.Unlock()
	soon := now.Add(retry)
	// A time still due after Tick waits for the phone or the running
	// task: look again soon, not at once.
	if !next.IsZero() && !next.After(now) {
		next = soon
	}
	if waiting && (next.IsZero() || soon.Before(next)) {
		next = soon
	}
	return next
}

// RunNow runs a schedule's task at once, as the person asked: whatever its
// times, paused or not. The person is there, so it is not told of the
// result (Run.Manual).
func (sc *Scheduler) RunNow(id string, now time.Time, h Host) error {
	s, ok := sc.Store.Get(id)
	if !ok {
		return ErrNotFound
	}
	return sc.start(h, s, Run{Due: now, Manual: true}, now)
}

// start runs a schedule's task in the background.
func (sc *Scheduler) start(h Host, s Schedule, r Run, now time.Time) error {
	sc.mu.Lock()
	if sc.closed {
		sc.mu.Unlock()
		return ErrClosed
	}
	if sc.running != "" {
		sc.mu.Unlock()
		return ErrRunning
	}
	sc.running = s.ID
	sc.wg.Add(1)
	sc.mu.Unlock()
	r.Started, r.End = now, Running
	if err := sc.Store.begin(s.ID, r); err != nil {
		sc.mu.Lock()
		sc.running = ""
		sc.mu.Unlock()
		sc.wg.Done()
		return err
	}
	go func() {
		defer sc.wg.Done()
		out := h.Run(sc.ctx, s, r)
		out.Due, out.Manual, out.Missed = r.Due, r.Manual, r.Missed
		if out.Started.IsZero() {
			out.Started = r.Started
		}
		if out.Ended.IsZero() {
			out.Ended = time.Now()
		}
		if out.End == "" || out.End == Running {
			out.End = "error"
		}
		sc.mu.Lock()
		sc.running = ""
		sc.mu.Unlock()
		if got, rec, err := sc.Store.finish(s, out); err == nil {
			h.Report(got, rec)
		} else {
			sc.unsaved(s, err)
		}
		sc.mu.Lock()
		fs := sc.ended
		sc.mu.Unlock()
		for _, f := range fs {
			f()
		}
	}()
	return nil
}

// unsaved logs a start or an end that could not be saved, which the person
// hears nothing of. A schedule deleted, changed or started meanwhile is no
// failure.
func (sc *Scheduler) unsaved(s Schedule, err error) {
	if sc.Log == nil || errors.Is(err, ErrNotFound) || errors.Is(err, errNotDue) || errors.Is(err, ErrClosed) || errors.Is(err, ErrRunning) {
		return
	}
	sc.Log.Warn("schedules: could not save a run", "schedule", s.ID, "err", err)
}

// Close stops the running task and waits for it to end.
func (sc *Scheduler) Close() {
	sc.mu.Lock()
	sc.closed = true
	sc.mu.Unlock()
	sc.cancel()
	sc.wg.Wait()
}

// Loop ticks until Close: at each time due, at least every minute (the
// computer may sleep, or its clock change), and after each change of the
// schedules or end of a task. Desktop Pinky runs it; Pinky on Android
// ticks when the app's alarm wakes it instead.
func (sc *Scheduler) Loop(h Host) {
	sc.mu.Lock()
	if sc.closed {
		sc.mu.Unlock()
		return
	}
	sc.wg.Add(1)
	sc.mu.Unlock()
	wake := make(chan struct{}, 1)
	poke := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	sc.Store.OnChange(poke)
	sc.OnEnded(poke)
	go func() {
		defer sc.wg.Done()
		for {
			now := time.Now()
			wait := time.Minute
			if next := sc.Tick(now, h); !next.IsZero() && next.Sub(now) < wait {
				wait = max(next.Sub(now), time.Second)
			}
			t := time.NewTimer(wait)
			select {
			case <-sc.ctx.Done():
				t.Stop()
				return
			case <-wake:
			case <-t.C:
			}
			t.Stop()
		}
	}()
}
