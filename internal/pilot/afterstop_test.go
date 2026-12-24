package pilot

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/DIYgod/pinky/internal/gateway"
	"github.com/DIYgod/pinky/internal/mcp"
)

// A Stop holds between an agent's MCP session and the tasks it hands
// Pinky (internal/gateway/afterstop.go).

func quickCalls(o *gateway.Options) {
	o.TrustNewAgents = true
	o.MaxBlock = 50 * time.Millisecond
}

// finishes is a model that finishes each task or stretch at once.
func (h *harness) finishes(n int) {
	for range n {
		h.api.turns = append(h.api.turns, func(string, *http.Request) any {
			return message("tool_use", 100, use("t1", finishName, map[string]any{"outcome": "done", "summary": "Looked."}))
		})
	}
}

// hangs is a model turn that lasts until its task is stopped; the channel
// closes once it began.
func (h *harness) hangs() <-chan struct{} {
	asked := make(chan struct{})
	h.api.turns = append(h.api.turns, func(_ string, r *http.Request) any {
		close(asked)
		<-r.Context().Done()
		return nil
	})
	return asked
}

func (h *harness) stop() {
	h.g.Stop("pixel")
	h.r.Stop("pixel")
}

func (h *harness) cards() []gateway.NeedView {
	var out []gateway.NeedView
	for _, n := range h.g.Needs() {
		if n.Rule == "After Stop" {
			out = append(out, n)
		}
	}
	return out
}

func (a *agent) run(t *testing.T, task string) string {
	t.Helper()
	text, isErr := a.call(t, "phone_task_run", map[string]any{"task": task})
	if isErr {
		t.Fatalf("run:\n%s", text)
	}
	return taskID(t, text)
}

func (a *agent) connects(t *testing.T, task, status string) string {
	t.Helper()
	text, _ := a.call(t, "phone_connect", map[string]any{"task": task})
	if strings.Fields(text)[0] != status {
		t.Fatalf("phone_connect for %q, want %s:\n%s", task, status, text)
	}
	return text
}

// waitsForCard waits until the task waits for the person, and returns the
// one After Stop card.
func (h *harness) waitsForCard(t *testing.T, a *agent, id string) gateway.NeedView {
	t.Helper()
	text, _ := a.call(t, "phone_task_wait", map[string]any{"task_id": id, "timeout_ms": 5000})
	if !strings.HasPrefix(text, "waiting_for_person · task_id: "+id) || !strings.Contains(text, "waiting: approval") {
		t.Fatalf("the task did not wait for the person:\n%s", text)
	}
	if text, _ = a.call(t, "phone_task_status", map[string]any{"task_id": id}); !strings.Contains(text, "waiting: approval") {
		t.Fatalf("status:\n%s", text)
	}
	cards := h.cards()
	if len(cards) != 1 || cards[0].Agent != "Claude Code" {
		t.Fatalf("cards: %+v", cards)
	}
	return cards[0]
}

// The person stopped the agent's own task: a task it hands Pinky waits for
// their Allow, which lets the agent itself back too.
func TestStopHoldsTheAgentsNextTask(t *testing.T) {
	h := newHarness(t, quickCalls)
	h.finishes(2)
	a := h.agent(t, "claude-code", Config{}, true)
	a.connects(t, "Lunch", "settled")
	h.stop()

	id := a.run(t, "Dinner")
	card := h.waitsForCard(t, a, id)
	if !strings.HasPrefix(card.Detail, "You stopped “Lunch” at ") || !strings.Contains(card.Detail, "for “Dinner”") {
		t.Fatalf("the card: %q", card.Detail)
	}
	if n := len(h.api.requests()); n != 0 {
		t.Fatalf("%d model requests before the person's yes", n)
	}
	h.g.Decide(card.ID, gateway.AllowOnce, "")
	if text := a.waitEnd(t, id); firstWord(text) != "done" {
		t.Fatalf("after Allow:\n%s", text)
	}
	a.connects(t, "Breakfast", "settled")
	a.call(t, "phone_release", nil)
	if text := a.waitEnd(t, a.run(t, "Supper")); firstWord(text) != "done" {
		t.Fatalf("the next task after Allow:\n%s", text)
	}
}

