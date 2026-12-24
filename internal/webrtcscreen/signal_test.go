package webrtcscreen

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func newFakeSignalServer(t *testing.T, agents []agentItem) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	var offers, ices []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/agents/list":
			_ = json.NewEncoder(w).Encode(agents)
		case "/api/session/offer":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			offers = append(offers, body)
			mu.Unlock()
			w.Write([]byte(`{"ok":true}`))
		case "/api/session/ice":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			ices = append(ices, body)
			mu.Unlock()
			w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestPostOfferAndICE(t *testing.T) {
	srv := newFakeSignalServer(t, nil)
	c := newSignalClient(srv.URL, "tok", "viewer-7")
	if err := c.postOffer(t.Context(), "sess-1", sdpPayload{Type: "offer", SDP: "v=0..."}); err != nil {
		t.Fatal(err)
	}
	idx := 0
	if err := c.postICE(t.Context(), "sess-1", icePayload{
		Candidate: "candidate:1 1 udp 1 10.0.0.1 5000 typ host", SDPMid: "0", SDPMLineIndex: &idx,
	}); err != nil {
		t.Fatal(err)
	}
}

// TestFindSessionWithGrace covers the transient "state=closed" window while
// screen_agent.py re-registers after an explicit session close: the lookup
// waits out a few closed responses and returns the fresh session instead of
// failing the viewer immediately.
func TestFindSessionWithGrace(t *testing.T) {
	t.Run("closed then online", func(t *testing.T) {
		var mu sync.Mutex
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			calls++
			n := calls
			mu.Unlock()
			// First 3 polls report the closed session; then the agent re-registers.
			if n <= 3 {
				_ = json.NewEncoder(w).Encode([]agentItem{{AgentID: "a", SessionID: "s1", DeviceName: "PC-1", State: "closed"}})
				return
			}
			_ = json.NewEncoder(w).Encode([]agentItem{{AgentID: "a", SessionID: "s2", DeviceName: "PC-1", State: "online"}})
		}))
		defer srv.Close()
		c := newSignalClient(srv.URL, "tok", "")
		id, err := c.findSessionWithGrace(t.Context(), "PC-1", 2*time.Second)
		if err != nil {
			t.Fatalf("findSessionWithGrace: %v", err)
		}
		if id != "s2" {
			t.Fatalf("session = %q, want s2", id)
		}
		mu.Lock()
		n := calls
		mu.Unlock()
		if n <= 3 {
			t.Fatalf("only %d polls, expected retries through the closed window", n)
		}
	})
	t.Run("stays closed within grace", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode([]agentItem{{AgentID: "a", SessionID: "s1", DeviceName: "PC-1", State: "closed"}})
		}))
		defer srv.Close()
		c := newSignalClient(srv.URL, "tok", "")
		start := time.Now()
		_, err := c.findSessionWithGrace(t.Context(), "PC-1", 600*time.Millisecond)
		if !errors.Is(err, errNoRegisteredAgent) {
			t.Fatalf("err = %v, want errNoRegisteredAgent", err)
		}
		if elapsed := time.Since(start); elapsed < 400*time.Millisecond || elapsed > 2*time.Second {
			t.Fatalf("waited %v, want ~600ms", elapsed)
		}
	})
	t.Run("transport error returns immediately", func(t *testing.T) {
		c := newSignalClient("http://127.0.0.1:1", "tok", "")
		start := time.Now()
		_, err := c.findSessionWithGrace(t.Context(), "PC-1", 5*time.Second)
		if err == nil || errors.Is(err, errNoRegisteredAgent) {
			t.Fatalf("err = %v, want a transport error", err)
		}
		if elapsed := time.Since(start); elapsed > 2*time.Second {
			t.Fatalf("transport error waited %v, want immediate", elapsed)
		}
	})
}
