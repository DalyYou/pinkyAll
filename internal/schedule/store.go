package schedule

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Store keeps the schedules, in a JSON file or in memory.
type Store struct {
	path string

	mu      sync.Mutex
	list    []Schedule // in the order they were made
	local   *time.Location
	changed []func()
}

// file is the store's file.
type file struct {
	Version   int        `json:"version"`
	Schedules []Schedule `json:"schedules"`
}

// Interrupted is the Reason of a run that was still running when Pinky
// last stopped: its result was never known.
const Interrupted = "interrupted"

// Open reads the schedules in path, which need not exist yet; an empty
// path keeps them in memory.
func Open(path string) (*Store, error) {
	st := &Store{path: path, local: time.Local}
	if path == "" {
		return st, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	st.list = f.Schedules
	// A run that was running when Pinky stopped never ended.
	for i := range st.list {
		for j := range st.list[i].Runs {
			if r := &st.list[i].Runs[j]; r.End == Running {
				r.End, r.Reason = "error", Interrupted
			}
		}
	}
	return st, nil
}

// SetLocal sets the time zone of schedules without one: the computer's or
// the phone's. Go on Android knows no local zone, so the phone's app
// names it.
func (st *Store) SetLocal(loc *time.Location) {
	if loc == nil {
		return
	}
	st.mu.Lock()
	st.local = loc
	st.mu.Unlock()
}

// Local is the time zone of schedules without one.
func (st *Store) Local() *time.Location {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.local
}

// OnChange calls f, from any goroutine, after each change.
func (st *Store) OnChange(f func()) {
	st.mu.Lock()
	st.changed = append(st.changed, f)
	st.mu.Unlock()
}

// List returns the schedules, in the order they were made.
func (st *Store) List() []Schedule {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]Schedule, len(st.list))
	for i, s := range st.list {
		out[i] = s.clone()
	}
	return out
}

// Get returns a schedule.
func (st *Store) Get(id string) (Schedule, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if i := st.index(id); i >= 0 {
		return st.list[i].clone(), true
	}
	return Schedule{}, false
}

// Save adds a schedule (an empty ID) or changes one: its task, times,
// condition and pause; its runs stay. It is next due at its first time
// after now: a change never runs a time that has passed.
func (st *Store) Save(s Schedule, now time.Time) (Schedule, error) {
	s = s.Normalize()
	st.mu.Lock()
	if err := s.Validate(now, st.local); err != nil {
		st.mu.Unlock()
		return Schedule{}, err
	}
	s.Cursor = now
	i := st.index(s.ID)
	if s.ID != "" && i < 0 {
		st.mu.Unlock()
		return Schedule{}, ErrNotFound
	}
	var old Schedule
	if i < 0 {
		s.ID, s.Created, s.Runs, s.LastMet, s.Notified = newID(), now, nil, nil, time.Time{}
		st.list = append(st.list, s)
	} else {
		old = st.list[i]
		s.Created, s.Runs, s.LastMet, s.Notified = old.Created, old.Runs, old.LastMet, old.Notified
		if s.Condition != old.Condition {
			// Another condition: the last time the old one held says
			// nothing about the new one.
			s.LastMet, s.Notified = nil, time.Time{}
		}
		st.list[i] = s
	}
	// A failed save must not leave a draft due or save it twice on retry.
	if err := st.write(); err != nil {
		if i < 0 {
			st.list = slices.Delete(st.list, len(st.list)-1, len(st.list))
		} else {
			st.list[i] = old
		}
		st.mu.Unlock()
		return Schedule{}, err
	}
	out := s.clone()
	st.changedAndUnlock()
	return out, nil
}

// Delete removes a schedule. It stays when the file cannot be written.
func (st *Store) Delete(id string) error {
	st.mu.Lock()
	i := st.index(id)
	if i < 0 {
		st.mu.Unlock()
		return ErrNotFound
	}
	old := st.list[i]
	st.list = slices.Delete(st.list, i, i+1)
	if err := st.write(); err != nil {
		st.list = slices.Insert(st.list, i, old)
		st.mu.Unlock()
		return err
	}
	st.changedAndUnlock()
	return nil
}

// SetPaused pauses a schedule or resumes it. Resumed, it is next due at
// its first time after now: what was due while it was paused does not run.
// It stays as it was when the file cannot be written.
func (st *Store) SetPaused(id string, paused bool, now time.Time) error {
	st.mu.Lock()
	i := st.index(id)
	if i < 0 {
		st.mu.Unlock()
		return ErrNotFound
	}
	s := &st.list[i]
	wasPaused, cursor := s.Paused, s.Cursor
	if s.Paused && !paused {
		s.Cursor = now
	}
	s.Paused = paused
	if err := st.write(); err != nil {
		s.Paused, s.Cursor = wasPaused, cursor
		st.mu.Unlock()
		return err
	}
	st.changedAndUnlock()
	return nil
}

// NextDue is when the first schedule is due next after now, among those
// not paused; zero when none is.
func (st *Store) NextDue(now time.Time) time.Time {
	st.mu.Lock()
	defer st.mu.Unlock()
	var next time.Time
	for _, s := range st.list {
		if s.Paused {
			continue
		}
		t, ok := s.Next(s.Cursor, st.local)
		if !ok {
			continue
		}
		if t.Before(now) {
			t = now
		}
		if next.IsZero() || t.Before(next) {
			next = t
		}
	}
	return next
}

// due is a time a schedule is due: the latest of its times at or before
// now, and how many earlier ones it passed over.
type due struct {
	s      Schedule
	at     time.Time
	missed int
}