// The person stopped a task the agent handed Pinky: the agent's own
// phone_connect and the next task it hands over share one card and one no.
func TestStopOfATaskHoldsTheAgent(t *testing.T) {
	h := newHarness(t, quickCalls)
	asked := h.hangs()
	a := h.agent(t, "claude-code", Config{}, true)
	id := a.run(t, "Lunch")
	<-asked
	h.stop()
	if text := a.waitEnd(t, id); firstWord(text) != "stopped" {
		t.Fatalf("end:\n%s", text)
	}

	// Its own phone_connect asks, about the task it had handed over.
	a.connects(t, "Dinner", "approval_pending")
	next := a.run(t, "Dinner")
	card := h.waitsForCard(t, a, next)
	if !strings.HasPrefix(card.Detail, "You stopped “Lunch” at ") {
		t.Fatalf("the card: %q", card.Detail)
	}

	// The person's no ends the task, says why, and holds for both.
	h.g.Decide(card.ID, gateway.Deny, "Not tonight")
	text := a.waitEnd(t, next)
	if firstWord(text) != "error" || !strings.Contains(text, "The user did not let Claude Code use Pixel 9 again after stopping its task.") ||
		!strings.Contains(text, `(note: "Not tonight")`) {
		t.Fatalf("after Deny:\n%s", text)
	}
	a.connects(t, "Dinner", "stopped")
	text = a.waitEnd(t, a.run(t, "Supper"))
	if firstWord(text) != "stopped" || !strings.Contains(text, "The user did not approve reconnecting to Pixel 9") ||
		!strings.Contains(text, "at or after ") {
		t.Fatalf("a task handed over after Deny:\n%s", text)
	}
	if n := len(h.cards()); n != 0 {
		t.Fatalf("%d cards after the person's no", n)
	}
	if n := len(h.api.requests()); n != 1 {
		t.Fatalf("%d model requests, want the stopped task's one", n)
	}
}

// Carrying an ended task on is no way around a Stop.
func TestStopHoldsASteeredTask(t *testing.T) {
	h := newHarness(t, quickCalls)
	h.finishes(2)
	a := h.agent(t, "claude-code", Config{}, true)
	id := a.run(t, "Look around")
	a.waitEnd(t, id)
	a.connects(t, "Lunch", "settled")
	h.stop()

	steer := map[string]any{"task_id": id, "message": "Order lunch"}
	if text, isErr := a.call(t, "phone_task_steer", steer); isErr {
		t.Fatalf("steer:\n%s", text)
	}
	h.g.Decide(h.waitsForCard(t, a, id).ID, gateway.AllowOnce, "")
	if text := a.waitEnd(t, id); firstWord(text) != "done" {
		t.Fatalf("after Allow:\n%s", text)
	}
}

// The person may continue a stopped task without a card, which is not a yes
// for the agent: it neither connects nor steers the task meanwhile.
func TestPersonContinuesAStoppedAgentTask(t *testing.T) {
	h := newHarness(t, quickCalls)
	h.api.turns = append(h.api.turns, func(string, *http.Request) any { return message("tool_use", 100, use("t0", "phone_observe", nil)) })
	first := h.hangs()
	h.finishes(1)
	second := h.hangs()
	a := h.agent(t, "claude-code", Config{}, true)
	id := a.run(t, "Lunch")
	<-first
	h.stop()
	a.waitEnd(t, id)

	if err := h.r.Continue("pixel", "Go on"); err != nil {
		t.Fatal(err)
	}
	if st := h.wait(t); st.End != Done {
		t.Fatalf("the person's Continue: %+v", st)
	}
	if n := len(h.cards()); n != 0 {
		t.Fatalf("%d cards for the person's own Continue", n)
	}

	if err := h.r.Continue("pixel", "And again"); err != nil {
		t.Fatal(err)
	}
	<-second
	text, isErr := a.call(t, "phone_task_steer", map[string]any{"task_id": id, "message": "Pay for it"})
	if !isErr || !strings.Contains(text, "has not allowed you back") {
		t.Fatalf("steering the person's task while barred:\n%s", text)
	}
	if st, _ := h.r.Status("pixel"); len(st.Pending) != 0 {
		t.Fatalf("the message reached the task: %+v", st.Pending)
	}
	h.r.Stop("pixel")
	h.wait(t)
	a.connects(t, "Dinner", "approval_pending")
}

