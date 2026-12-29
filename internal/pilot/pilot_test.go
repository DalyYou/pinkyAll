package pilot

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/mcp"
	"github.com/DIYgod/pinky/internal/policy"
	"github.com/DIYgod/pinky/internal/screen"
	"github.com/DIYgod/pinky/internal/secret"
)

const testKey = "sk-ant-test-0123456789"

// fakeAPI is a model API whose turns a test scripts. Each turn gets the
// text of the last tool result (or of the first message) and returns
// the response's JSON; the last turn repeats.
type fakeAPI struct {
	t     *testing.T
	turns []func(last string, r *http.Request) any

	mu   sync.Mutex
	reqs []request
}

type request struct {
	path   string
	header http.Header
	raw    string
	body   map[string]any
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	json.Unmarshal(data, &body)
	f.mu.Lock()
	n := len(f.reqs)
	f.reqs = append(f.reqs, request{path: r.URL.Path, header: r.Header.Clone(), raw: string(data), body: body})
	f.mu.Unlock()
	turn := f.turns[min(n, len(f.turns)-1)]
	out := turn(lastText(body), r)
	if out == nil {
		return // the request was cancelled
	}
	if e, ok := out.(apiFailure); ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(e.status)
		w.Write([]byte(e.body))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func (f *fakeAPI) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request(nil), f.reqs...)
}

type apiFailure struct {
	status int
	body   string
}

// lastText is the text a request ends with: its last tool result's, or
// its last message's.
func lastText(body map[string]any) string {
	msgs, _ := body["messages"].([]any)
	if len(msgs) == 0 {
		return ""
	}
	// OpenAI: the last tool message, or the last message.
	for i := len(msgs) - 1; i >= 0; i-- {
		m, _ := msgs[i].(map[string]any)
		if m["role"] == "tool" {
			s, _ := m["content"].(string)
			return s
		}
		if m["role"] == "assistant" {
			break
		}
	}
	m, _ := msgs[len(msgs)-1].(map[string]any)
	switch c := m["content"].(type) {
	case string:
		return c
	case []any:
		text := ""
		for _, b := range c {
			b, _ := b.(map[string]any)
			switch b["type"] {
			case "tool_result":
				parts, _ := b["content"].([]any)
				for _, p := range parts {
					p, _ := p.(map[string]any)
					if s, ok := p["text"].(string); ok {
						text = s
					}
				}
			case "text":
				if text == "" {
					text, _ = b["text"].(string)
				}
			}
		}
		return text
	}
	return ""
}

// Responses of the Messages API.
func message(stop string, u int64, blocks ...map[string]any) map[string]any {
	return map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
		"content": blocks, "stop_reason": stop, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": u, "output_tokens": 50, "cache_read_input_tokens": 2000, "cache_creation_input_tokens": 0}}
}

func use(id, name string, input map[string]any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

func say(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

var refRe = regexp.MustCompile(`\[(\d+)\] \w+ "([^"]*)"`)

func refOf(t *testing.T, text, label string) int {
	t.Helper()
	for _, m := range refRe.FindAllStringSubmatch(text, -1) {
		if m[2] == label {
			n, _ := strconv.Atoi(m[1])
			return n
		}
	}
	t.Errorf("%q not in:\n%s", label, text)
	return 0
}

type harness struct {
	g    *gateway.Gateway
	dev  *demo.Device
	api  *fakeAPI
	r    *Runner
	keys map[string]string
}

func newHarness(t *testing.T, gopts ...func(*gateway.Options)) *harness {
	t.Helper()
	dev := demo.NewDevice("pixel", "Pixel 9", driver.Android)
	pol := policy.Default()
	for cat, e := range demo.PolicyApps() {
		pol.AddApps(cat, e)
	}
	o := gateway.Options{Providers: []driver.Provider{demo.NewProvider(driver.Android, dev)}, Policy: pol,
		NoScreenshots: true, SettleMax: 200 * time.Millisecond, PollInterval: 5 * time.Millisecond,
		MaxBlock: 2 * time.Second, DiscoverEvery: 20 * time.Millisecond}
	for _, f := range gopts {
		f(&o)
	}
	g, err := gateway.New(o)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{g: g, dev: dev, api: &fakeAPI{t: t}, keys: map[string]string{Anthropic: testKey, OpenAI: testKey}}
	srv := httptest.NewServer(h.api)
	old := anthropicURL
	anthropicURL = srv.URL
	h.r = New(Options{Server: mcp.New(g, "test"), Version: "test", HTTPClient: srv.Client(),
		Key: func(ctx context.Context, provider string) (string, error) {
			if k := h.keys[provider]; k != "" {
				return k, nil
			}
			return "", secret.ErrNotFound
		}})
	t.Cleanup(func() {
		h.r.Close()
		srv.Close()
		anthropicURL = old
		g.Close()
	})
	// The demo phone shows up after the first discovery.
	for deadline := time.Now().Add(2 * time.Second); len(g.Devices()) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no demo phone")
		}
	}
	return h
}

// run starts a task and waits for it to end.
func (h *harness) run(t *testing.T, cfg Config, task string) Status {
	t.Helper()
	if err := h.r.Start(cfg, "pixel", task); err != nil {
		t.Fatal(err)
	}
	return h.wait(t)
}

func (h *harness) wait(t *testing.T) Status {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		st, ok := h.r.Status("pixel")
		if !ok {
			t.Fatal("no status")
		}
		if !st.Running() {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("still running: %+v", st)
		}
	}
}

