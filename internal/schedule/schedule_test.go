package schedule

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var shanghai = mustZone("Asia/Shanghai")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

func at(loc *time.Location, s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		panic(err)
	}
	return t
}

func TestParseTimes(t *testing.T) {
	got, err := ParseTimes("20:00, 8:00，12:30 8 8:00")
	if err != nil || !slices.Equal(got, []string{"08:00", "12:30", "20:00"}) {
		t.Fatalf("ParseTimes = %v, %v", got, err)
	}
	for _, bad := range []string{"24:00", "8:60", "noon", "8:5:1", "-1"} {
		if _, err := ParseTimes(bad); !errors.Is(err, ErrTime) {
			t.Errorf("ParseTimes(%q) = %v, want ErrTime", bad, err)
		}
	}
}

func TestNext(t *testing.T) {
	// Thursday 13 November 2026.
	now := at(shanghai, "2026-11-13 09:00")
	cases := []struct {
		name string
		s    Schedule
		want []string
	}{
		{"daily, several times", Schedule{Repeat: Daily, Times: []string{"08:00", "12:30", "20:00"}},
			[]string{"2026-11-13 12:30", "2026-11-13 20:00", "2026-11-14 08:00"}},
		{"weekdays skip the weekend", Schedule{Repeat: Weekdays, Times: []string{"08:00"}},
			[]string{"2026-11-14 08:00", "2026-11-17 08:00", "2026-11-18 08:00"}[0:0]},
		{"weekly", Schedule{Repeat: Weekly, Times: []string{"09:00"}, Days: []int{1, 5}},
			[]string{"2026-11-16 09:00", "2026-11-20 09:00", "2026-11-23 09:00"}},
		{"interval", Schedule{Repeat: Interval, Times: []string{"08:15"}, Every: 6},
			[]string{"2026-11-13 14:15", "2026-11-13 20:15", "2026-11-14 08:15"}},
		{"once", Schedule{Repeat: Once, Date: "2026-11-14", Times: []string{"07:30"}},
			[]string{"2026-11-14 07:30"}},
		{"once in the past", Schedule{Repeat: Once, Date: "2026-11-13", Times: []string{"08:59"}}, nil},
	}
	cases[1].want = []string{"2026-11-16 08:00", "2026-11-17 08:00", "2026-11-18 08:00"}
	for _, c := range cases {
		got := c.s.Upcoming(now, shanghai, 3)
		var s []string
		for _, g := range got {
			s = append(s, g.In(shanghai).Format("2006-01-02 15:04"))
		}
		if !slices.Equal(s, c.want) {
			t.Errorf("%s: Upcoming = %v, want %v", c.name, s, c.want)
		}
	}
}

func TestNextTimeZone(t *testing.T) {
	ny := mustZone("America/New_York")
	s := Schedule{Repeat: Daily, Times: []string{"08:00"}, Zone: "America/New_York"}
	// 2026-11-01 is the end of daylight saving time in New York.
	got := s.Upcoming(at(ny, "2026-10-31 07:00"), shanghai, 2)
	for _, g := range got {
		if l := g.In(ny); l.Hour() != 8 || l.Minute() != 0 {
			t.Errorf("due at %v, want 08:00 New York time", l)
		}
	}
	if got[1].Sub(got[0]) != 25*time.Hour {
		t.Errorf("across the change of clocks: %v apart, want 25h", got[1].Sub(got[0]))
	}
	// An empty zone is the host's.
	s.Zone = ""
	if n, _ := s.Next(at(shanghai, "2026-11-13 07:00"), shanghai); !n.Equal(at(shanghai, "2026-11-13 08:00")) {
		t.Errorf("Next in the host's zone = %v", n)
	}
}

// A time the clocks skip, as they move forward, is due when they have moved
// past it, not an hour before it.
func TestNextSkippedByTheClocks(t *testing.T) {
	ny := mustZone("America/New_York")
	// 2027-03-14 is the start of daylight saving time in New York: 2:00
	// becomes 3:00.
	cases := []struct {
		name string
		s    Schedule
		from string
		want []string
	}{
		{"daily", Schedule{Repeat: Daily, Times: []string{"02:30"}}, "2027-03-13 12:00",
			[]string{"2027-03-14 03:30 EDT", "2027-03-15 02:30 EDT"}},
		{"once", Schedule{Repeat: Once, Date: "2027-03-14", Times: []string{"02:30"}}, "2027-03-13 12:00",
			[]string{"2027-03-14 03:30 EDT"}},
		{"skipped before a later time", Schedule{Repeat: Daily, Times: []string{"02:30", "03:15"}}, "2027-03-13 12:00",
			[]string{"2027-03-14 03:15 EDT", "2027-03-14 03:30 EDT", "2027-03-15 02:30 EDT"}},
		{"every hour", Schedule{Repeat: Interval, Every: 1, Times: []string{"00:00"}}, "2027-03-14 00:30",
			[]string{"2027-03-14 01:00 EST", "2027-03-14 03:00 EDT", "2027-03-14 04:00 EDT"}},
	}
	for _, c := range cases {
		var got []string
		for _, g := range c.s.Upcoming(at(ny, c.from), ny, len(c.want)) {
			got = append(got, g.In(ny).Format("2006-01-02 15:04 MST"))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: Upcoming = %v, want %v", c.name, got, c.want)
		}
	}
	// Where the clocks skip midnight, a weekly time stays on its day.
	santiago := mustZone("America/Santiago")
	s := Schedule{Repeat: Weekly, Days: []int{0}, Times: []string{"00:30"}}
	// 2026-09-06, a Sunday, starts at 1:00 in Santiago.
	n, _ := s.Next(at(santiago, "2026-09-05 12:00"), santiago)
	if got := n.In(santiago).Format("Mon 2006-01-02 15:04"); got != "Sun 2026-09-06 01:30" {
		t.Errorf("Sunday 00:30 in Santiago due %s, want Sun 2026-09-06 01:30", got)
	}
	// A one-time schedule on a day where clocks skip midnight stays on its date too.
	onceMorning := Schedule{Task: "Check", Repeat: Once, Date: "2026-09-06", Times: []string{"09:00"}}
	if err := onceMorning.Validate(at(santiago, "2026-09-05 12:00"), santiago); err != nil {
		t.Errorf("Once 2026-09-06 09:00 in Santiago Validate = %v, want nil", err)
	}
	if n, ok := onceMorning.Next(at(santiago, "2026-09-04 12:00"), santiago); !ok || n.In(santiago).Format("2006-01-02 15:04") != "2026-09-06 09:00" {
		t.Errorf("Once 2026-09-06 09:00 in Santiago due %v (ok=%v), want 2026-09-06 09:00", n.In(santiago), ok)
	}
	onceSkipped := Schedule{Repeat: Once, Date: "2026-09-06", Times: []string{"00:30"}}
	if n, ok := onceSkipped.Next(at(santiago, "2026-09-05 12:00"), santiago); !ok || n.In(santiago).Format("Mon 2006-01-02 15:04") != "Sun 2026-09-06 01:30" {
		t.Errorf("Once 2026-09-06 00:30 in Santiago due %v (ok=%v), want Sun 2026-09-06 01:30", n.In(santiago), ok)
	}
}

