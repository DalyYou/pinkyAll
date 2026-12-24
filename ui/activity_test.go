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
	ta := newTestApp(t, fakeapi.OnePhone)
	long := &longHistory{API: ta.api}
	now := testNow()
	const n = 450
	for i := n; i > 0; i-- {
		at := now.Add(-time.Duration(n-i+1) * time.Hour)
		long.tasks = append(long.tasks, gateway.TaskView{ID: fmt.Sprint("long-", i), Title: fmt.Sprint("Errand ", i),
			State: gateway.TaskDone, Started: at, Ended: at.Add(time.Minute)})
	}
	ta.app.api = long
	ta.page = pageActivity
	tt := mg.NewTester(ta.view, 1280, 820)
	ta.waitFor(t, "Activity", func() bool { tt.Frame(); return ta.act.loaded })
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

// longHistory is a gateway with the given history, newest first.
type longHistory struct {
	gateway.API
	mu    sync.Mutex
	tasks []gateway.TaskView
	err   error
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
	if l.err != nil {
		return nil, l.err
	}
	return slices.Clone(l.tasks[:min(q.Limit, len(l.tasks))]), nil
}