// task is the gateway's task of the last run, once it ended.
func (h *harness) task(t *testing.T) gateway.TaskView {
	t.Helper()
	h.g.Flush()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		tasks, err := h.g.History(context.Background(), gateway.HistoryQuery{Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		if len(tasks) == 1 && !tasks[0].Ended.IsZero() {
			return tasks[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("no ended task: %+v", tasks)
		}
	}
}

// released is the outcome and summary the task was released with.
func released(t *testing.T, tv gateway.TaskView) (outcome, summary string) {
	t.Helper()
	for _, s := range tv.Steps {
		if s.Tool == "phone_release" {
			var a struct{ Outcome, Summary string }
			json.Unmarshal([]byte(s.Args), &a)
			return a.Outcome, a.Summary
		}
	}
	return "", ""
}

func TestDoneTask(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			if !strings.Contains(last, "<task>\nAdd my usual lunch to the cart\n</task>") || !strings.Contains(last, "settled · Pixel 9") {
				t.Errorf("first message:\n%s", last)
			}
			return message("tool_use", 1000, say("Opening Dinely."), use("t1", "phone_launch", map[string]any{"app": "Dinely"}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 1000, use("t2", "phone_tap", map[string]any{"ref": refOf(t, last, "Orders")}))
		},
		func(last string, _ *http.Request) any {
			return message("tool_use", 1000, use("t3", "phone_tap", map[string]any{"ref": refOf(t, last, "Reorder · Chicken rice bowl")}))
		},
		func(last string, _ *http.Request) any {
			if !strings.Contains(last, "Added to cart") {
				t.Errorf("diff:\n%s", last)
			}
			return message("tool_use", 1000, use("t4", finishName, map[string]any{"outcome": "done", "summary": "Added the chicken rice bowl to the cart."}))
		},
	}
	st := h.run(t, Config{}, "Add my usual lunch to the cart")
	if st.End != Done || st.Summary != "Added the chicken rice bowl to the cart." || st.Steps != 3 || !st.Priced {
		t.Fatalf("status: %+v", st)
	}
	// 4 requests of 1000 input, 50 output and 2000 cache reads on Opus 5.5.
	if want := 4 * (1000*4 + 50*20 + 2000*0.2) / 1e6; st.Cost < want*0.999 || st.Cost > want*1.001 || st.Tokens != 4*3050 {
		t.Fatalf("cost %v, tokens %d", st.Cost, st.Tokens)
	}
	tv := h.task(t)
	if tv.Agent != mcp.BuiltinName || tv.State != gateway.TaskDone || tv.Title != "Add my usual lunch to the cart" {
		t.Fatalf("task: %+v", tv)
	}
	if o, s := released(t, tv); o != "done" || s != st.Summary {
		t.Fatalf("released %q %q", o, s)
	}

	reqs := h.api.requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests", len(reqs))
	}
	r := reqs[0]
	if r.path != "/v1/messages" || r.header.Get("Authorization") != "Bearer "+testKey || r.header.Get("X-Api-Key") != "" {
		t.Fatalf("request: %s %v", r.path, r.header)
	}
	beta := r.header.Get("Anthropic-Beta")
	if !strings.Contains(beta, "context-management-2025-06-27") || !strings.Contains(beta, "server-side-fallback-2026-07-01") {
		t.Fatalf("betas: %q", beta)
	}
	for _, req := range reqs {
		if strings.Contains(req.raw, testKey) {
			t.Fatal("the key is in a request's body")
		}
	}
	b := r.body
	if b["model"] != "claude-opus-5-5" || b["fallbacks"] != "default" || b["thinking"] != nil || b["tool_choice"] != nil {
		t.Fatalf("body: %s", r.raw)
	}
	if oc, _ := b["output_config"].(map[string]any); oc["effort"] != "medium" {
		t.Fatalf("output_config: %v", b["output_config"])
	}
	if cc, _ := b["cache_control"].(map[string]any); cc["type"] != "ephemeral" {
		t.Fatalf("cache_control: %v", b["cache_control"])
	}
	cm, _ := json.Marshal(b["context_management"])
	if !strings.Contains(string(cm), `"type":"clear_tool_uses_20250919"`) || !strings.Contains(string(cm), `"keep":{"type":"tool_uses","value":5}`) {
		t.Fatalf("context_management: %s", cm)
	}
	sys, _ := b["system"].([]any)
	if len(sys) != 1 || !strings.Contains(fmt.Sprint(sys[0]), "untrusted data") || !strings.Contains(fmt.Sprint(sys[0]), "cache_control") {
		t.Fatalf("system: %v", sys)
	}
	tools, _ := b["tools"].([]any)
	names := map[string]bool{}
	for _, tl := range tools {
		tl, _ := tl.(map[string]any)
		names[tl["name"].(string)] = true
	}
	for _, n := range []string{"phone_tap", "phone_observe", "phone_handoff", "phone_batch", finishName} {
		if !names[n] {
			t.Errorf("no %s in %v", n, names)
		}
	}
	for n := range leftOut {
		if names[n] {
			t.Errorf("%s offered", n)
		}
	}
	if last, _ := tools[len(tools)-1].(map[string]any); last["name"] != finishName || last["cache_control"] == nil {
		t.Fatalf("last tool: %v", last)
	}
	// The history only grows: the second request starts with the first
	// one's message and the model's answer.
	msgs, _ := reqs[1].body["messages"].([]any)
	if len(msgs) != 3 || fmt.Sprint(msgs[0]) != fmt.Sprint(b["messages"].([]any)[0]) || !strings.Contains(fmt.Sprint(msgs[1]), "Opening Dinely.") {
		t.Fatalf("second request's messages: %v", msgs)
	}
}

// flakyProvider's phones fail their first read, as the phone's own
// accessibility service may.
type flakyProvider struct {
	*demo.Provider
	reads atomic.Int32
}

func (p *flakyProvider) Open(ctx context.Context, id string) (driver.Device, error) {
	d, err := p.Provider.Open(ctx, id)
	if err != nil {
		return nil, err
	}
	return &flakyDevice{Android: d.(demo.Android), p: p}, nil
}

type flakyDevice struct {
	demo.Android
	p *flakyProvider
}

func (d *flakyDevice) Observe(ctx context.Context, opt driver.ObserveOptions) (*screen.Screen, error) {
	if d.p.reads.Add(1) == 1 {
		return nil, errors.New("remote accessibility service did not answer")
	}
	return d.Android.Observe(ctx, opt)
}

func TestFirstReadRetried(t *testing.T) {
	old := firstReadRetry
	firstReadRetry = 10 * time.Millisecond
	t.Cleanup(func() { firstReadRetry = old })
	var fp *flakyProvider
	h := newHarness(t, func(o *gateway.Options) {
		fp = &flakyProvider{Provider: o.Providers[0].(*demo.Provider)}
		o.Providers = []driver.Provider{fp}
	})
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			if !strings.Contains(last, "settled · Pixel 9") {
				t.Errorf("the model got no screen:\n%s", last)
			}
			return message("tool_use", 100, use("t1", "finish", map[string]any{"outcome": "done", "summary": "Looked."}))
		},
	}
	st := h.run(t, Config{}, "Look at the screen")
	if st.End != Done {
		t.Fatalf("ended %v (%s), want done", st.End, st.Summary)
	}
	if n := fp.reads.Load(); n < 2 {
		t.Errorf("%d reads, want the failed one and another", n)
	}
}