func TestValidate(t *testing.T) {
	now := at(shanghai, "2026-11-13 09:00")
	ok := Schedule{Task: "Check the weather", Repeat: Daily, Times: []string{"08:00"}}
	if err := ok.Validate(now, shanghai); err != nil {
		t.Fatalf("Validate = %v", err)
	}
	cases := []struct {
		change func(*Schedule)
		want   error
	}{
		{func(s *Schedule) { s.Task = "" }, ErrNoTask},
		{func(s *Schedule) { s.Repeat = "monthly" }, ErrRepeat},
		{func(s *Schedule) { s.Times = nil }, ErrNoTime},
		{func(s *Schedule) { s.Times = []string{"25:00"} }, ErrTime},
		{func(s *Schedule) { s.Repeat = Weekly }, ErrNoDays},
		{func(s *Schedule) { s.Repeat, s.Every = Interval, 5 }, ErrInterval},
		{func(s *Schedule) { s.Zone = "Mars/Olympus" }, ErrZone},
		{func(s *Schedule) { s.Repeat, s.Date = Once, "2026-11-13" }, ErrPast},
		{func(s *Schedule) { s.Repeat, s.Date = Once, "13/11/2026" }, ErrDate},
		{func(s *Schedule) { s.Cooldown = -1 }, ErrCooldown},
	}
	for i, c := range cases {
		s := ok
		c.change(&s)
		if err := s.Validate(now, shanghai); !errors.Is(err, c.want) {
			t.Errorf("case %d: Validate = %v, want %v", i, err, c.want)
		}
	}
}

func TestIsPayment(t *testing.T) {
	for _, r := range []string{"Payments", "支付", "Purchases"} {
		if !IsPayment(r) {
			t.Errorf("IsPayment(%q) = false", r)
		}
	}
	for _, r := range []string{"Commits", "Send messages", "Every action", ""} {
		if IsPayment(r) {
			t.Errorf("IsPayment(%q) = true", r)
		}
	}
}

// host is a fake Host.
type host struct {
	mu      sync.Mutex
	check   string
	run     func(Schedule, Run) Run
	ran     []Run
	reports []Run
	done    chan struct{}
}

func newHost() *host { return &host{done: make(chan struct{}, 10)} }

func (h *host) Check(Schedule) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.check
}

func (h *host) Run(ctx context.Context, s Schedule, r Run) Run {
	h.mu.Lock()
	h.ran = append(h.ran, r)
	f := h.run
	h.mu.Unlock()
	if f != nil {
		return f(s, r)
	}
	r.End, r.Summary = "done", "Did it."
	return r
}

func (h *host) Report(s Schedule, r Run) {
	h.mu.Lock()
	h.reports = append(h.reports, r)
	h.mu.Unlock()
	if r.End != Skipped {
		h.done <- struct{}{}
	}
}

func (h *host) last() Run {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.reports[len(h.reports)-1]
}

func (h *host) wait(t *testing.T) {
	t.Helper()
	select {
	case <-h.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not end")
	}
}

func newStore(t *testing.T) *Store {
	st, err := Open(filepath.Join(t.TempDir(), "schedules.json"))
	if err != nil {
		t.Fatal(err)
	}
	st.SetLocal(shanghai)
	return st
}