// Independent sessions of the same agent stay apart, and one that was
// stopped does not get at the phone through another's task.
func TestStopLeavesOtherSessionsTasks(t *testing.T) {
	h := newHarness(t, quickCalls)
	h.finishes(1)
	asked := h.hangs()
	a := h.agent(t, "claude-code", Config{}, true)
	b := h.agent(t, "claude-code", Config{}, true)
	a.connects(t, "Lunch", "settled")
	h.stop()

	if text := b.waitEnd(t, b.run(t, "Dinner")); firstWord(text) != "done" {
		t.Fatalf("another session's task:\n%s", text)
	}
	id := b.run(t, "Supper")
	<-asked
	if text, isErr := a.call(t, "phone_task_steer", map[string]any{"task_id": id, "message": "Order lunch"}); !isErr {
		t.Fatalf("a stopped session steers another's task:\n%s", text)
	}
	if text, isErr := b.call(t, "phone_task_steer", map[string]any{"task_id": id, "message": "Skip the drinks"}); isErr {
		t.Fatalf("the task's own session steers it:\n%s", text)
	}
	h.r.Stop("pixel")
	h.wait(t)
	if n := len(h.cards()); n != 0 {
		t.Fatalf("%d cards", n)
	}
}

type withToken struct{}

func (withToken) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer tok")
	return http.DefaultTransport.RoundTrip(r)
}

// A remote agent may open an MCP session for every call: a Stop of the task
// one handed over holds for the next ones, and for an older task they carry on.
func TestStopHoldsARemoteAgentsTasks(t *testing.T) {
	h := newHarness(t, quickCalls)
	h.finishes(1)
	h.agent(t, "x", Config{}, true) // sets the tasks
	web := httptest.NewServer(h.r.opt.Server.HTTP("tok"))
	t.Cleanup(web.Close) // after the clients, whose streams it waits for
	remote := func() *agent {
		cs, err := sdk.NewClient(&sdk.Implementation{Name: "claude-code", Version: "1.0"}, nil).Connect(context.Background(),
			&sdk.StreamableClientTransport{Endpoint: web.URL + mcp.HTTPPath, MaxRetries: -1, HTTPClient: &http.Client{Transport: withToken{}}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		return &agent{cs: cs}
	}
	id := remote().run(t, "Look around")
	remote().waitEnd(t, id)
	remote().connects(t, "Lunch", "settled")
	h.stop()

	if text, isErr := remote().call(t, "phone_task_steer", map[string]any{"task_id": id, "message": "Order lunch"}); isErr {
		t.Fatalf("steer:\n%s", text)
	}
	text, _ := remote().call(t, "phone_task_wait", map[string]any{"task_id": id, "timeout_ms": 5000})
	if firstWord(text) != "waiting_for_person" || len(h.cards()) != 1 {
		t.Fatalf("a task carried on after the Stop, with %d cards:\n%s", len(h.cards()), text)
	}
	remote().connects(t, "Dinner", "approval_pending")
	if n := len(h.cards()); n != 1 {
		t.Fatalf("%d cards, want one", n)
	}
	h.g.Decide(h.cards()[0].ID, gateway.Deny, "")
	remote().waitEnd(t, id)
	text = remote().waitEnd(t, remote().run(t, "Supper"))
	if firstWord(text) != "stopped" {
		t.Fatalf("a task handed over after Deny:\n%s", text)
	}
}