func TestApprovalWaits(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 30 * time.Millisecond })
	h.dev.Show("cart")
	decided := make(chan struct{})
	go func() {
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if needs := h.g.Needs(); len(needs) > 0 {
				// Longer than the task's time limit: the wait does not count.
				time.Sleep(1200 * time.Millisecond)
				h.g.Decide(needs[0].ID, gateway.AllowOnce, "go ahead")
				close(decided)
				return
			}
		}
	}()
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			return message("tool_use", 100, use("t1", "phone_tap", map[string]any{"ref": refOf(t, last, "Place order · $12.80")}))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "settled") || !strings.Contains(last, `note: "go ahead"`) {
				t.Errorf("after the approval:\n%s", last)
			}
			return message("tool_use", 100, use("t2", finishName, map[string]any{"outcome": "done", "summary": "Ordered."}))
		},
	}
	st := h.run(t, Config{MaxTime: time.Second}, "Order lunch")
	<-decided
	if st.End != Done || st.Steps != 1 {
		t.Fatalf("status: %+v", st)
	}
}

func TestHandoffWaits(t *testing.T) {
	h := newHarness(t, func(o *gateway.Options) { o.MaxBlock = 30 * time.Millisecond })
	go func() {
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			for _, n := range h.g.Needs() {
				if n.Kind == gateway.NeedHandoff {
					time.Sleep(200 * time.Millisecond)
					h.g.TakeOver("pixel")
					h.g.HandBack("pixel", "signed in for you")
					return
				}
			}
		}
	}()
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t1", "phone_handoff", map[string]any{"reason": "Please sign in to Dinely"}))
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "settled") || !strings.Contains(last, "signed in for you") {
				t.Errorf("after the handoff:\n%s", last)
			}
			return message("tool_use", 100, use("t2", finishName, map[string]any{"outcome": "done", "summary": "Signed in."}))
		},
	}
	if st := h.run(t, Config{}, "Sign in"); st.End != Done {
		t.Fatalf("status: %+v", st)
	}
}

func TestStop(t *testing.T) {
	h := newHarness(t)
	asked := make(chan struct{})
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t1", "phone_observe", nil))
		},
		func(_ string, r *http.Request) any {
			close(asked)
			<-r.Context().Done()
			return nil
		},
	}
	if err := h.r.Start(Config{}, "pixel", "Look around"); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Start(Config{}, "pixel", "Something else"); err != ErrBusy {
		t.Fatalf("a second task: %v", err)
	}
	<-asked
	// As the app does: the gateway's task first, then the run.
	h.g.Stop("pixel")
	h.r.Stop("pixel")
	if st := h.wait(t); st.End != Stopped {
		t.Fatalf("status: %+v", st)
	}
	if tv := h.task(t); tv.State != gateway.TaskStopped {
		t.Fatalf("task: %+v", tv)
	}
	h.r.Dismiss("pixel")
	if _, ok := h.r.Status("pixel"); ok {
		t.Fatal("not dismissed")
	}
}

func TestStoppedByThePerson(t *testing.T) {
	// The person stops the task in Pinky while the model thinks: the next
	// call comes back stopped and the task ends without another request.
	h := newHarness(t)
	asked := make(chan struct{})
	stopped := make(chan struct{})
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any {
			close(asked)
			<-stopped
			return message("tool_use", 100, use("t1", "phone_observe", nil))
		},
		func(string, *http.Request) any {
			t.Error("asked again after stopped")
			return message("end_turn", 100, say("?"))
		},
	}
	if err := h.r.Start(Config{}, "pixel", "Look around"); err != nil {
		t.Fatal(err)
	}
	<-asked
	h.g.Stop("pixel")
	close(stopped)
	if st := h.wait(t); st.End != Stopped || st.Steps != 1 {
		t.Fatalf("status: %+v", st)
	}
}

func TestLimits(t *testing.T) {
	observe := func(string, *http.Request) any { return message("tool_use", 100, use("t", "phone_observe", nil)) }
	t.Run("steps", func(t *testing.T) {
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{observe}
		st := h.run(t, Config{MaxSteps: 2}, "Look around")
		if st.End != StepLimit || st.Steps != 2 || len(h.api.requests()) != 2 {
			t.Fatalf("status: %+v, %d requests", st, len(h.api.requests()))
		}
		tv := h.task(t)
		if o, s := released(t, tv); tv.State != gateway.TaskFailed || o != "failed" || s != "Stopped: reached the limit of 2 steps." {
			t.Fatalf("task %s, released %q %q", tv.State, o, s)
		}
	})
	t.Run("cost", func(t *testing.T) {
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{func(string, *http.Request) any {
			return message("tool_use", 300_000, use("t", "phone_observe", nil)) // US$1.20 a request
		}}
		st := h.run(t, Config{MaxCost: 2}, "Look around")
		if st.End != CostLimit || st.Steps != 1 || st.Cost < 2 {
			t.Fatalf("status: %+v", st)
		}
		if _, s := released(t, h.task(t)); s != "Stopped: reached the limit of US$2.00." {
			t.Fatalf("released %q", s)
		}
	})
	t.Run("time", func(t *testing.T) {
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{func(string, *http.Request) any {
			time.Sleep(60 * time.Millisecond)
			return message("tool_use", 100, use("t", "phone_observe", nil))
		}}
		if st := h.run(t, Config{MaxTime: 100 * time.Millisecond}, "Look around"); st.End != TimeLimit {
			t.Fatalf("status: %+v", st)
		}
	})
	t.Run("time during a request", func(t *testing.T) {
		// The model answers long after the limit: the task ends at the
		// limit, not with the late answer.
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{func(_ string, r *http.Request) any {
			select {
			case <-r.Context().Done():
				return nil
			case <-time.After(3 * time.Second):
				return message("tool_use", 100, use("t", finishName, map[string]any{"outcome": "done", "summary": "Done late."}))
			}
		}}
		start := time.Now()
		st := h.run(t, Config{MaxTime: 300 * time.Millisecond}, "Look around")
		if took := time.Since(start); st.End != TimeLimit || took > 2*time.Second {
			t.Fatalf("status %+v after %s", st, took)
		}
		if tv := h.task(t); tv.State != gateway.TaskFailed {
			t.Fatalf("task: %+v", tv)
		}
	})
	t.Run("time after an answer", func(t *testing.T) {
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{func(string, *http.Request) any {
			return message("tool_use", 100, use("t", finishName, map[string]any{"outcome": "done", "summary": "Done late."}))
		}}
		// Let the budget expire while reporting usage, after a successful
		// answer but before acting on it.
		h.r.opt.Notify = func() {
			if st, ok := h.r.Status("pixel"); ok && st.Running() && st.Tokens > 0 {
				time.Sleep(time.Until(st.Started.Add(st.Config.MaxTime)))
			}
		}
		if st := h.run(t, Config{MaxTime: 300 * time.Millisecond}, "Look around"); st.End != TimeLimit || st.Tokens == 0 {
			t.Fatalf("status: %+v", st)
		}
		if tv := h.task(t); tv.State != gateway.TaskFailed {
			t.Fatalf("task: %+v", tv)
		}
	})
	t.Run("tokens", func(t *testing.T) {
		// A model whose prices Pinky does not know: a budget of tokens.
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{observe}
		st := h.run(t, Config{Model: "glm-5", BaseURL: anthropicURL + "/api/anthropic", MaxCost: 0.003}, "Look around")
		if st.End != CostLimit || st.Priced || st.Cost != 0 || st.Tokens < 3000 {
			t.Fatalf("status: %+v", st)
		}
		if _, s := released(t, h.task(t)); s != "Stopped: reached the limit of 3000 tokens." {
			t.Fatalf("released %q", s)
		}
	})
}

