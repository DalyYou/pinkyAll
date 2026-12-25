package mcp

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
)

// recordedTasks keeps the phone of the task it was handed last.
type recordedTasks struct {
	Tasks
	device string
}

func (r *recordedTasks) Run(req TaskRequest) (Task, error) {
	r.device = req.Device
	return Task{ID: "t1", Device: req.Device, Task: req.Task}, nil
}

// listedPhones are phones listed but never opened: one that is online
// keeps connecting. The first list is empty, as the gateway waits for the
// phones of the one it starts with.
type listedPhones struct {
	infos []driver.Info
	later atomic.Bool
}

func (p *listedPhones) Platform() driver.Platform { return driver.IOS }
func (p *listedPhones) List(context.Context) ([]driver.Info, error) {
	if !p.later.Swap(true) {
		return nil, nil
	}
	return p.infos, nil
}
func (p *listedPhones) Open(ctx context.Context, _ string) (driver.Device, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// closingTasks is a Tasks whose Task closes Pinky's window, as quitting the
// app does (SetTasks(nil)), right after a phone_task_* call found its task.
type closingTasks struct {
	Tasks
	srv *Server

	mu      sync.Mutex
	agents  []string // the agent each call came as
	message string   // what Steer was told
}

func (c *closingTasks) fresh(id string) Task {
	return Task{ID: id, Device: "pixel", Task: "Look around", Started: time.Now()}
}

func (c *closingTasks) seen(agent string) {
	c.mu.Lock()
	c.agents = append(c.agents, agent)
	c.mu.Unlock()
}

func (c *closingTasks) Task(agent, id string) (Task, bool) {
	c.seen(agent)
	c.srv.SetTasks(nil)
	return c.fresh(id), true
}

func (c *closingTasks) Steer(agent gateway.AgentInfo, id, text string) (Task, error) {
	c.seen(agent.Name)
	c.mu.Lock()
	c.message = text
	c.mu.Unlock()
	return c.fresh(id), nil
}

func (c *closingTasks) Wait(_ context.Context, agent, id string, _ int) (Task, error) {
	c.seen(agent)
	t := c.fresh(id)
	t.Ended, t.End, t.Summary = time.Now(), "done", "Looked around."
	return t, nil
}

// TestTaskToolsSurviveTheWindowClosing: Pinky's window may close (SetTasks
// nil) while a phone_task_* call is under way, right after it found the
// task. The call goes on with the tasks it found: it neither panics on a nil
// Tasks nor looks the tasks up a second time.
func TestTaskToolsSurviveTheWindowClosing(t *testing.T) {
	for _, c := range []struct {
		tool    string
		args    map[string]any
		status  string // the start of the result
		message string // what Steer should be told
	}{
		{"phone_task_steer", map[string]any{"task_id": "t1", "message": "Check Wi-Fi too"}, "running", "Check Wi-Fi too"},
		{"phone_task_wait", map[string]any{"task_id": "t1", "timeout_ms": 1000}, "done", ""},
	} {
		t.Run(c.tool, func(t *testing.T) {
			h := newHarness(t)
			fake := &closingTasks{srv: h.srv}
			h.srv.SetTasks(fake)
			cl := h.connect(t, "claude-code")
			text, isErr := cl.call(t, c.tool, c.args)
			if h.srv.taskRunner() != nil {
				t.Fatalf("%s: Task did not close the window", c.tool)
			}
			if isErr || !strings.HasPrefix(text, c.status) || !strings.Contains(text, "task_id: t1") {
				t.Errorf("%s: %s", c.tool, text)
			}
			fake.mu.Lock()
			agents, message := fake.agents, fake.message
			fake.mu.Unlock()
			if len(agents) != 2 || agents[0] != agents[1] {
				t.Errorf("%s: calls as %q, want one agent twice", c.tool, agents)
			}
			if message != c.message {
				t.Errorf("%s: Steer was told %q, want %q", c.tool, message, c.message)
			}
		})
	}
}

// TestStepLineMessages: a message in a task's steps says whose it is, and
// that the person quoted Pinky's reply but not what; a message that is
// quotes alone has no empty “”.
func TestStepLineMessages(t *testing.T) {
	for _, c := range []struct {
		step TaskStep
		want string
	}{
		{TaskStep{Tool: gateway.PersonStep, Status: "read", Note: "Check Wi-Fi too", From: "Claude Code"},
			"your message: “Check Wi-Fi too”"},
		{TaskStep{Tool: gateway.PersonStep, Status: "read", Note: "Skip the drinks"},
			"the person's message in Pinky: “Skip the drinks”"},
		{TaskStep{Tool: gateway.PersonStep, Status: "read", Note: "Why so low?", Quoted: 2},
			"the person's message in Pinky, quoting Pinky's reply: “Why so low?”"},
		{TaskStep{Tool: gateway.PersonStep, Status: "read", Quoted: 1},
			"the person's message in Pinky: a quote of Pinky's reply, with no words of their own"},
		{TaskStep{Tool: gateway.PersonStep, Status: "read", Quoted: 3},
			"the person's message in Pinky: 3 quotes of Pinky's reply, with no words of their own"},
		{TaskStep{Tool: "phone_tap", Status: "settled", Intent: "Open Alarms", Note: "Opening the alarm list."},
			"phone_tap settled — Open Alarms (Opening the alarm list.)"},
	} {
		if got := stepLine(c.step); got != c.want {
			t.Errorf("stepLine(%+v) = %q, want %q", c.step, got, c.want)
		}
	}
}

// TestTaskResultUnread: a task that ended before it read the agent's
// messages says so above its summary, and how to have them read, where the
// task can be carried on. While it runs it may still read them.
func TestTaskResultUnread(t *testing.T) {
	const one, two = "ended before it read your last message", "ended before it read your last 2 messages"
	for _, c := range []struct {
		end  string // "" while it runs
		n    int
		want string
	}{
		{"", 1, ""},
		{"done", 0, ""},
		{"done", 1, one},
		{"failed", 2, two},
		{"steps", 1, one},
		{"cancelled", 1, one},
		{"stopped", 1, ""},
		{"no_key", 1, ""},
	} {
		task := Task{ID: "t1", Device: "pixel", Task: "Look around", End: c.end, Summary: "Looked.", Unread: c.n, First: 1}
		if c.end != "" {
			task.Ended = time.Now()
		}
		res := (&Server{}).taskResult(task, 0, "")
		text := res.Content[0].(*sdk.TextContent).Text
		if c.want == "" {
			if strings.Contains(text, "ended before it read") {
				t.Errorf("%q with %d unread:\n%s", c.end, c.n, text)
			}
			continue
		}
		if line := strings.Split(text, "\n")[1]; !strings.Contains(line, c.want) || !strings.Contains(line, "phone_task_steer") {
			t.Errorf("%q with %d unread:\n%s", c.end, c.n, text)
		}
	}
}

// TestTaskRunPicksThePhoneOfConnect: without a device, phone_task_run
// takes the phone phone_connect would: the one online, whatever else is
// listed, the one Pinky is opening, or the one that waits for a step. A
// phone found on Wi-Fi may not be the person's: it is never the one, and
// agents do not hear of it; nor of a new phone that waits for the person's
// Use (driver.SetupConfirmNew).
func TestTaskRunPicksThePhoneOfConnect(t *testing.T) {
	found := driver.Info{ID: "found", Platform: driver.IOS, Name: "Someone's iPhone", Connection: "wifi",
		State: driver.StateNeedsSetup, Setup: driver.SetupConfirmWiFi}
	newOne := driver.Info{ID: "new", Platform: driver.Android, Name: "Lab Pixel", Connection: "usb",
		State: driver.StateNeedsSetup, Setup: driver.SetupConfirmNew}
	waiting := driver.Info{ID: "waiting", Platform: driver.IOS, Name: "Ada's iPhone", Connection: "usb",
		State: driver.StateNeedsSetup}
	waiting2 := waiting
	waiting2.ID, waiting2.Name = "waiting2", "Ada's iPad"
	offline := driver.Info{ID: "offline", Platform: driver.IOS, Name: "Old iPhone", Connection: "wifi", State: driver.StateOffline}
	connecting := driver.Info{ID: "connecting", Platform: driver.IOS, Name: "New iPhone", Connection: "usb", State: driver.StateOnline}
	for _, c := range []struct {
		name   string
		online bool // Pixel 9 is online too
		listed []driver.Info
		want   string // the phone
		err    string // or the error
	}{
		{"one online, one found", true, []driver.Info{found}, "pixel", ""},
		{"one online, one that waits", true, []driver.Info{waiting}, "pixel", ""},
		{"one online, one offline", true, []driver.Info{offline}, "pixel", ""},
		{"one online, one connecting", true, []driver.Info{connecting}, "pixel", ""},
		{"only one connecting", false, []driver.Info{connecting}, "connecting", ""},
		{"one that waits, one connecting", false, []driver.Info{waiting, connecting}, "connecting", ""},
		{"one that waits, one found", false, []driver.Info{waiting, found}, "waiting", ""},
		{"only one found", false, []driver.Info{found}, "", "error: device_offline"},
		{"two that wait, one found", false, []driver.Info{waiting, waiting2, found}, "", "error: invalid_argument"},
		{"one online, one new", true, []driver.Info{newOne}, "pixel", ""},
		{"one that waits, one new", false, []driver.Info{waiting, newOne}, "waiting", ""},
		{"only one new", false, []driver.Info{newOne}, "", "error: device_offline"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, func(o *gateway.Options) {
				if !c.online {
					o.Providers = nil
				}
				o.CallBudget = 16 * time.Second // phone_connect waits a second for the one connecting, which never opens
				o.Providers = append(o.Providers, &listedPhones{infos: c.listed})
			})
			n := len(c.listed)
			if c.online {
				n++
			}
			listed := func() bool {
				devs := h.g.Devices()
				for _, d := range devs {
					if d.Info.ID == "pixel" && d.Status != gateway.DeviceIdle ||
						d.Info.ID == "connecting" && d.Status != gateway.DeviceConnecting {
						return false
					}
				}
				return len(devs) == n
			}
			for deadline := time.Now().Add(3 * time.Second); !listed(); time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("devices: %+v", h.g.Devices())
				}
			}
			var ran recordedTasks
			h.srv.SetTasks(&ran)
			cl := h.connect(t, "claude-code")
			text, isErr := cl.call(t, "phone_task_run", map[string]any{"task": "Look around"})
			if ran.device != c.want || isErr != (c.err != "") || !strings.HasPrefix(text, c.err) {
				t.Errorf("phone_task_run on %q:\n%s", ran.device, text)
			}
			if strings.Contains(text, found.Name) || strings.Contains(text, newOne.Name) {
				t.Errorf("phone_task_run names a phone found on Wi-Fi:\n%s", text)
			}
			// phone_connect agrees: it names the phone, or fails alike.
			text, _ = cl.call(t, "phone_connect", map[string]any{"task": "Look around"})
			switch {
			case c.err != "" && !strings.HasPrefix(text, c.err):
				t.Errorf("phone_connect:\n%s", text)
			case c.want != "":
				name := map[string]string{"pixel": "Pixel 9", "waiting": waiting.Name, "connecting": connecting.Name}[c.want]
				if !strings.Contains(text, name) {
					t.Errorf("phone_connect names no %s:\n%s", name, text)
				}
			}
			if strings.Contains(text, found.Name) || strings.Contains(text, newOne.Name) {
				t.Errorf("phone_connect names a phone found on Wi-Fi:\n%s", text)
			}

			// A name that matches none.
			text, _ = cl.call(t, "phone_task_run", map[string]any{"task": "Look around", "device": "no such phone"})
			if !strings.HasPrefix(text, "error: invalid_argument") || (strings.Contains(text, found.Name) || strings.Contains(text, newOne.Name)) {
				t.Errorf("no such phone:\n%s", text)
			}
		})
	}
}