func TestTick(t *testing.T) {
	st := newStore(t)
	sc := New(st)
	defer sc.Close()
	h := newHost()
	created := at(shanghai, "2026-11-13 07:00")
	s, err := st.Save(Schedule{Task: "Check the weather", Repeat: Daily, Times: []string{"08:00", "20:00"}}, created)
	if err != nil {
		t.Fatal(err)
	}
	if next := sc.Tick(at(shanghai, "2026-11-13 07:59"), h); !next.Equal(at(shanghai, "2026-11-13 08:00")) {
		t.Fatalf("before its time: next tick %v", next)
	}
	if len(h.ran) != 0 {
		t.Fatal("ran before its time")
	}

	// At 08:00 it runs and the person is told.
	next := sc.Tick(at(shanghai, "2026-11-13 08:00"), h)
	h.wait(t)
	if !next.Equal(at(shanghai, "2026-11-13 20:00")) {
		t.Errorf("after the run: next tick %v", next)
	}
	if r := h.last(); r.End != "done" || !r.Notify || !r.Due.Equal(at(shanghai, "2026-11-13 08:00")) {
		t.Errorf("run = %+v", r)
	}

	// Locked at 20:00: skipped at once, and the person is told.
	h.check = SkipLocked
	sc.Tick(at(shanghai, "2026-11-13 20:00"), h)
	if r := h.last(); r.End != Skipped || r.Reason != SkipLocked || !r.Notify {
		t.Errorf("locked: %+v", r)
	}

	// Busy at 08:00 the next day: it waits, then is skipped.
	h.check = SkipBusy
	if next := sc.Tick(at(shanghai, "2026-11-14 08:00"), h); !next.Equal(at(shanghai, "2026-11-14 08:01")) {
		t.Errorf("waiting: next tick %v", next)
	}
	if n := len(h.reports); n != 2 {
		t.Fatalf("waiting reported something: %d reports", n)
	}
	sc.Tick(at(shanghai, "2026-11-14 08:16"), h)
	if r := h.last(); r.End != Skipped || r.Reason != SkipBusy {
		t.Errorf("busy too long: %+v", r)
	}

	// Pinky did not run for two days: one missed run for the four times
	// (the last, and three before it), not a storm.
	h.check = ""
	sc.Tick(at(shanghai, "2026-11-16 09:00"), h)
	if r := h.last(); r.End != Skipped || r.Reason != SkipNotRunning || r.Missed != 3 {
		t.Errorf("missed: %+v", r)
	}
	if len(h.ran) != 1 {
		t.Errorf("ran %d times, want 1", len(h.ran))
	}
	got, _ := st.Get(s.ID)
	if len(got.Runs) != 4 || got.Runs[0].Reason != SkipNotRunning {
		t.Errorf("runs = %+v", got.Runs)
	}

	// Paused, it does not run; resumed, not what was due meanwhile.
	st.SetPaused(s.ID, true, at(shanghai, "2026-11-16 09:00"))
	sc.Tick(at(shanghai, "2026-11-16 20:05"), h)
	st.SetPaused(s.ID, false, at(shanghai, "2026-11-16 21:00"))
	sc.Tick(at(shanghai, "2026-11-16 21:00"), h)
	if len(h.ran) != 1 || len(h.reports) != 4 {
		t.Errorf("paused: %d runs, %d reports", len(h.ran), len(h.reports))
	}
}

func TestCondition(t *testing.T) {
	st := newStore(t)
	sc := New(st)
	defer sc.Close()
	h := newHost()
	met := true
	h.run = func(s Schedule, r Run) Run {
		r.End, r.Summary, r.Met = "done", "Rain at 3 pm.", &met
		return r
	}
	s, _ := st.Save(Schedule{Task: "Check the weather", Condition: "it will rain", Cooldown: 24 * 60,
		Repeat: Interval, Times: []string{"08:00"}, Every: 4}, at(shanghai, "2026-11-13 07:00"))

	sc.Tick(at(shanghai, "2026-11-13 08:00"), h)
	h.wait(t)
	if r := h.last(); !r.Notify {
		t.Errorf("the condition held: not told: %+v", r)
	}
	// Held again within the cooldown: not told again.
	sc.Tick(at(shanghai, "2026-11-13 12:00"), h)
	h.wait(t)
	if r := h.last(); r.Notify {
		t.Errorf("within the cooldown: told again")
	}
	// It did not hold: not told.
	met = false
	sc.Tick(at(shanghai, "2026-11-13 16:00"), h)
	h.wait(t)
	if r := h.last(); r.Notify {
		t.Errorf("did not hold: told")
	}
	got, _ := st.Get(s.ID)
	if got.LastMet == nil || !got.LastMet.Due.Equal(at(shanghai, "2026-11-13 12:00")) {
		t.Errorf("LastMet = %+v", got.LastMet)
	}
	if d := got.LastDone(); d == nil || !d.Due.Equal(at(shanghai, "2026-11-13 16:00")) {
		t.Errorf("LastDone = %+v", d)
	}
	// A day later, held: told again.
	met = true
	sc.Tick(at(shanghai, "2026-11-14 08:00"), h)
	h.wait(t)
	if r := h.last(); !r.Notify {
		t.Errorf("after the cooldown: not told")
	}
	// Run now: the person is there, so not told.
	if err := sc.RunNow(s.ID, at(shanghai, "2026-11-14 09:00"), h); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	if r := h.last(); r.Notify || !r.Manual {
		t.Errorf("run now: %+v", r)
	}
}

func TestConditionChangedDuringRun(t *testing.T) {
	st := newStore(t)
	sc := New(st)
	defer sc.Close()
	h := newHost()
	now := at(shanghai, "2026-11-13 08:00")
	s, err := st.Save(Schedule{Task: "Weather", Condition: "rain", Cooldown: 24 * 60,
		Repeat: Daily, Times: []string{"08:00", "09:00", "10:00"}}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	started, release := make(chan struct{}), make(chan struct{})
	h.run = func(s Schedule, r Run) Run {
		if r.Due.Equal(now) {
			close(started)
			<-release
		}
		met := true
		r.End, r.Met, r.Summary, r.Ended = "done", &met, s.Condition, r.Due.Add(2*time.Minute)
		return r
	}
	sc.Tick(now, h)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("run did not start")
	}
	s.Condition = "snow"
	_, err = st.Save(s, now.Add(time.Minute))
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	got, _ := st.Get(s.ID)
	if len(got.Runs) != 1 || got.Runs[0].Summary != "rain" || got.Runs[0].End != "done" {
		t.Fatalf("lost the old result: %+v", got.Runs)
	}
	if got.LastMet != nil || !got.Notified.IsZero() {
		t.Errorf("old condition carried over: LastMet=%v Notified=%v", got.LastMet, got.Notified)
	}
	sc.Tick(now.Add(time.Hour), h)
	h.wait(t)
	if !h.last().Notify {
		t.Error("first snow report suppressed")
	}
	sc.Tick(now.Add(2*time.Hour), h)
	h.wait(t)
	if h.last().Notify {
		t.Error("snow reported twice within cooldown")
	}
}