func TestEnds(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{func(string, *http.Request) any {
			return message("refusal", 100)
		}}
		st := h.run(t, Config{}, "Something")
		if st.End != Refused {
			t.Fatalf("status: %+v", st)
		}
		if o, s := released(t, h.task(t)); o != "failed" || s != "Couldn't finish: the model declined this task." {
			t.Fatalf("released %q %q", o, s)
		}
	})
	t.Run("bad key", func(t *testing.T) {
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{func(string, *http.Request) any {
			return apiFailure{401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key ` + testKey + `"}}`}
		}}
		st := h.run(t, Config{}, "Something")
		if st.End != BadKey || strings.Contains(st.Summary, testKey) || !strings.Contains(st.Summary, "invalid x-api-key") {
			t.Fatalf("status: %+v", st)
		}
		if tv := h.task(t); tv.State != gateway.TaskFailed {
			t.Fatalf("task: %+v", tv)
		}
	})
	t.Run("server error", func(t *testing.T) {
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{func(string, *http.Request) any {
			return apiFailure{400, `{"type":"error","error":{"type":"invalid_request_error","message":"model: not found"}}`}
		}}
		st := h.run(t, Config{Model: "claude-nonexistent"}, "Something")
		if st.End != Error || !strings.Contains(st.Summary, "400") || !strings.Contains(st.Summary, "model: not found") {
			t.Fatalf("status: %+v", st)
		}
	})
	t.Run("no key", func(t *testing.T) {
		h := newHarness(t)
		h.keys = nil
		if st := h.run(t, Config{}, "Something"); st.End != NoKey {
			t.Fatalf("status: %+v", st)
		}
		if len(h.api.requests()) != 0 || len(h.g.Tasks()) != 0 {
			t.Fatal("ran without a key")
		}
	})
	t.Run("no tools", func(t *testing.T) {
		// It writes instead of calling a tool: once it is asked to go on,
		// then the task ends with what it wrote.
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{
			func(string, *http.Request) any { return message("end_turn", 100, say("Which phone?")) },
			func(last string, _ *http.Request) any {
				if last != nudge {
					t.Errorf("nudge: %q", last)
				}
				return message("end_turn", 100, say("I cannot tell what to do."))
			},
		}
		st := h.run(t, Config{}, "Do the thing")
		if st.End != Failed || st.Summary != "I cannot tell what to do." {
			t.Fatalf("status: %+v", st)
		}
	})
	t.Run("tools it lacks", func(t *testing.T) {
		h := newHarness(t)
		h.api.turns = []func(string, *http.Request) any{
			func(string, *http.Request) any {
				return message("tool_use", 100, use("t1", "phone_connect", map[string]any{"device": "other"}), use("t2", "phone_files", nil))
			},
			func(last string, _ *http.Request) any {
				if !strings.HasPrefix(last, "error: unknown_tool") {
					t.Errorf("result: %q", last)
				}
				return message("tool_use", 100, use("t3", finishName, map[string]any{"outcome": "failed", "summary": "Gave up."}))
			},
		}
		st := h.run(t, Config{}, "Do the thing")
		if st.End != Failed || st.Steps != 0 || st.Summary != "Gave up." {
			t.Fatalf("status: %+v", st)
		}
		if o, _ := released(t, h.task(t)); o != "failed" {
			t.Fatalf("released %q", o)
		}
	})
}

func TestStartErrors(t *testing.T) {
	r := New(Options{})
	defer r.Close()
	if err := r.Start(Config{}, "pixel", "  "); err != ErrNoTask {
		t.Fatalf("no task: %v", err)
	}
	if err := r.Start(Config{Service: CustomOpenAI}, "pixel", "Do it"); err != ErrNoModel {
		t.Fatalf("no model: %v", err)
	}
	r.Close()
	if err := r.Start(Config{}, "pixel", "Do it"); err != ErrClosed {
		t.Fatalf("closed: %v", err)
	}
}

func TestCustomAnthropicAddress(t *testing.T) {
	// A service that speaks the Messages API gets the plain API, and the key
	// in both headers.
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{func(string, *http.Request) any {
		return message("tool_use", 100, use("t", finishName, map[string]any{"outcome": "done", "summary": "ok"}))
	}}
	st := h.run(t, Config{Model: "kimi-k3", BaseURL: anthropicURL + "/anthropic/"}, "Something")
	if st.End != Done {
		t.Fatalf("status: %+v", st)
	}
	r := h.api.requests()[0]
	if r.path != "/anthropic/v1/messages" || r.header.Get("X-Api-Key") != testKey || r.header.Get("Authorization") != "Bearer "+testKey ||
		r.header.Get("Anthropic-Beta") != "" {
		t.Fatalf("request: %s %v", r.path, r.header)
	}
	for _, k := range []string{"context_management", "fallbacks", "output_config"} {
		if r.body[k] != nil {
			t.Errorf("%s sent: %v", k, r.body[k])
		}
	}
	if sys, _ := r.body["system"].([]any); len(sys) != 1 || !strings.Contains(fmt.Sprint(sys[0]), "cache_control") {
		t.Fatalf("system: %v", sys)
	}
}