// dueAt lists the schedules due at now.
func (st *Store) dueAt(now time.Time) []due {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []due
	for _, s := range st.list {
		if s.Paused {
			continue
		}
		t, ok := s.Next(s.Cursor, st.local)
		if !ok || t.After(now) {
			continue
		}
		d := due{s: s.clone(), at: t}
		for i := 0; i < 100_000; i++ {
			n, ok := s.Next(d.at, st.local)
			if !ok || n.After(now) {
				break
			}
			d.at = n
			d.missed++
		}
		out = append(out, d)
	}
	return out
}

// begin records a run that starts, and moves the schedule past its time.
func (st *Store) begin(id string, r Run) error {
	return st.update(id, &r, func(s *Schedule) {
		s.Runs = append([]Run{r}, s.Runs...)
		if len(s.Runs) > MaxRuns {
			s.Runs = s.Runs[:MaxRuns]
		}
	})
}

// finish records how a run ended, in place of the running one begin
// recorded (or as a new one for a skipped time), and decides whether the
// person is told of it (Run.Notify). It returns the run as recorded.
func (st *Store) finish(original Schedule, r Run) (Schedule, Run, error) {
	id := original.ID
	var out Schedule
	var claim *Run
	// A skip returned by Host.Run already claimed its time in begin.
	if r.End == Skipped && r.Started.IsZero() {
		claim = &r
	}
	err := st.update(id, claim, func(s *Schedule) {
		// The cooldown counts from the times the runs were due, not when
		// they ended: "once a day" at 8:00 every day tells every day.
		// A run that outlived its condition still belongs in history.
		// Report it under the old condition, leaving the new one untouched.
		report := s
		if s.Condition != original.Condition {
			report = &original
		}
		r.Notify = notify(report, r, st.local)
		if report == s && r.Met != nil && *r.Met {
			if r.Notify && s.Condition != "" && !r.Manual {
				s.Notified = r.Due
			}
			m := r
			s.LastMet = &m
		}
		replaced := false
		for i := range s.Runs {
			if s.Runs[i].End == Running && s.Runs[i].Due.Equal(r.Due) && s.Runs[i].Manual == r.Manual {
				s.Runs[i], replaced = r, true
				break
			}
		}
		if !replaced {
			s.Runs = append([]Run{r}, s.Runs...)
			if len(s.Runs) > MaxRuns {
				s.Runs = s.Runs[:MaxRuns]
			}
		}
		out = report.clone()
	})
	return out, r, err
}

// notify decides whether the person is told of a run: of every run nobody
// pressed Run now for, but those they stopped themselves and those whose
// condition did not hold, or held again before Cooldown.
func notify(s *Schedule, r Run, local *time.Location) bool {
	switch {
	case r.Manual:
		return false // they pressed Run now: they see it
	case r.End == "stopped":
		return false // they stopped it
	case r.End == Skipped:
		return true
	case s.Condition != "" && r.End == "done" && r.Met != nil:
		if !*r.Met {
			return false
		}
		return s.Cooldown == 0 || s.Notified.IsZero() || !r.Due.Before(s.cooledDown(local))
	}
	return true
}

// cooledDown is when Cooldown is over after Notified. Its whole days are
// days of the calendar where the schedule runs: the day the clocks move
// forward has 23 hours, and the same time the next day is still a day on.
func (s *Schedule) cooledDown(local *time.Location) time.Time {
	const day = 24 * 60
	t := s.Notified
	if loc, err := s.Location(local); err == nil {
		t = t.In(loc)
	}
	if days := s.Cooldown / day; days > 0 {
		// A cooldown ending in a skipped hour moves forward just like a run.
		t = scheduledTime(t.Year(), t.Month(), t.Day()+days, t.Hour(), t.Minute(), t.Location())
	}
	return t.Add(time.Duration(s.Cooldown%day) * time.Minute)
}

// errNotDue is update's error for a time that was paused, passed or taken
// by another tick meanwhile.
var errNotDue = errors.New("schedule: time is no longer due")

// A start or skip claims a time under the same lock that records it.
// A pause, edit or another tick may have made it obsolete during Check.
func (st *Store) update(id string, claim *Run, f func(*Schedule)) error {
	st.mu.Lock()
	i := st.index(id)
	if i < 0 {
		st.mu.Unlock()
		return ErrNotFound
	}
	old := st.list[i].clone()
	if claim != nil && !claim.Manual {
		if old.Paused || !claim.Due.After(old.Cursor) {
			st.mu.Unlock()
			return errNotDue
		}
		st.list[i].Cursor = claim.Due
	}
	f(&st.list[i])
	if claim == nil {
		return st.commit()
	}
	if err := st.write(); err != nil {
		// No task will start. Leave the time due for the next tick.
		st.list[i] = old
		st.mu.Unlock()
		return err
	}
	st.changedAndUnlock()
	return nil
}

// commit writes the file and tells who listens; st.mu is held, and
// released.
func (st *Store) commit() error {
	err := st.write()
	st.changedAndUnlock()
	return err
}

func (st *Store) write() error {
	if st.path == "" {
		return nil
	}
	return writeFile(st.path, file{Version: 1, Schedules: st.list})
}

func (st *Store) changedAndUnlock() {
	calls := slices.Clone(st.changed)
	st.mu.Unlock()
	for _, f := range calls {
		f()
	}
}

func writeFile(path string, f file) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (st *Store) index(id string) int {
	if id == "" {
		return -1
	}
	for i, s := range st.list {
		if s.ID == id {
			return i
		}
	}
	return -1
}

func (s Schedule) clone() Schedule {
	s.Times = slices.Clone(s.Times)
	s.Days = slices.Clone(s.Days)
	s.Runs = slices.Clone(s.Runs)
	if s.LastMet != nil {
		m := *s.LastMet
		s.LastMet = &m
	}
	return s
}

func newID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