func TestFinishAfterRemovingCondition(t *testing.T) {
	st := newStore(t)
	now := at(shanghai, "2026-11-13 08:00")
	s, err := st.Save(Schedule{Task: "Weather", Condition: "rain", Repeat: Daily, Times: []string{"08:00"}}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	edited := s
	edited.Condition = ""
	if _, err := st.Save(edited, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	met := false
	report, r, err := st.finish(s, Run{Due: now, End: "done", Met: &met})
	if err != nil {
		t.Fatal(err)
	}
	if report.Condition != "rain" || r.Notify {
		t.Fatalf("unmet condition: report %q, notify %v", report.Condition, r.Notify)
	}
}

// "At most once a day" at 8:00 every day tells every day, also when the
// clocks move forward in between and the two are 23 hours apart.
func TestCooldownAcrossAClockChange(t *testing.T) {
	ny := mustZone("America/New_York")
	for _, c := range []struct {
		name, from, to string
		cooldown       int
		want           bool
	}{
		{"a day, clocks forward", "2026-03-07 08:00", "2026-03-08 08:00", 24 * 60, true},
		{"a day, clocks back", "2026-10-31 08:00", "2026-11-01 08:00", 24 * 60, true},
		{"earlier the next day, clocks forward", "2026-03-07 08:00", "2026-03-08 07:00", 24 * 60, false},
		{"before the skipped hour", "2026-03-07 02:30", "2026-03-08 01:45", 24 * 60, false},
		{"at the shifted time", "2026-03-07 02:30", "2026-03-08 03:30", 24 * 60, true},
		{"after a shifted run", "2026-03-08 03:30", "2026-03-09 02:30", 24 * 60, false},
		{"half an hour, clocks forward", "2026-03-08 01:45", "2026-03-08 03:15", 60, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := newStore(t)
			s, err := st.Save(Schedule{Task: "Check the weather", Condition: "it will rain", Cooldown: c.cooldown,
				Repeat: Daily, Times: []string{"08:00"}, Zone: "America/New_York"}, at(ny, "2026-01-01 00:00"))
			if err != nil {
				t.Fatal(err)
			}
			met := true
			if _, r, err := st.finish(s, Run{Due: at(ny, c.from), End: "done", Met: &met}); err != nil || !r.Notify {
				t.Fatalf("the first time: %+v, %v", r, err)
			}
			if _, r, err := st.finish(s, Run{Due: at(ny, c.to), End: "done", Met: &met}); err != nil || r.Notify != c.want {
				t.Errorf("told = %v, %v, want %v", r.Notify, err, c.want)
			}
		})
	}
}

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedules.json")
	st, _ := Open(path)
	now := at(shanghai, "2026-11-13 09:00")
	if _, err := st.Save(Schedule{Task: " ", Repeat: Daily, Times: []string{"8:00"}}, now); !errors.Is(err, ErrNoTask) {
		t.Errorf("empty task: %v", err)
	}
	s, err := st.Save(Schedule{Task: "Look at the news", Repeat: Weekly, Days: []int{5, 1, 5}, Times: []string{"20:00", "8:00"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Days, []int{1, 5}) || !slices.Equal(s.Times, []string{"08:00", "20:00"}) {
		t.Errorf("not normalized: %+v", s)
	}
	// A run left running when Pinky stopped reads as interrupted.
	due := now.Add(11 * time.Hour)
	if err := st.begin(s.ID, Run{Due: due, End: Running, Started: due}); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := st2.Get(s.ID)
	if !ok || got.Runs[0].Reason != Interrupted || got.Runs[0].End != "error" {
		t.Errorf("reopened: %+v", got)
	}
	// Ten runs at most.
	for i := range 12 {
		st2.finish(s, Run{Due: now.Add(time.Duration(i) * time.Minute), End: "done"})
	}
	got, _ = st2.Get(s.ID)
	if len(got.Runs) != MaxRuns {
		t.Errorf("%d runs kept", len(got.Runs))
	}
	if err := st2.Delete(s.ID); err != nil || len(st2.List()) != 0 {
		t.Errorf("Delete: %v, %d left", err, len(st2.List()))
	}
}

// TestTickWaitsForAnotherSchedule: a time due while another schedule's task
// runs waits for it, as a time the phone is busy with does, and is skipped
// as busy after DefaultWait. It is not told as a time Pinky was not running
// for: Pinky was (docs/notes/schedules.md, the skip reasons).
func TestTickWaitsForAnotherSchedule(t *testing.T) {
	st := newStore(t)
	sc := New(st)
	defer sc.Close()
	h := newHost()
	release := make(chan struct{})
	defer close(release)
	h.run = func(s Schedule, r Run) Run {
		<-release // the first schedule's task runs on
		r.End = "done"
		return r
	}
	created := at(shanghai, "2026-11-13 06:00")
	if _, err := st.Save(Schedule{Task: "A long one", Repeat: Once, Date: "2026-11-13", Times: []string{"08:00"}}, created); err != nil {
		t.Fatal(err)
	}
	second, err := st.Save(Schedule{Task: "The next one", Repeat: Once, Date: "2026-11-13", Times: []string{"08:05"}}, created)
	if err != nil {
		t.Fatal(err)
	}
	sc.Tick(at(shanghai, "2026-11-13 08:00"), h) // the first starts, and runs on
	sc.Tick(at(shanghai, "2026-11-13 08:05"), h) // the second is due while it runs
	if n := len(h.reports); n != 0 {
		t.Fatalf("the second was reported while the first ran: %+v", h.reports)
	}
	// Past DefaultWait the second is skipped, as busy.
	sc.Tick(at(shanghai, "2026-11-13 08:21"), h)
	if n := len(h.reports); n != 1 {
		t.Fatalf("%d reports after the wait, want the skipped second", n)
	}
	if r := h.last(); r.End != Skipped || r.Reason != SkipBusy {
		t.Errorf("after the wait: %+v", r)
	}
	if got, _ := st.Get(second.ID); len(got.Runs) != 1 || got.Runs[0].Reason != SkipBusy {
		t.Errorf("the second's runs: %+v", got.Runs)
	}
}

// TestTickWaitsFromWhenItIsFound: Pinky starts, or the computer wakes, when
// two times are past: both are late by less than DefaultGrace, so both run.
// The second waits for the first as long as any time does, from when Pinky
// found it: its 15 minutes were not over before Pinky was there to wait.
func TestTickWaitsFromWhenItIsFound(t *testing.T) {
	setup := func(t *testing.T) (*Scheduler, *Store, *host, string, chan struct{}) {
		st := newStore(t)
		sc := New(st)
		h := newHost()
		release := make(chan struct{})
		h.run = func(s Schedule, r Run) Run {
			if s.Task == "The first" {
				<-release
			}
			r.End = "done"
			return r
		}
		created := at(shanghai, "2026-11-13 06:00")
		if _, err := st.Save(Schedule{Task: "The first", Repeat: Once, Date: "2026-11-13", Times: []string{"08:00"}}, created); err != nil {
			t.Fatal(err)
		}
		second, err := st.Save(Schedule{Task: "The second", Repeat: Once, Date: "2026-11-13", Times: []string{"08:02"}}, created)
		if err != nil {
			t.Fatal(err)
		}
		sc.Tick(at(shanghai, "2026-11-13 08:20"), h) // the first runs late, and the second waits
		if n := len(h.reports); n != 0 {
			t.Fatalf("reported at once: %+v", h.reports)
		}
		return sc, st, h, second.ID, release
	}
	runs := func(st *Store, id string) []Run {
		s, _ := st.Get(id)
		return s.Runs
	}

	t.Run("runs after the first", func(t *testing.T) {
		sc, st, h, second, release := setup(t)
		defer sc.Close()
		close(release)
		h.wait(t)
		// 08:33 is past DefaultGrace, but Pinky has been waiting since 08:20.
		sc.Tick(at(shanghai, "2026-11-13 08:33"), h)
		h.wait(t)
		if r := runs(st, second); len(r) != 1 || r[0].End != "done" {
			t.Errorf("the second's runs: %+v", r)
		}
	})
	t.Run("skipped as busy after the wait", func(t *testing.T) {
		sc, st, h, second, release := setup(t)
		defer sc.Close()
		defer close(release)
		sc.Tick(at(shanghai, "2026-11-13 08:34"), h)
		if r := runs(st, second); len(r) != 0 {
			t.Fatalf("skipped before its 15 minutes: %+v", r)
		}
		sc.Tick(at(shanghai, "2026-11-13 08:35"), h)
		if r := runs(st, second); len(r) != 1 || r[0].Reason != SkipBusy {
			t.Errorf("the second's runs: %+v", r)
		}
	})
	t.Run("missed when the computer slept on", func(t *testing.T) {
		sc, st, h, second, release := setup(t)
		defer sc.Close()
		defer close(release)
		sc.Tick(at(shanghai, "2026-11-13 11:00"), h)
		if r := runs(st, second); len(r) != 1 || r[0].Reason != SkipNotRunning {
			t.Errorf("the second's runs: %+v", r)
		}
	})
	t.Run("the phone is in use", func(t *testing.T) {
		st := newStore(t)
		sc := New(st)
		defer sc.Close()
		h := newHost()
		h.check = SkipInUse
		s, err := st.Save(Schedule{Task: "The only one", Repeat: Once, Date: "2026-11-13", Times: []string{"08:00"}}, at(shanghai, "2026-11-13 06:00"))
		if err != nil {
			t.Fatal(err)
		}
		sc.Tick(at(shanghai, "2026-11-13 08:20"), h)
		if r := runs(st, s.ID); len(r) != 0 {
			t.Fatalf("skipped without a wait: %+v", r)
		}
		h.check = ""
		sc.Tick(at(shanghai, "2026-11-13 08:21"), h)
		h.wait(t)
		if r := runs(st, s.ID); len(r) != 1 || r[0].End != "done" {
			t.Errorf("runs: %+v", r)
		}
	})
}

// TestTickWaitsForThePhoneToConnect: a time due while the phone is away, as
// it is while Pinky connects to it after a start or the computer's wake,
// waits a little for it and is skipped only then.
func TestTickWaitsForThePhoneToConnect(t *testing.T) {
	setup := func(t *testing.T) (*Scheduler, *host, func() []Run) {
		st := newStore(t)
		sc := New(st)
		t.Cleanup(sc.Close)
		h := newHost()
		h.check = SkipOffline
		s, err := st.Save(Schedule{Task: "The only one", Repeat: Once, Date: "2026-11-13", Times: []string{"08:00"}}, at(shanghai, "2026-11-13 06:00"))
		if err != nil {
			t.Fatal(err)
		}
		// Pinky starts at 08:20, and the phone is not there yet.
		if next := sc.Tick(at(shanghai, "2026-11-13 08:20"), h); !next.Equal(at(shanghai, "2026-11-13 08:21")) {
			t.Errorf("next tick %v, want a minute later", next)
		}
		runs := func() []Run { got, _ := st.Get(s.ID); return got.Runs }
		if r := runs(); len(r) != 0 {
			t.Fatalf("skipped without a wait: %+v", r)
		}
		return sc, h, runs
	}

	t.Run("it connects", func(t *testing.T) {
		sc, h, runs := setup(t)
		h.check = ""
		sc.Tick(at(shanghai, "2026-11-13 08:21"), h)
		h.wait(t)
		if r := runs(); len(r) != 1 || r[0].End != "done" {
			t.Errorf("runs: %+v", r)
		}
	})
	t.Run("it does not", func(t *testing.T) {
		sc, h, runs := setup(t)
		sc.Tick(at(shanghai, "2026-11-13 08:22"), h)
		if r := runs(); len(r) != 0 {
			t.Fatalf("skipped before its 3 minutes: %+v", r)
		}
		sc.Tick(at(shanghai, "2026-11-13 08:23"), h)
		if r := runs(); len(r) != 1 || r[0].End != Skipped || r[0].Reason != SkipOffline {
			t.Errorf("runs: %+v", r)
		}
	})
	t.Run("it drops off while the time waits for its task", func(t *testing.T) {
		sc, h, runs := setup(t)
		h.check = SkipBusy
		sc.Tick(at(shanghai, "2026-11-13 08:22"), h)
		h.check = SkipOffline
		sc.Tick(at(shanghai, "2026-11-13 08:30"), h)
		if r := runs(); len(r) != 0 {
			t.Fatalf("skipped as it dropped off: %+v", r)
		}
		h.check = SkipBusy
		sc.Tick(at(shanghai, "2026-11-13 08:31"), h)
		h.check = ""
		sc.Tick(at(shanghai, "2026-11-13 08:32"), h)
		h.wait(t)
		if r := runs(); len(r) != 1 || r[0].End != "done" {
			t.Errorf("runs: %+v", r)
		}
	})
	t.Run("it drops off after another schedule's task", func(t *testing.T) {
		st := newStore(t)
		sc := New(st)
		defer sc.Close()
		h := newHost()
		release := make(chan struct{})
		h.run = func(s Schedule, r Run) Run {
			if s.Task == "The first" {
				<-release
			}
			r.End = "done"
			return r
		}
		created := at(shanghai, "2026-11-13 06:00")
		if _, err := st.Save(Schedule{Task: "The first", Repeat: Once, Date: "2026-11-13", Times: []string{"08:00"}}, created); err != nil {
			t.Fatal(err)
		}
		second, err := st.Save(Schedule{Task: "The second", Repeat: Once, Date: "2026-11-13", Times: []string{"08:02"}}, created)
		if err != nil {
			t.Fatal(err)
		}
		runs := func() []Run { got, _ := st.Get(second.ID); return got.Runs }
		h.check = SkipOffline
		sc.Tick(at(shanghai, "2026-11-13 08:20"), h)
		h.check = ""
		sc.Tick(at(shanghai, "2026-11-13 08:21"), h) // the first runs, and the second waits for it
		sc.Tick(at(shanghai, "2026-11-13 08:30"), h)
		close(release)
		h.wait(t)
		// The phone was there for the first's task; it has been away
		// since now, not since 08:20.
		h.check = SkipOffline
		sc.Tick(at(shanghai, "2026-11-13 08:31"), h)
		if r := runs(); len(r) != 0 {
			t.Fatalf("skipped as it dropped off: %+v", r)
		}
		h.check = ""
		sc.Tick(at(shanghai, "2026-11-13 08:32"), h)
		h.wait(t)
		if r := runs(); len(r) != 1 || r[0].End != "done" {
			t.Errorf("the second's runs: %+v", r)
		}
	})
	t.Run("it comes and goes past the longest wait", func(t *testing.T) {
		sc, h, runs := setup(t)
		h.check = SkipBusy
		sc.Tick(at(shanghai, "2026-11-13 08:34"), h)
		h.check = SkipOffline
		sc.Tick(at(shanghai, "2026-11-13 08:35"), h)
		if r := runs(); len(r) != 1 || r[0].Reason != SkipOffline {
			t.Errorf("runs: %+v", r)
		}
	})
}

func TestSchedulerCloseAndRunNowConcurrency(t *testing.T) {
	now := at(shanghai, "2026-11-13 09:00")

	t.Run("no start after close", func(t *testing.T) {
		st := newStore(t)
		sc := New(st)
		s, err := st.Save(Schedule{Task: "Check mail", Repeat: Daily, Times: []string{"08:00"}}, now)
		if err != nil {
			t.Fatal(err)
		}
		sc.Close()

		ran := make(chan struct{}, 1)
		h := newHost()
		h.run = func(s Schedule, r Run) Run {
			ran <- struct{}{}
			r.End = "error"
			return r
		}
		if err := sc.RunNow(s.ID, now, h); err == nil {
			t.Fatal("RunNow succeeded after Close()")
		}
		select {
		case <-ran:
			t.Fatal("Host.Run executed after Close() returned")
		case <-time.After(50 * time.Millisecond):
		}
	})

	t.Run("concurrent RunNow and Close", func(t *testing.T) {
		st := newStore(t)
		s, err := st.Save(Schedule{Task: "Check mail", Repeat: Daily, Times: []string{"08:00"}}, now)
		if err != nil {
			t.Fatal(err)
		}
		for range 50 {
			sc := New(st)
			h := newHost()
			gate := make(chan struct{})
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-gate
				_ = sc.RunNow(s.ID, now, h)
			}()
			go func() {
				defer wg.Done()
				<-gate
				sc.Close()
			}()
			close(gate)
			wg.Wait()
		}
	})

	t.Run("concurrent RunNow TOCTOU", func(t *testing.T) {
		st := newStore(t)
		s, err := st.Save(Schedule{Task: "Check mail", Repeat: Daily, Times: []string{"08:00"}}, now)
		if err != nil {
			t.Fatal(err)
		}
		for range 50 {
			sc := New(st)
			release := make(chan struct{})
			h := newHost()
			h.run = func(s Schedule, r Run) Run {
				<-release
				r.End = "done"
				return r
			}
			gate := make(chan struct{})
			errs := make([]error, 2)
			var wg sync.WaitGroup
			for i := range 2 {
				wg.Add(1)
				go func(idx int) {
					defer wg.Done()
					<-gate
					errs[idx] = sc.RunNow(s.ID, now, h)
				}(i)
			}
			close(gate)
			wg.Wait()
			close(release)
			sc.Close()
			if (errs[0] == nil) == (errs[1] == nil) {
				t.Fatalf("concurrent RunNow results = %v, want one nil and one ErrRunning", errs)
			}
		}
	})
}

type checkingHost struct {
	*host
	checkSchedule func(Schedule) string
}

func (h checkingHost) Check(s Schedule) string { return h.checkSchedule(s) }

func TestTickRechecksDueTime(t *testing.T) {
	now := at(shanghai, "2026-11-13 08:00")
	for _, change := range []string{"delete", "pause", "reschedule", "skip after pause", "another tick"} {
		t.Run(change, func(t *testing.T) {
			st := newStore(t)
			sc := New(st)
			defer sc.Close()
			s, err := st.Save(Schedule{Task: "Weather", Repeat: Daily, Times: []string{"08:00"}}, now.Add(-time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			h := newHost()
			sc.Tick(now, checkingHost{h, func(s Schedule) string {
				switch change {
				case "delete":
					err = st.Delete(s.ID)
				case "pause", "skip after pause":
					err = st.SetPaused(s.ID, true, now)
				case "reschedule":
					s.Times = []string{"09:00"}
					_, err = st.Save(s, now)
				case "another tick":
					var ticks sync.WaitGroup
					ticks.Go(func() { sc.Tick(now, h) })
					h.wait(t)
					ticks.Wait()
				}
				if err != nil {
					t.Fatal(err)
				}
				if change == "skip after pause" {
					return SkipLocked
				}
				return ""
			}})
			sc.Close()
			want := 0
			if change == "another tick" {
				want = 1
			}
			got, _ := st.Get(s.ID)
			if len(h.ran) != want || len(h.reports) != want || len(got.Runs) != want {
				t.Fatalf("runs %d, reports %d, history %d, want %d each", len(h.ran), len(h.reports), len(got.Runs), want)
			}
		})
	}
}

func TestSaveWriteFailure(t *testing.T) {
	st := newStore(t)
	now := at(shanghai, "2026-11-13 07:00")
	first, err := st.Save(Schedule{Task: "Weather", Repeat: Daily, Times: []string{"09:00"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	changes := 0
	st.OnChange(func() { changes++ })
	path := st.path
	st.path = filepath.Join(path, "not-a-directory")
	edit := first
	edit.Task = "Unsaved edit"
	draft := Schedule{Task: "Traffic", Repeat: Daily, Times: []string{"08:00"}}
	for _, s := range []Schedule{edit, draft} {
		if _, err := st.Save(s, now.Add(time.Minute)); err == nil {
			t.Fatal("expected a write error")
		}
	}
	if got, ok := st.Get(first.ID); !ok || got.Task != first.Task || !got.Cursor.Equal(first.Cursor) {
		t.Errorf("failed edit changed the schedule: %+v", got)
	}
	if due := st.dueAt(now.Add(time.Hour)); len(due) != 0 || changes != 0 {
		t.Errorf("failed saves left %d due and sent %d changes", len(due), changes)
	}
	st.path = path
	saved, err := st.Save(draft, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.List(); len(got) != 2 || got[0].Task != first.Task || got[1].ID != saved.ID || changes != 1 {
		t.Errorf("after retry: %d schedules, %d changes, want the original and one new schedule, one change", len(got), changes)
	}
}

// Deleting, pausing or resuming a schedule changes nothing when the file
// cannot be written, as the error says; trying again then works.
func TestDeletePauseWriteFailure(t *testing.T) {
	st := newStore(t)
	now := at(shanghai, "2026-11-13 07:00")
	var ids []string
	for _, task := range []string{"Weather", "Traffic", "News"} {
		s, err := st.Save(Schedule{Task: task, Repeat: Daily, Times: []string{"09:00"}}, now)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}
	if err := st.SetPaused(ids[2], true, now); err != nil {
		t.Fatal(err)
	}
	before := st.List()
	changes := 0
	st.OnChange(func() { changes++ })
	later := now.Add(time.Hour)
	steps := []struct {
		name string
		do   func() error
	}{
		{"pause", func() error { return st.SetPaused(ids[0], true, later) }},
		{"resume", func() error { return st.SetPaused(ids[2], false, later) }},
		{"delete", func() error { return st.Delete(ids[1]) }},
	}
	path := st.path
	st.path = filepath.Join(path, "not-a-directory")
	for _, s := range steps {
		if err := s.do(); err == nil {
			t.Fatalf("%s: expected a write error", s.name)
		}
		if got := st.List(); !reflect.DeepEqual(got, before) || changes != 0 {
			t.Fatalf("%s failed, yet the list is %+v, want %+v (%d changes)", s.name, got, before, changes)
		}
	}
	st.path = path
	for _, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s again: %v", s.name, err)
		}
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.List()
	if len(got) != 2 || got[0].ID != ids[0] || !got[0].Paused || got[1].ID != ids[2] || got[1].Paused || !got[1].Cursor.Equal(later) || changes != 3 {
		t.Errorf("after trying again: %+v, %d changes", got, changes)
	}
}

func TestStartWriteFailure(t *testing.T) {
	st := newStore(t)
	sc := New(st)
	defer sc.Close()
	h := newHost()
	now := at(shanghai, "2026-11-13 08:00")
	s, err := st.Save(Schedule{Task: "Weather", Repeat: Daily, Times: []string{"08:00"}}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	path := st.path
	st.path = filepath.Join(path, "not-a-directory")
	sc.Tick(now, h)
	if err := sc.RunNow(s.ID, now, h); err == nil || errors.Is(err, ErrRunning) {
		t.Fatalf("RunNow: want a write error, got %v", err)
	}
	got, _ := st.Get(s.ID)
	if !got.Cursor.Equal(s.Cursor) || len(got.Runs) != 0 {
		t.Fatalf("failed start changed schedule: %+v", got)
	}
	st.path = path
	sc.Tick(now, h)
	h.wait(t)
	if err := st.SetPaused(s.ID, true, now); err != nil {
		t.Fatal(err)
	}
	if err := sc.RunNow(s.ID, now, h); err != nil {
		t.Fatal(err)
	}
	h.wait(t)
	if len(h.ran) != 2 || h.ran[0].Manual || !h.ran[1].Manual {
		t.Fatalf("runs: %+v", h.ran)
	}
}

func TestSkipWriteFailureKeepsTheWait(t *testing.T) {
	for _, why := range []string{SkipOffline, SkipBusy, SkipNotRunning} {
		t.Run(why, func(t *testing.T) {
			st := newStore(t)
			sc := New(st)
			defer sc.Close()
			h := newHost()
			h.check = why
			now := at(shanghai, "2026-11-13 08:00")
			s, err := st.Save(Schedule{Task: "Weather", Repeat: Daily, Times: []string{"08:00"}}, now.Add(-time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			wait := sc.Grace + retry
			if why == SkipNotRunning {
				h.check = "" // The phone is ready, but the time was already missed.
			} else {
				sc.Tick(now, h)
				wait = sc.Wait
				if why == SkipOffline {
					wait = sc.Connect
				}
			}
			path := st.path
			st.path = filepath.Join(path, "not-a-directory")
			sc.Tick(now.Add(wait), h)
			if got, _ := st.Get(s.ID); len(got.Runs) != 0 || len(h.reports) != 0 {
				t.Fatalf("unsaved skip: runs %v, reports %v", got.Runs, h.reports)
			}
			st.path = path
			sc.Tick(now.Add(wait+retry), h)
			if len(h.reports) != 1 || h.last().Reason != why || !h.last().Notify {
				t.Fatalf("reports: %v, want one notification for %s", h.reports, why)
			}
			sc.Tick(now.Add(wait+2*retry), h)
			if got, _ := st.Get(s.ID); len(got.Runs) != 1 || len(h.reports) != 1 {
				t.Errorf("runs %v, reports %v", got.Runs, h.reports)
			}
		})
	}
}

func TestSkipAfterStart(t *testing.T) {
	st := newStore(t)
	sc := New(st)
	defer sc.Close()
	now := at(shanghai, "2026-11-13 08:00")
	s, err := st.Save(Schedule{Task: "Weather", Repeat: Daily, Times: []string{"08:00"}}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	h := newHost()
	h.run = func(_ Schedule, r Run) Run {
		r.End, r.Reason = Skipped, SkipBusy
		return r
	}
	sc.Tick(now, h)
	sc.Close()
	got, _ := st.Get(s.ID)
	if len(h.reports) != 1 || len(got.Runs) != 1 || got.Runs[0].End != Skipped {
		t.Fatalf("reports %v, history %v", h.reports, got.Runs)
	}
}

// A start that could not be saved is logged, and the time keeps its wait:
// found late and tried again, it runs, though it was due over Grace ago.
func TestStartWriteFailureKeepsTheWait(t *testing.T) {
	st := newStore(t)
	sc := New(st)
	defer sc.Close()
	var log bytes.Buffer
	sc.Log = slog.New(slog.NewTextHandler(&log, nil))
	h := newHost()
	s, err := st.Save(Schedule{Task: "Weather", Repeat: Daily, Times: []string{"08:00"}}, at(shanghai, "2026-11-13 07:00"))
	if err != nil {
		t.Fatal(err)
	}
	h.check = SkipBusy
	sc.Tick(at(shanghai, "2026-11-13 08:25"), h)
	h.check = ""
	path := st.path
	st.path = filepath.Join(path, "not-a-directory")
	sc.Tick(at(shanghai, "2026-11-13 08:33"), h)
	if !strings.Contains(log.String(), s.ID) {
		t.Errorf("log: %q", log.String())
	}
	st.path = path
	sc.Tick(at(shanghai, "2026-11-13 08:34"), h)
	h.wait(t)
	if got, _ := st.Get(s.ID); len(got.Runs) != 1 || got.Runs[0].End != "done" {
		t.Errorf("runs: %+v", got.Runs)
	}
	// One paused during the check is no failure.
	log.Reset()
	now := at(shanghai, "2026-11-14 08:00")
	sc.Tick(now, checkingHost{h, func(s Schedule) string {
		if err := st.SetPaused(s.ID, true, now); err != nil {
			t.Error(err)
		}
		return ""
	}})
	if log.Len() != 0 {
		t.Errorf("logged a pause: %q", log.String())
	}
}