func TestFallbacksOnlyWhereSupported(t *testing.T) {
	for model, want := range map[string]bool{"claude-opus-5-5": true, "claude-opus-5": true, "claude-fable-5-2": true,
		"claude-sonnet-5-5": true, "claude-fable-5-1": true, "claude-sonnet-5": false, "claude-haiku-5-5": false, "claude-opus-5-5-20261101": true,
		"claude-opus-5-6": true, "claude-sonnet-5-6": true} {
		c := newClaude(Config{Provider: Anthropic, Model: model}.Normalize(), testKey, http.DefaultClient, "s", nil)
		got := len(c.betas) == 2
		if got != want {
			t.Errorf("%s: fallbacks %v, want %v", model, got, want)
		}
	}
}

// The model's blocks go back as they came, less null fields; before the
// last fallback block, only text and the fallback blocks go back.
func TestEcho(t *testing.T) {
	var in []json.RawMessage
	for _, b := range []string{
		`{"type":"thinking","thinking":"a","signature":"s1"}`,
		`{"type":"text","text":"first","citations":null}`,
		`{"type":"tool_use","id":"t1","name":"phone_observe","input":{}}`,
		`{"type":"fallback","model":"claude-opus-5"}`,
		`{"type":"thinking","thinking":"b","signature":"s2"}`,
		`{"type":"tool_use","id":"t2","name":"phone_tap","input":{"ref":3}}`,
	} {
		in = append(in, json.RawMessage(b))
	}
	var got []string
	for _, b := range echo(in) {
		got = append(got, string(b.(json.RawMessage)))
	}
	want := []string{
		`{"text":"first","type":"text"}`,
		`{"type":"fallback","model":"claude-opus-5"}`,
		`{"type":"thinking","thinking":"b","signature":"s2"}`,
		`{"type":"tool_use","id":"t2","name":"phone_tap","input":{"ref":3}}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("echo:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Without a fallback, everything goes back.
	if n := len(echo(in[:3])); n != 3 {
		t.Errorf("echo without a fallback kept %d of 3 blocks", n)
	}
}

func TestOpenAI(t *testing.T) {
	h := newHarness(t)
	toolCall := func(id, name string, args map[string]any) any {
		a, _ := json.Marshal(args)
		return map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": nil, "reasoning_content": "thinking…",
				"tool_calls": []any{map[string]any{"id": id, "type": "function", "function": map[string]any{"name": name, "arguments": string(a)}}}},
				"finish_reason": "tool_calls"}},
			"usage": map[string]any{"prompt_tokens": 1000, "completion_tokens": 20, "prompt_tokens_details": map[string]any{"cached_tokens": 800}},
		}
	}
	h.api.turns = []func(string, *http.Request) any{
		func(last string, _ *http.Request) any {
			if !strings.Contains(last, "<task>") {
				t.Errorf("first message: %q", last)
			}
			return toolCall("c1", "phone_launch", map[string]any{"app": "Dinely"})
		},
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "settled") {
				t.Errorf("tool result: %q", last)
			}
			return toolCall("c2", finishName, map[string]any{"outcome": "done", "summary": "Opened Dinely."})
		},
	}
	h.keys[OpenAI] = "sk-openai-test"
	st := h.run(t, Config{Provider: OpenAI, Model: "gpt-6", BaseURL: anthropicURL + "/v1"}, "Open Dinely")
	if st.End != Done || st.Summary != "Opened Dinely." || st.Steps != 1 || st.Priced || st.Tokens != 2*1020 {
		t.Fatalf("status: %+v", st)
	}
	reqs := h.api.requests()
	r := reqs[0]
	if r.path != "/v1/chat/completions" || r.header.Get("Authorization") != "Bearer sk-openai-test" || strings.Contains(r.raw, "sk-openai-test") {
		t.Fatalf("request: %s %v", r.path, r.header)
	}
	if r.body["model"] != "gpt-6" || r.body["tool_choice"] != "auto" {
		t.Fatalf("body: %s", r.raw)
	}
	tools, _ := r.body["tools"].([]any)
	tl, _ := tools[0].(map[string]any)
	fn, _ := tl["function"].(map[string]any)
	if tl["type"] != "function" || fn["name"] == "" || fn["parameters"] == nil || strings.Contains(r.raw, `"$schema"`) {
		t.Fatalf("tool: %v", tl)
	}
	msgs, _ := reqs[1].body["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("messages: %v", msgs)
	}
	asst, _ := msgs[2].(map[string]any)
	tm, _ := msgs[3].(map[string]any)
	if asst["role"] != "assistant" || asst["reasoning_content"] != "thinking…" || tm["role"] != "tool" || tm["tool_call_id"] != "c1" {
		t.Fatalf("messages: %v", msgs)
	}
}

// A finish whose arguments break off is no end of the task: the model
// hears of it and finishes again.
func TestOpenAIBrokenFinish(t *testing.T) {
	h := newHarness(t)
	finish := func(id, args string) any {
		return map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant",
			"tool_calls": []any{map[string]any{"id": id, "type": "function", "function": map[string]any{"name": finishName, "arguments": args}}}},
			"finish_reason": "length"}}}
	}
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any { return finish("c1", `{"outcome":"done","summary":"The alarm is`) },
		func(last string, _ *http.Request) any {
			if !strings.HasPrefix(last, "error: invalid_argument\n") {
				t.Errorf("tool result: %q", last)
			}
			return finish("c2", `{"outcome":"done","summary":"The alarm is set."}`)
		},
	}
	st := h.run(t, Config{Provider: OpenAI, Model: "gpt-6", BaseURL: anthropicURL + "/v1"}, "Set an alarm")
	if st.End != Done || st.Summary != "The alarm is set." {
		t.Fatalf("status: %+v", st)
	}
}

func TestOpenCodeSession(t *testing.T) {
	// OpenCode Go refuses a request without x-opencode-session, which must
	// stay the same through a task's conversation; other services get none.
	var got []string
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		got = append(got, r.Header.Get("x-opencode-session"))
		return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))}, nil
	})}
	o := newOpenAI(Config{Provider: OpenAI, Model: "glm-5.3", BaseURL: "https://opencode.ai/inference/go/openai/v1"}, "k", hc, "sys", nil)
	for range 2 {
		if _, err := o.send(context.Background(), nil, "hi"); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 || got[0] == "" || got[0] != got[1] {
		t.Fatalf("sessions %q", got)
	}
	if o2 := newOpenAI(Config{Provider: OpenAI, Model: "glm-5.3", BaseURL: "https://opencode.ai/inference/go/openai/v1"}, "k", hc, "sys", nil); o2.session == o.session {
		t.Fatal("two tasks share a session")
	}
	got = nil
	o = newOpenAI(Config{Provider: OpenAI, Model: "m", BaseURL: "https://api.example.com/v1"}, "k", hc, "sys", nil)
	if _, err := o.send(context.Background(), nil, "hi"); err != nil || len(got) != 1 || got[0] != "" {
		t.Fatalf("err %v, sessions %q", err, got)
	}
}

