package webrtcscreen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/websocket"
)

// signalClient talks to the FastAPI signaling_server.py used by the reference
// WebRTC viewer: HTTP POSTs for offer/ICE and a WebSocket for answer/ICE.
type signalClient struct {
	base     string // http://host:port
	token    string
	viewerID string
	hc       *http.Client
}

func newSignalClient(base, token, viewerID string) *signalClient {
	return &signalClient{
		base:     strings.TrimRight(base, "/"),
		token:    token,
		viewerID: viewerID,
		hc:       &http.Client{Timeout: 10 * time.Second},
	}
}

// Agent is one screen_agent registered with the signaling server.
type Agent struct {
	AgentID    string `json:"agent_id"`
	SessionID  string `json:"session_id"`
	IP         string `json:"ip"`
	DeviceName string `json:"device_name"`
	State      string `json:"state"`
}

type agentItem = Agent

// Agents returns the agent registry from the signaling server at sigBase.
// This is the same /api/agents/list the portal reads to show its devices.
func Agents(ctx context.Context, sigBase, token string) ([]Agent, error) {
	c := newSignalClient(sigBase, token, "")
	return c.agents(ctx)
}

func (c *signalClient) agents(ctx context.Context) ([]Agent, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/agents/list", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("signaling: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("signaling: agents/list HTTP %d", resp.StatusCode)
	}
	var agents []Agent
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&agents); err != nil {
		return nil, fmt.Errorf("signaling: agents/list: %w", err)
	}
	return agents, nil
}

// errNoRegisteredAgent marks a transient "no agent available" lookup, usually
// while screen_agent.py is re-registering after an explicit session close.
var errNoRegisteredAgent = errors.New("signaling: no screen_agent registered")

// findSession returns the session_id of the screen_agent registered for
// deviceName (or the single online agent when deviceName is empty).
func (c *signalClient) findSession(ctx context.Context, deviceName string) (string, error) {
	agents, err := c.agents(ctx)
	if err != nil {
		return "", err
	}
	connected := func(state string) bool { return state == "connected" || state == "online" }
	if deviceName != "" {
		fallback := ""
		for _, a := range agents {
			if a.DeviceName != deviceName || a.SessionID == "" {
				continue
			}
			if connected(a.State) {
				return a.SessionID, nil
			}
			if a.State != "closed" && fallback == "" {
				fallback = a.SessionID
			}
		}
		if fallback != "" {
			return fallback, nil
		}
		return "", fmt.Errorf("%w for %q", errNoRegisteredAgent, deviceName)
	}
	fallback := ""
	for _, a := range agents {
		if a.SessionID == "" || a.State == "closed" {
			continue
		}
		if connected(a.State) {
			return a.SessionID, nil
		}
		if fallback == "" {
			fallback = a.SessionID
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("%w: no online screen_agent", errNoRegisteredAgent)
}

// findSessionWithGrace waits out a short "state=closed" window while
// screen_agent.py re-registers, so a viewer does not tear itself down just
// because an agent session was explicitly closed moments earlier. Transport
// errors return immediately; only errNoRegisteredAgent is retried.
func (c *signalClient) findSessionWithGrace(ctx context.Context, deviceName string, grace time.Duration) (string, error) {
	deadline := time.Now().Add(grace)
	for {
		id, err := c.findSession(ctx, deviceName)
		if err == nil || !errors.Is(err, errNoRegisteredAgent) {
			return id, err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return "", err
		}
		if left > sessionPollEvery {
			left = sessionPollEvery
		}
		select {
		case <-time.After(left):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

type sdpPayload struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

type icePayload struct {
	Candidate    string `json:"candidate"`
	SDPMid       string `json:"sdpMid"`
	SDPMLineIndex *int   `json:"sdpMLineIndex"`
}

func (c *signalClient) post(ctx context.Context, path string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("signaling: %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("signaling: %s HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (c *signalClient) postOffer(ctx context.Context, sessionID string, sdp sdpPayload) error {
	return c.post(ctx, "/api/session/offer", map[string]any{
		"session_id": sessionID,
		"token":      c.token,
		"viewer_id":  c.viewerID,
		"sdp":        sdp,
	})
}

func (c *signalClient) postICE(ctx context.Context, sessionID string, cand icePayload) error {
	return c.post(ctx, "/api/session/ice", map[string]any{
		"session_id": sessionID,
		"token":      c.token,
		"viewer_id":  c.viewerID,
		"sender":     "viewer",
		"candidate":  cand,
	})
}

// signalMessage is one message read from /ws/session/{session_id}.
type signalMessage struct {
	Type      string      `json:"type"`
	ViewerID  string      `json:"viewer_id"`
	SDP       *sdpPayload `json:"sdp"`
	Candidate *icePayload `json:"candidate"`
}

// dialWS connects to the session's WebSocket and announces this viewer.
func (c *signalClient) dialWS(sessionID string) (*websocket.Conn, error) {
	u, err := url.Parse(c.base)
	if err != nil {
		return nil, err
	}
	scheme := "ws"
	if u.Scheme == "https" {
		scheme = "wss"
	}
	wsURL := scheme + "://" + u.Host + "/ws/session/" + url.PathEscape(sessionID)
	ws, err := websocket.Dial(wsURL, "", c.base)
	if err != nil {
		return nil, fmt.Errorf("signaling: ws %s: %w", wsURL, err)
	}
	if err := websocket.JSON.Send(ws, map[string]any{
		"type":      "viewer_joined",
		"viewer_id": c.viewerID,
	}); err != nil {
		ws.Close()
		return nil, fmt.Errorf("signaling: viewer_joined: %w", err)
	}
	return ws, nil
}

// readMessage reads the next JSON message from the signaling WebSocket.
func readMessage(ws *websocket.Conn) (signalMessage, error) {
	var m signalMessage
	err := websocket.JSON.Receive(ws, &m)
	return m, err
}
