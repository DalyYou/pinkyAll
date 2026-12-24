package ui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	mg "github.com/egoist/mygo/ui"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/ui/fakeapi"
)

// TestDeleteTask deletes one task from its ⋯ menu in Activity: an alert
// asks first, Cancel deletes nothing, Delete deletes it through the
// gateway, and Activity shows the task after it. Delete is disabled while
// the task runs and for a gateway that cannot delete one.
func TestDeleteTask(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.page = pageActivity
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
	i := slices.IndexFunc(ta.act.tasks, func(x gateway.TaskView) bool { return x.ID == "h-lunch" })
	if i < 0 || i == len(ta.act.tasks)-1 {
		t.Fatalf("Activity's tasks: %+v", ta.act.tasks)
	}
	next := ta.act.tasks[i+1].ID
	ta.act.sel = "h-lunch"
	tt.Frame()

	choose := func() {
		t.Helper()
		if err := tt.Click("More actions"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("Delete"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	choose()
	mustHave(t, tt, "Delete “Reorder last week's lunch”?", "screen recording are removed from this computer")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ta.act.asking || len(ta.api.Deleted()) != 0 {
		t.Fatalf("Cancel: asking %v, deleted %v", ta.act.asking, ta.api.Deleted())
	}

	choose()
	tt.Key(0, mg.KeyEnter) // the alert's Delete
	tt.Frame()
	ta.waitFor(t, "the delete", func() bool { tt.Frame(); return ta.act.deleting == "" && len(ta.api.Deleted()) == 1 })
	if d := ta.api.Deleted(); d[0] != "h-lunch" {
		t.Fatalf("deleted %v", d)
	}
	ta.waitFor(t, "Activity read again", func() bool {
		tt.Frame()
		return !slices.ContainsFunc(ta.act.tasks, func(x gateway.TaskView) bool { return x.ID == "h-lunch" })
	})
	if ta.act.sel != next {
		t.Errorf("shows %q after the delete, want the next task %q", ta.act.sel, next)
	}
	tt.Frame()
	if slices.Contains(tt.Texts(), "Reorder last week's lunch") {
		t.Errorf("the deleted task still shows: %q", tt.Texts())
	}
	mustHave(t, tt, "Deleted “Reorder last week's lunch”")

	// A running task, and a gateway that cannot delete: Delete asks nothing.
	ta.act.sel = next
	tasks := ta.tasks
	ta.tasks = append(slices.Clone(tasks), gateway.TaskView{ID: next, State: gateway.TaskWorking})
	tryDelete := func(what string) {
		t.Helper()
		tt.Frame()
		if err := tt.Click("More actions"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Click("Delete") // disabled: an error, or nothing
		tt.Frame()
		if ta.act.asking {
			t.Errorf("Delete asked for %s", what)
			ta.act.asking = false
		}
		tt.Key(0, mg.KeyEscape) // the menu
		tt.Frame()
	}
	tryDelete("a running task")
	ta.tasks = tasks
	ta.app.api = struct{ gateway.API }{ta.api}
	tryDelete("a gateway that cannot delete")
}

// TestDeleteTaskFails shows the gateway's error and keeps the task.
func TestDeleteTaskFails(t *testing.T) {
	ta := newTestApp(t, fakeapi.OnePhone)
	ta.page = pageActivity
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
	ta.app.api = refusingDelete{ta.api}
	task := ta.act.tasks[0]
	ta.act.sel = task.ID
	ta.deleteTask(task)
	ta.waitFor(t, "the refusal", func() bool { return ta.act.deleting == "" })
	if !slices.Contains(ta.toasts, "Couldn't delete the task: the task is still running") {
		t.Errorf("toasts %q", ta.toasts)
	}
	if ta.act.sel != task.ID || !slices.ContainsFunc(ta.act.tasks, func(x gateway.TaskView) bool { return x.ID == task.ID }) {
		t.Errorf("a failed delete left the task: sel %q", ta.act.sel)
	}
}

type refusingDelete struct{ gateway.API }

func (refusingDelete) DeleteTasks(context.Context, []string) error {
	return gateway.ErrTaskRunning
}

// TestActivityShowsOlderTasks scrolls Activity to the first task of a
// history longer than Activity reads at once: more come as the end nears,
// also after a read that failed, and stay when a task finishes. A search
// starts at its newest tasks.
func TestActivityShowsOlderTasks(t *testing.T) {
	const n = 450
	ta, long, tt := newLongActivity(t, n)
	now := testNow()
	if got := len(ta.act.tasks); got >= n {
		t.Fatalf("Activity read all %d tasks at once", got)
	}
	// scroll turns the wheel over the list by dy until ok, or for as far as
	// the whole history is long.
	scroll := func(dy float32, ok func() bool) {
		tt.Move(500, 500)
		for i := 0; i < 60 && !ok(); i++ {
			tt.Wheel(500, 500, 0, dy)
			tt.Advance(time.Second)
			time.Sleep(5 * time.Millisecond) // a read may be on its way
			ta.sync()
		}
	}
	long.fail(true)
	scroll(3000, func() bool { return len(ta.toasts) > 0 })
	if len(ta.toasts) == 0 {
		t.Fatal("no read as the end came near")
	}
	long.fail(false)
	tt.Wheel(500, 500, 0, -3000)
	tt.Advance(time.Second)
	scroll(3000, func() bool { return slices.Contains(tt.Texts(), "Errand 1") })
	if !slices.Contains(tt.Texts(), "Errand 1") {
		t.Fatalf("the first task never shows: %d of %d tasks after scrolling to the end", len(ta.act.tasks), n)
	}
	clickSeen(t, tt, "Errand 1")
	if ta.act.sel != "long-1" {
		t.Errorf("a click on the first task chose %q", ta.act.sel)
	}

	// A task that finishes joins the others, and the first one still shows.
	long.mu.Lock()
	long.tasks = slices.Insert(long.tasks, 0, gateway.TaskView{ID: "long-new", Title: "Errand new",
		State: gateway.TaskDone, Started: now, Ended: now.Add(time.Minute)})
	long.mu.Unlock()
	ta.act.load(ta.app)
	ta.waitFor(t, "the finished task", func() bool { tt.Frame(); return ta.act.tasks[0].ID == "long-new" })
	scroll(3000, func() bool { return slices.Contains(tt.Texts(), "Errand 1") })
	if ta.act.sel != "long-1" || !slices.Contains(tt.Texts(), "Errand 1") {
		t.Errorf("a finished task lost the place: %q chosen of %d tasks", ta.act.sel, len(ta.act.tasks))
	}

	ta.act.query = "Errand"
	ta.waitFor(t, "the search", func() bool { tt.Frame(); return ta.act.asked == "Errand" && ta.act.tasks[0].ID == ta.act.sel })
	tt.Frame()
	if !hasText(tt, "Errand 449") {
		t.Errorf("a search does not start at its newest tasks: %q", tt.Texts())
	}
}

// TestActivityKeys goes through Activity by the keyboard alone: the list of
// tasks is one stop of Tab, however long it is, with the detail after it,
// and the arrows, Home and End move among the tasks, also past those read
// so far.
func TestActivityKeys(t *testing.T) {
	const n = 450
	ta, _, tt := newLongActivity(t, n)
	at := func(want string) {
		t.Helper()
		if !tt.Focused(want) {
			t.Fatalf("the focus is not on %q", want)
		}
	}
	press := func(k mg.Key) {
		tt.Key(0, k)
		tt.Advance(time.Second)
	}
	if err := tt.Click("Search activity"); err != nil {
		t.Fatal(err)
	}
	press(mg.KeyTab)
	at("Errand 450")
	press(mg.KeyUp) // nowhere further
	at("Errand 450")
	press(mg.KeyDown)
	press(mg.KeyDown)
	at("Errand 448")
	press(mg.KeyEnter)
	if ta.act.sel != "long-448" {
		t.Errorf("Return chose %q", ta.act.sel)
	}
	press(mg.KeyTab)
	at("Watch replay")
	tt.Key(mg.Shift, mg.KeyTab)
	at("Errand 448")

	for i := 0; i < 5 && !tt.Focused("Errand 1"); i++ {
		had := len(ta.act.tasks)
		press(mg.KeyEnd)
		at(ta.act.tasks[had-1].Title)
		if had < n {
			ta.waitFor(t, "older tasks", func() bool { tt.Frame(); return len(ta.act.tasks) > had })
		}
	}
	at("Errand 1")
	press(mg.KeyDown)
	at("Errand 1")
	press(mg.KeyUp)
	at("Errand 2")
	press(mg.KeyHome)
	at("Errand 450")

	// Held down, the arrow goes on past the tasks read first.
	press(mg.KeyHome)
	for i := 0; i < 2*n && !tt.Focused("Errand 200"); i++ {
		tt.Key(0, mg.KeyDown)
		ta.sync()
	}
	at("Errand 200")
}

// TestActivityEndHeld holds End down while the older tasks are being read:
// they are read once, and again only after a read that failed.
func TestActivityEndHeld(t *testing.T) {
	ta, long, tt := newLongActivity(t, 450)
	if err := tt.Click("Errand 450"); err != nil {
		t.Fatal(err)
	}
	had := len(ta.act.tasks)
	hold := func() int {
		t.Helper()
		long.mu.Lock()
		long.reads = 0
		for range 5 {
			tt.Key(0, mg.KeyEnd)
			tt.Advance(time.Second)
		}
		long.mu.Unlock()
		ta.waitFor(t, "the read", func() bool { return len(ta.toasts) > 0 || len(ta.act.tasks) > had })
		time.Sleep(20 * time.Millisecond) // for reads there should not be
		long.mu.Lock()
		defer long.mu.Unlock()
		return long.reads
	}
	long.fail(true)
	if n := hold(); n != 1 || len(ta.toasts) != 1 {
		t.Errorf("End held read the older tasks %d times, with %d errors", n, len(ta.toasts))
	}
	long.fail(false)
	ta.toasts = nil
	if n := hold(); n != 1 || len(ta.act.tasks) <= had {
		t.Errorf("after an error, End held read %d times and shows %d tasks", n, len(ta.act.tasks))
	}
}

// newLongActivity opens Activity with a history of n tasks, Errand n the
// newest and Errand 1 the first.
func newLongActivity(t *testing.T, n int) (*testApp, *longHistory, *mg.Tester) {
	t.Helper()
	ta := newTestApp(t, fakeapi.OnePhone)
	long := &longHistory{API: ta.api}
	now := testNow()
	for i := n; i > 0; i-- {
		at := now.Add(-time.Duration(n-i+1) * time.Hour)
		long.tasks = append(long.tasks, gateway.TaskView{ID: fmt.Sprint("long-", i), Title: fmt.Sprint("Errand ", i),
			State: gateway.TaskDone, Started: at, Ended: at.Add(time.Minute)})
	}
	ta.app.api = long
	ta.page = pageActivity
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
	return ta, long, tt
}

// longHistory is a gateway with the given history, newest first.
type longHistory struct {
	gateway.API
	mu    sync.Mutex
	tasks []gateway.TaskView
	err   error
	reads int
}

func (l *longHistory) fail(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = nil
	if on {
		l.err = errors.New("the disk is busy")
	}
}

func (l *longHistory) History(_ context.Context, q gateway.HistoryQuery) ([]gateway.TaskView, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reads++
	if l.err != nil {
		return nil, l.err
	}
	return slices.Clone(l.tasks[:min(q.Limit, len(l.tasks))]), nil
}
