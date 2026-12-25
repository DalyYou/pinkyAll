package pilot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// boundThinking answers as a Claude model does since Opus 5.6: a thinking
// block is bound to the messages before it, and a request that changed
// them gets a 400. Every answer thinks, then calls phone_observe.
func boundThinking(t *testing.T, model string) http.RoundTripper {
	n := 0
	return roundTrip(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		var body struct {
			Messages []struct {
				Role    string            `json:"role"`
				Content []json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.Unmarshal(data, &body); err != nil {
			t.Fatal(err)
		}
		status, out := 200, ""
		var before bytes.Buffer
		for i, m := range body.Messages {
			for j, raw := range m.Content {
				var b struct{ Type, Signature string }
				json.Unmarshal(raw, &b)
				if b.Type == "thinking" && b.Signature != fmt.Sprint(before.Len()) {
					status = 400
					out = fmt.Sprintf(`{"error":{"message":"messages.%d.content.%d: Invalid signature in thinking block. The block is bound to a different conversation."}}`, i, j)
				}
				if b.Type != "thinking" {
					before.Write(raw)
				}
			}
		}
		if status == 200 {
			n++
			out = fmt.Sprintf(`{"model":%q,"stop_reason":"tool_use","content":[{"type":"thinking","thinking":"","signature":"%d"},`+
				`{"type":"tool_use","id":"t%d","name":"phone_observe","input":{}}]}`, model, before.Len(), n)
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(out))}, nil
	})
}

// A long task with a Claude model behind another address goes on past the
// size at which Pinky clears old screens itself, whatever the address calls
// the model.
func TestClaudeBehindAGateway(t *testing.T) {
	for _, c := range []struct{ name, model string }{
		{"claude-opus-5-6", "claude-opus-5-6"},
		{"anthropic/claude-opus-5.6", "anthropic/claude-opus-5.6"}, // OpenRouter
		{"global.anthropic.claude-opus-5-6", "claude-opus-5-6"},    // Amazon Bedrock
		{"my-deployment", "claude-opus-5-6"},                       // Microsoft Foundry: a name of the person's
	} {
		cl := newClaude(Config{Provider: Anthropic, Model: c.name, BaseURL: "http://example.invalid"}.Normalize(), "k",
			&http.Client{Transport: boundThinking(t, c.model)}, "s", nil)
		var results []result
		text := "go"
		for i := range 8 {
			tn, err := cl.send(context.Background(), results, text)
			if err != nil {
				t.Errorf("%s: request %d: %v", c.name, i+1, err)
				break
			}
			results, text = []result{{id: tn.calls[0].id, text: strings.Repeat("x", keepChars/4)}}, ""
		}
	}
}

// openCalls are the ids of the calls in a request that have no result in
// the message after them, which the API refuses.
func openCalls(body map[string]any) []string {
	var open []string
	msgs, _ := body["messages"].([]any)
	ids := func(m any, typ, key string) map[string]bool {
		out := map[string]bool{}
		mm, _ := m.(map[string]any)
		blocks, _ := mm["content"].([]any)
		for _, b := range blocks {
			if b, _ := b.(map[string]any); b["type"] == typ {
				out[b[key].(string)] = true
			}
		}
		return out
	}
	for i, m := range msgs {
		var got map[string]bool
		if i+1 < len(msgs) {
			got = ids(msgs[i+1], "tool_result", "tool_use_id")
		}
		for id := range ids(m, "tool_use", "id") {
			if !got[id] {
				open = append(open, id)
			}
		}
	}
	return open
}

// What the model wrote before it declined does not stay in the
// conversation: a call in it has no result, and the API would refuse every
// request of a continued task.
func TestContinueAfterARefusalMidAnswer(t *testing.T) {
	h := newHarness(t)
	h.api.turns = []func(string, *http.Request) any{
		func(string, *http.Request) any { return message("tool_use", 100, use("t1", "phone_observe", nil)) },
		func(string, *http.Request) any {
			return message("refusal", 100, say("I will"), use("t2", "phone_type", map[string]any{"text": "unfinished words"}))
		},
		func(string, *http.Request) any {
			return message("tool_use", 100, use("t3", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
		},
	}
	if st := h.run(t, Config{}, "Something"); st.End != Refused || !st.Continuable || st.Steps != 1 {
		t.Fatalf("status: %+v", st)
	}
	if err := h.r.Continue("pixel", "Only look at the clock"); err != nil {
		t.Fatal(err)
	}
	st := h.wait(t)
	reqs := h.api.requests()
	last := reqs[len(reqs)-1]
	if open := openCalls(last.body); len(open) > 0 || strings.Contains(last.raw, "unfinished words") {
		t.Fatalf("calls without a result %v in %s", open, last.raw)
	}
	if st.End != Done || !strings.Contains(last.raw, "Only look at the clock") {
		t.Fatalf("status: %+v", st)
	}
}

// An answer that reaches its limit in the middle of a call: the call, which
// may read as whole, does not run, and the model hears of it.
func TestCutOffCallDoesNotRun(t *testing.T) {
	for _, name := range []string{"phone_launch", finishName} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			input := map[string]any{"app": "Dine"}
			if name == finishName {
				input = map[string]any{"outcome": "failed"}
			}
			h.api.turns = []func(string, *http.Request) any{
				func(string, *http.Request) any {
					return message("max_tokens", 100, use("t1", "phone_observe", nil), use("t2", name, input))
				},
				func(last string, _ *http.Request) any {
					if !strings.HasPrefix(last, "error: invalid_argument\n") || !strings.Contains(last, "did not run") {
						t.Errorf("the cut-off call's result: %q", last)
					}
					return message("tool_use", 100, use("t3", finishName, map[string]any{"outcome": "done", "summary": "Done."}))
				},
			}
			// The call before it is whole, and runs.
			if st := h.run(t, Config{}, "Open Dinely"); st.End != Done || st.Steps != 1 {
				t.Fatalf("status: %+v", st)
			}
			for _, s := range h.task(t).Steps {
				if s.Tool == "phone_launch" {
					t.Errorf("the cut-off call ran: %+v", s)
				}
			}
		})
	}
}