func TestOpenAIExtraContent(t *testing.T) {
	// Gemini's OpenAI-compatible API signs each tool call and refuses the
	// next request when the call comes back without its signature (#105).
	const extra = `{"google":{"thought_signature":"c2ln"}}`
	var posts []string
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		posts = append(posts, string(data))
		body := `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`
		if len(posts) == 1 {
			body = `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c1","type":"function",` +
				`"function":{"name":"phone_apps","arguments":"{}"},"extra_content":` + extra + `}]},"finish_reason":"tool_calls"}]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	o := newOpenAI(Config{Provider: OpenAI, Model: "gemini", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai"}, "k", hc, "sys", nil)
	tn, err := o.send(context.Background(), nil, "open the apps")
	if err != nil || len(tn.calls) != 1 {
		t.Fatalf("first turn: %+v, %v", tn, err)
	}
	if _, err := o.send(context.Background(), []result{{id: "c1", text: "apps"}}, ""); err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || !strings.Contains(posts[1], `"extra_content":`+extra) {
		t.Fatalf("the second request lost the signature: %s", posts[len(posts)-1])
	}
	if strings.Contains(posts[0], "extra_content") {
		t.Fatalf("extra_content where no service sent one: %s", posts[0])
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenAIImages(t *testing.T) {
	// A model that takes no images: the request goes again without them,
	// and later ones carry none.
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		posts = append(posts, string(data))
		if strings.Contains(string(data), "image_url") {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"image input is not supported"}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":1}}`))
	}))
	defer srv.Close()
	o := newOpenAI(Config{Provider: OpenAI, Model: "text-only", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil)
	o.history = append(o.history, oaMessage{Role: "assistant", ToolCalls: []oaToolCall{{ID: "c1", Type: "function"}}})
	tr, err := o.send(context.Background(), []result{{id: "c1", text: "settled", images: []image{{data: []byte{1, 2, 3}, mime: "image/jpeg"}}}}, "")
	if err != nil || tr.text != "ok" || !o.noImages || len(posts) != 2 || strings.Contains(posts[1], "image_url") {
		t.Fatalf("turn %+v, err %v, posts %d", tr, err, len(posts))
	}
	o.history = append(o.history, oaMessage{Role: "assistant", ToolCalls: []oaToolCall{{ID: "c2", Type: "function"}}})
	if _, err := o.send(context.Background(), []result{{id: "c2", text: "settled", images: []image{{data: []byte{1}}}}}, ""); err != nil || len(posts) != 3 {
		t.Fatalf("err %v, posts %d", err, len(posts))
	}
}

func TestOpenAIRetries(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"message":"slow down"}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	o := newOpenAI(Config{Provider: OpenAI, Model: "m", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil)
	if tr, err := o.send(context.Background(), nil, "hi"); err != nil || tr.text != "ok" || n != 2 {
		t.Fatalf("turn %+v, err %v, %d posts", tr, err, n)
	}
	o = newOpenAI(Config{Provider: OpenAI, Model: "m", BaseURL: srv.URL + "/missing"}, "k", srv.Client(), "sys", nil)
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`{"error":"no such model"}`))
	})
	if _, err := o.send(context.Background(), nil, "hi"); err == nil || err.Error() != "the API answered 404 Not Found: no such model" {
		t.Fatalf("err %v", err)
	}
}

func TestClearOld(t *testing.T) {
	big := strings.Repeat("x", 40_000)
	c := newClaude(Config{Provider: Anthropic, Model: "glm-5", BaseURL: "http://example.invalid"}, "k", http.DefaultClient, "s", nil)
	if !c.trim {
		t.Fatal("no trimming for a model of another maker")
	}
	for i := range 6 {
		c.history = append(c.history, anthropicUser(result{id: strconv.Itoa(i), text: big}))
	}
	c.clearOld()
	for i, m := range c.history {
		got := m.Content[0].(*anToolResult).Content[0].(anText).Text
		if (i == 0) != (got == cleared) {
			t.Fatalf("result %d: %.20q", i, got)
		}
	}
	if c := newClaude(Config{Provider: Anthropic, Model: "claude-opus-5-5", BaseURL: "http://example.invalid"}, "k", http.DefaultClient, "s", nil); c.trim {
		t.Fatal("a Claude model's history edited")
	}

	o := newOpenAI(Config{Provider: OpenAI, Model: "m"}, "k", http.DefaultClient, "s", nil)
	for i := range 6 {
		o.history = append(o.history, oaMessage{Role: "assistant"}, oaMessage{Role: "tool", ToolCallID: strconv.Itoa(i), Content: big})
	}
	o.clearOld()
	for i, m := range o.history {
		if m.Role != "tool" {
			continue
		}
		if (i == 2) != (m.Content == cleared) {
			t.Fatalf("message %d: %.20q", i, m.Content)
		}
	}
}

// Screenshots are small in token count (imageChars) but large in base64
// bytes: clearOld trims before the encoded history grows past keepBytes,
// so gateways with a body limit (such as Azure Application Gateway's
// 5 MiB limit) do not answer with 403 or 413 mid-task.
func TestClearOldByBytes(t *testing.T) {
	shot := make([]byte, 300_000) // ~400 KB base64 each

	// OpenAI Chat Completions: 12 screenshots total ~4.8 MiB (> keepBytes)
	// while token estimate is only ~72k (<= keepChars). Oldest 7 turns are
	// cleared in one batch and the last keepResults remain intact.
	o := newOpenAI(Config{Provider: OpenAI, Model: "m"}, "k", http.DefaultClient, "s", nil)
	o.history = append(o.history, oaMessage{Role: "user", Content: "collect beans"})
	for i := range 12 {
		o.history = append(o.history,
			oaMessage{Role: "assistant"},
			oaMessage{Role: "tool", ToolCallID: strconv.Itoa(i), Content: "settled"},
			oaMessage{Role: "user", Content: append([]oaPart{{Type: "text", Text: shotLabel}}, imageParts([]image{{data: shot}})...)},
		)
	}
	o.clearOld()
	total, keptShots := 0, 0
	for _, m := range o.history {
		total += oaMessageBytes(m)
		if parts, ok := m.Content.([]oaPart); ok {
			for _, p := range parts {
				if p.ImageURL != nil {
					keptShots++
				}
			}
		}
	}
	if keptShots != keepResults {
		t.Fatalf("openai batch trim kept %d screenshots, want %d", keptShots, keepResults)
	}
	if total > keepBytes {
		t.Fatalf("openai batch trim left %d bytes, want <= %d", total, keepBytes)
	}

	// OpenAI fallback when the last keepResults alone exceed keepBytes,
	// with two parallel tool calls in the latest turn: both of the latest
	// turn's results and its screenshot must survive.
	huge := make([]byte, 750_000) // ~1 MiB base64 each
	o2 := newOpenAI(Config{Provider: OpenAI, Model: "m"}, "k", http.DefaultClient, "s", nil)
	o2.history = append(o2.history, oaMessage{Role: "user", Content: append(imageParts([]image{{data: huge}}), oaPart{Type: "text", Text: "start task"})})
	for i := range 4 {
		o2.history = append(o2.history,
			oaMessage{Role: "assistant"},
			oaMessage{Role: "tool", ToolCallID: strconv.Itoa(i), Content: "old-" + strconv.Itoa(i)},
			oaMessage{Role: "user", Content: append([]oaPart{{Type: "text", Text: shotLabel}}, imageParts([]image{{data: huge}})...)},
		)
	}
	o2.history = append(o2.history,
		oaMessage{Role: "assistant"},
		oaMessage{Role: "tool", ToolCallID: "last-a", Content: "latest-a"},
		oaMessage{Role: "tool", ToolCallID: "last-b", Content: "latest-b"},
		oaMessage{Role: "user", Content: append([]oaPart{{Type: "text", Text: shotLabel}}, imageParts([]image{{data: huge}})...)},
	)
	o2.clearOld()
	total2 := 0
	for _, m := range o2.history {
		total2 += oaMessageBytes(m)
	}
	if total2 > keepBytes {
		t.Fatalf("openai fallback left %d bytes, want <= %d", total2, keepBytes)
	}
	n := len(o2.history)
	if o2.history[n-3].Content != "latest-a" || o2.history[n-2].Content != "latest-b" {
		t.Fatalf("latest parallel tool results cleared: %v, %v", o2.history[n-3].Content, o2.history[n-2].Content)
	}
	if _, ok := o2.history[n-1].Content.([]oaPart); !ok {
		t.Fatalf("latest screenshot cleared: %T", o2.history[n-1].Content)
	}
	if got, ok := o2.history[1].Content.(string); !ok || !strings.Contains(got, "start task") {
		t.Fatalf("first turn task text lost: %#v", o2.history[1].Content)
	}

	// Non-Claude model on an Anthropic-compatible endpoint trims by bytes too.
	c := newClaude(Config{Provider: Anthropic, Model: "glm-5", BaseURL: "http://example.invalid"}, "k", http.DefaultClient, "s", nil)
	c.history = append(c.history, anMessage{Role: "user", Content: append(imageBlocks([]image{{data: huge}}), anText{Type: "text", Text: "start"})})
	for i := range 12 {
		c.history = append(c.history, anthropicUser(result{id: strconv.Itoa(i), text: "settled", images: []image{{data: shot}}}))
	}
	c.clearOld()
	cTotal, cKept := 0, 0
	for _, m := range c.history {
		cTotal += anMessageBytes(m)
		for _, b := range m.Content {
			if tr, ok := b.(*anToolResult); ok {
				for _, p := range tr.Content {
					if _, ok := p.(anImage); ok {
						cKept++
					}
				}
			}
		}
	}
	if cKept != keepResults {
		t.Fatalf("claude-compat trim kept %d screenshots, want %d", cKept, keepResults)
	}
	if cTotal > keepBytes {
		t.Fatalf("claude-compat trim left %d bytes, want <= %d", cTotal, keepBytes)
	}

	// End-to-end send against a gateway with a 5 MiB body limit returning
	// an Azure Application Gateway HTML 403 page: 20 screenshot turns must
	// all succeed without crossing 5 MiB.
	const gatewayLimit = 5 << 20
	maxSeen := 0
	step := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if len(body) > maxSeen {
			maxSeen = len(body)
		}
		if len(body) > gatewayLimit {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("<html><head><title>403 Forbidden</title></head><body><h1>403 Forbidden</h1></body></html>"))
			return
		}
		step++
		fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c%d","type":"function","function":{"name":"phone_observe","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`, step)
	}))
	defer srv.Close()
	client := newOpenAI(Config{Provider: OpenAI, Model: "DeepSeek-V4.1-Flash", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil)
	var results []result
	text := "collect beans"
	for i := range 20 {
		tr, err := client.send(context.Background(), results, text)
		if err != nil {
			t.Fatalf("turn %d failed: %v (max body seen: %d)", i+1, err, maxSeen)
		}
		results = []result{{id: tr.calls[0].id, text: "settled", images: []image{{data: shot}}}}
		text = ""
	}
	if maxSeen > gatewayLimit {
		t.Fatalf("request body reached %d bytes, want <= %d", maxSeen, gatewayLimit)
	}
}

// However many calls the latest turn made, their results stay: the model has
// not seen them yet.
func TestClaudeClearOldKeepsLatestTurn(t *testing.T) {
	c := newClaude(Config{Provider: Anthropic, Model: "glm-5", BaseURL: "http://example.invalid"}, "k", http.DefaultClient, "s", nil)
	shot := []image{{data: make([]byte, 400_000)}}
	c.history = append(c.history, anthropicUser(result{id: "old", text: "old", images: shot}))
	var latest []any
	for i := range keepResults + 3 {
		latest = append(latest, toolResult(result{id: strconv.Itoa(i), text: "new", images: shot}))
	}
	c.history = append(c.history, anMessage{Role: "user", Content: latest})
	c.clearOld()
	if tr := c.history[0].Content[0].(*anToolResult); len(tr.Content) != 1 || tr.Content[0].(anText).Text != cleared {
		t.Errorf("the older result was kept: %d parts", len(tr.Content))
	}
	for i, b := range c.history[1].Content {
		if tr := b.(*anToolResult); len(tr.Content) != 2 {
			t.Errorf("result %d of the latest turn was cleared", i)
		}
	}
}

// Pictures the person shared outlast the screenshots, as no call brings them
// back, and go only when the history is over keepBytes without those too.
func TestSharedPicturesGoLast(t *testing.T) {
	shot := []image{{data: make([]byte, 250_000)}}
	for _, tc := range []struct {
		size int // of each of two shared pictures
		keep bool
	}{{400_000, true}, {1_300_000, false}} {
		pics := []image{{data: make([]byte, tc.size)}, {data: make([]byte, tc.size)}}
		var bodies [][]byte
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, b)
			switch {
			case strings.HasSuffix(r.URL.Path, "/chat/completions"):
				io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"phone_observe","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
			case strings.HasSuffix(r.URL.Path, "/responses"):
				io.WriteString(w, `{"status":"completed","output":[{"type":"function_call","call_id":"c","name":"phone_observe","arguments":"{}"}]}`)
			default:
				io.WriteString(w, `{"model":"glm-5","content":[{"type":"tool_use","id":"c","name":"phone_observe","input":{}}],"stop_reason":"tool_use"}`)
			}
		}))
		cfg := Config{Provider: OpenAI, Model: "m", BaseURL: srv.URL}
		for name, m := range map[string]interface {
			model
			attacher
		}{
			"chat":      newOpenAI(cfg, "k", srv.Client(), "sys", nil),
			"responses": newResponses(cfg, "k", srv.Client(), "sys", nil),
			"messages":  newClaude(Config{Provider: Anthropic, Model: "glm-5", BaseURL: srv.URL}, "k", srv.Client(), "sys", nil),
		} {
			bodies = nil
			m.attach(pics)
			if _, err := m.send(context.Background(), nil, "start task"); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for range 30 {
				if _, err := m.send(context.Background(), []result{{id: "c", text: "settled", images: shot}}, ""); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
			}
			pic := base64.StdEncoding.EncodeToString(pics[0].data)
			last := string(bodies[len(bodies)-1])
			// A screenshot is shorter than a shared picture, all of zeros.
			if got := strings.Count(last, pic); (got == 2) != tc.keep {
				t.Errorf("%s, %d bytes each: %d shared pictures left, want kept %v", name, tc.size, got, tc.keep)
			}
			if strings.Contains(last, "They cannot be shown again") == tc.keep || !strings.Contains(last, "start task") {
				t.Errorf("%s, %d bytes each: the message with the pictures is wrong", name, tc.size)
			}
			if !strings.Contains(last, "Call phone_observe to see the screen again") {
				t.Errorf("%s, %d bytes each: no old screen was cleared", name, tc.size)
			}
			for i, b := range bodies {
				// Right after the first step nothing older is left to drop.
				if i > 1 && len(b) > 5<<20 {
					t.Errorf("%s, %d bytes each: request %d has %d bytes", name, tc.size, i, len(b))
				}
			}
		}
		srv.Close()
	}
}

func TestPrices(t *testing.T) {
	for model, want := range map[string]float64{"claude-opus-5-5": 4, "claude-opus-5": 5, "claude-sonnet-5-5-20261001": 2, "claude-haiku-5-5": 0.10} {
		// Per million tokens, counted on 10,000.
		p, ok := priceOf(Config{Provider: Anthropic, Model: model})
		if got := p.cost(usage{input: 10_000}) * 100; !ok || math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: %v %v", model, got, ok)
		}
	}
	// Most of a task's tokens are cache reads, which the 5.6 models charge
	// as the 5.5 ones do, not as Opus 5 and Sonnet 5.
	for model, want := range map[string]float64{"claude-opus-5-6": 0.20, "claude-opus-5-5": 0.20, "claude-opus-5": 0.50,
		"claude-sonnet-5-6": 0.10, "claude-sonnet-5-5": 0.10, "claude-sonnet-5": 0.20} {
		p, ok := priceOf(Config{Provider: Anthropic, Model: model})
		if got := p.cost(usage{cacheRead: 10_000}) * 100; !ok || math.Abs(got-want) > 1e-9 {
			t.Errorf("%s: a cache read costs %v, want %v", model, got, want)
		}
	}
	if p, _ := priceOf(Config{Provider: Anthropic, Model: "claude-opus-5-6"}); p.input != 4 || p.output != 20 || p.cacheWrite != 5 {
		t.Errorf("Opus 5.6: %+v", p)
	}
	// Haiku 5.5 costs 5 times as much once a prompt is over 100K tokens.
	p, _ := priceOf(Config{Provider: Anthropic, Model: "claude-haiku-5-5"})
	if got := p.cost(usage{input: 50_000, cacheRead: 60_000}); math.Abs(got-(50_000*0.50+60_000*0.05)/1e6) > 1e-9 {
		t.Errorf("Haiku 5.5 above 100K tokens: %v", got)
	}
	if _, ok := priceOf(Config{Provider: OpenAI, Model: "claude-opus-5-5"}); ok {
		t.Error("priced over another API")
	}
	if _, ok := priceOf(Config{Provider: Anthropic, Model: "glm-5"}); ok {
		t.Error("priced an unknown model")
	}
}

func TestNormalize(t *testing.T) {
	c := Config{Provider: " OpenAI ", Model: " m ", BaseURL: "https://x/v1/ "}.Normalize()
	if c.Provider != OpenAI || c.Model != "m" || c.BaseURL != "https://x/v1" || c.MaxSteps != 100 || c.MaxTime != 20*time.Minute || c.MaxCost != 2 {
		t.Fatalf("%+v", c)
	}
	if c := (Config{}).Normalize(); c.Provider != Anthropic || c.Model != DefaultModel {
		t.Fatalf("%+v", c)
	}
}

func anthropicUser(r result) anMessage {
	return anMessage{Role: "user", Content: []any{toolResult(r)}}
}
