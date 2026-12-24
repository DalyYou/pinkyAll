package webrtcscreen

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"

	"github.com/DIYgod/pinky/internal/driver"
)

type relayMsg struct {
	Type      string      `json:"type"`
	SDP       *sdpPayload `json:"sdp"`
	Candidate *icePayload `json:"candidate"`
}

// TestViewerEndToEnd drives our Viewer against a pion answerer through a fake
// signaling_server relay: it validates the WS/HTTP handshake, VP8 RTP ->
// complete frame delivery, the "input" DataChannel, and mid-stream resolution
// changes. The real aiortc VP8 negotiation is checked separately by
// cmd/wrtcprobe against the remote PC.
func TestViewerEndToEnd(t *testing.T) {
	m := &webrtc.MediaEngine{}
	if err := m.RegisterDefaultCodecs(); err != nil {
		t.Fatal(err)
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m))
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{
		MimeType: webrtc.MimeTypeVP8, ClockRate: 90000,
	}, "video", "screen")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pc.AddTrack(track); err != nil {
		t.Fatal(err)
	}
	gotInput := make(chan string, 8)
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(msg webrtc.DataChannelMessage) { gotInput <- string(msg.Data) })
	})
	// Observe the REMB bandwidth feedback our Viewer sends so aiortc raises
	// its VP8 bitrate from 500 kbps to 1.5 Mbps.
	gotREMB := make(chan float32, 4)
	gotPLI := make(chan struct{}, 4)
	go func() {
		for _, s := range pc.GetSenders() {
			for {
				pkts, _, err := s.ReadRTCP()
				if err != nil {
					return
				}
				for _, p := range pkts {
					switch r := p.(type) {
					case *rtcp.ReceiverEstimatedMaximumBitrate:
						gotREMB <- r.Bitrate
					case *rtcp.PictureLossIndication:
						gotPLI <- struct{}{}
					}
				}
			}
		}
	}()
	var mu sync.Mutex
	var agentICE []icePayload
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		j := c.ToJSON()
		mid, idx := "", 0
		if j.SDPMid != nil {
			mid = *j.SDPMid
		}
		if j.SDPMLineIndex != nil {
			idx = int(*j.SDPMLineIndex)
		}
		mu.Lock()
		agentICE = append(agentICE, icePayload{Candidate: j.Candidate, SDPMid: mid, SDPMLineIndex: &idx})
		mu.Unlock()
	})

	// The fake server keeps the server-side conn for each role (Send writes to
	// that client) and routes inbound messages to agentMsgs.
	var viewerWS *websocket.Conn
	agentMsgs := make(chan relayMsg, 32)
	send := func(ws *websocket.Conn, v any) {
		if ws != nil {
			_ = websocket.JSON.Send(ws, v)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws/session/s1":
			websocket.Handler(func(ws *websocket.Conn) {
				var joined map[string]any
				if err := websocket.JSON.Receive(ws, &joined); err != nil {
					return
				}
				mu.Lock()
				if joined["type"] != "agent_joined" {
					viewerWS = ws
				}
				mu.Unlock()
				for {
					var msg relayMsg
					if err := websocket.JSON.Receive(ws, &msg); err != nil {
						return
					}
					agentMsgs <- msg
				}
			}).ServeHTTP(w, r)
		case "/api/agents/list":
			_ = json.NewEncoder(w).Encode([]agentItem{{AgentID: "a", SessionID: "s1", DeviceName: "PC-1", State: "online"}})
		case "/api/session/offer":
			var body struct {
				SDP sdpPayload `json:"sdp"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			agentMsgs <- relayMsg{Type: "offer", SDP: &body.SDP}
			w.Write([]byte(`{"ok":true}`))
		case "/api/session/ice":
			var body struct {
				Candidate icePayload `json:"candidate"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			agentMsgs <- relayMsg{Type: "ice", Candidate: &body.Candidate}
			w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Agent logic: consume relayed offer/ICE, produce answer to viewer WS.
	go func() {
		for msg := range agentMsgs {
			switch msg.Type {
			case "offer":
				if err := pc.SetRemoteDescription(webrtc.SessionDescription{
					Type: webrtc.SDPTypeOffer, SDP: msg.SDP.SDP,
				}); err != nil {
					t.Errorf("agent SetRemoteDescription: %v", err)
					return
				}
				answer, err := pc.CreateAnswer(nil)
				if err != nil {
					t.Errorf("agent CreateAnswer: %v", err)
					return
				}
				gathered := webrtc.GatheringCompletePromise(pc)
				if err := pc.SetLocalDescription(answer); err != nil {
					t.Errorf("agent SetLocalDescription: %v", err)
					return
				}
				<-gathered
				loc := pc.LocalDescription()
				mu.Lock()
				send(viewerWS, map[string]any{"type": "answer", "sdp": sdpPayload{
					Type: loc.Type.String(), SDP: loc.SDP,
				}})
				for _, c := range agentICE {
					send(viewerWS, map[string]any{"type": "ice", "candidate": c})
				}
				mu.Unlock()
			case "ice":
				if msg.Candidate == nil {
					continue
				}
				idx := uint16(0)
				if msg.Candidate.SDPMLineIndex != nil {
					idx = uint16(*msg.Candidate.SDPMLineIndex)
				}
				mid := msg.Candidate.SDPMid
				_ = pc.AddICECandidate(webrtc.ICECandidateInit{
					Candidate: msg.Candidate.Candidate, SDPMid: &mid, SDPMLineIndex: &idx,
				})
			}
		}
	}()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	agentClient, err := websocket.Dial(wsURL+"/ws/session/s1", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer agentClient.Close()
	_ = websocket.JSON.Send(agentClient, map[string]any{"type": "agent_joined", "agent_id": "a"})

	// Send VP8 key frames as RTP once the peer connects: first 1280x720,
	// then mid-stream 1920x1080, to verify dynamic resolution without PLI.
	sendVP8Frame := func(frame []byte, ts uint32, seq *uint16) {
		const chunk = 1100
		for off := 0; off < len(frame); {
			n := min(chunk, len(frame)-off)
			descr := byte(0x00)
			if off == 0 {
				descr = 0x10 // S=1, PID=0
			}
			payload := append([]byte{descr}, frame[off:off+n]...)
			marker := false
			if off+n >= len(frame) {
				marker = true
			}
			if err := track.WriteRTP(&rtp.Packet{
				Header: rtp.Header{Version: 2, PayloadType: 96, Timestamp: ts, SequenceNumber: *seq, Marker: marker},
				Payload: payload,
			}); err != nil {
				return
			}
			*seq++
			off += n
		}
	}
	go func() {
		for i := 0; i < 100 && pc.ConnectionState() != webrtc.PeerConnectionStateConnected; i++ {
			time.Sleep(50 * time.Millisecond)
		}
		var seq uint16
		for n := 0; n < 6; n++ {
			var frame []byte
			if n < 3 {
				frame = append(vp8KeyFrame(1280, 720), bytes.Repeat([]byte{0x55, 0xaa}, 300)...)
			} else {
				frame = append(vp8KeyFrame(1920, 1080), bytes.Repeat([]byte{0x33, 0xcc}, 300)...)
			}
			sendVP8Frame(frame, uint32(9000*n), &seq)
			time.Sleep(40 * time.Millisecond)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	v, err := Open(ctx, srv.URL, "tok", "PC-1", "", "1280x720", nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer v.Close()
	if v.Codec() != driver.VP8 {
		t.Fatalf("codec = %v", v.Codec())
	}
	// The first key frame is a plain VP8 frame (no Config packet).
	deadline := time.After(2 * time.Second)
	var first driver.Packet
	for first.Data == nil {
		select {
		case p := <-v.Packets():
			if !p.KeyFrame || p.Config {
				t.Errorf("first packet = %+v, want a plain VP8 key frame", p)
			}
			first = p
		case <-deadline:
			t.Fatal("no VP8 key frame received")
		}
	}
	if key, w, h := vp8FrameInfo(first.Data); !key || w != 1280 || h != 720 {
		t.Fatalf("first key frame = %v, %dx%d, want 1280x720", key, w, h)
	}
	// A mid-stream resolution change produces a second key frame at the new
	// size and updates Size(), without sending an RTCP PLI.
	deadline = time.After(2 * time.Second)
	for {
		select {
		case p := <-v.Packets():
			if key, w, h := vp8FrameInfo(p.Data); key && w == 1920 && h == 1080 {
				if sw, sh := v.Size(); sw != 1920 || sh != 1080 {
					t.Errorf("Size() = %dx%d after switch, want 1920x1080", sw, sh)
				}
				goto switched
			}
		case <-deadline:
			t.Fatal("no 1920x1080 key frame after resolution change")
		}
	}
switched:
	select {
	case <-gotPLI:
		t.Error("sent PLI on resolution change")
	default:
	}

	for i := 0; i < 60 && !v.InputOpen(); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if !v.InputOpen() {
		t.Fatal("input DataChannel did not open")
	}
	// The initial resolution is sent as the first control message on open,
	// before any input event, matching the reference web viewer's onopen hook.
	select {
	case got := <-gotInput:
		if !strings.Contains(got, `"type":"control"`) ||
			!strings.Contains(got, `"action":"set_resolution"`) ||
			!strings.Contains(got, `"resolution":"1280x720"`) {
			t.Errorf("initial resolution control = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("initial resolution control not received")
	}
	// REMB bandwidth feedback should arrive so aiortc raises its bitrate.
	select {
	case bitrate := <-gotREMB:
		if bitrate != rembBitrate {
			t.Errorf("REMB bitrate = %v, want %v", bitrate, rembBitrate)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("REMB feedback not received")
	}
	if err := v.SendInput(map[string]any{"type": "mouse_move", "x_ratio": 0.5, "y_ratio": 0.5}); err != nil {
		t.Fatalf("SendInput: %v", err)
	}
	select {
	case got := <-gotInput:
		if !strings.Contains(got, "mouse_move") {
			t.Errorf("input = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("input event not received")
	}

	// SetResolution sends a top-level control message, not an input event.
	if err := v.SetResolution("1920x1080"); err != nil {
		t.Fatalf("SetResolution: %v", err)
	}
	if err := v.SetResolution("bad"); err == nil {
		t.Error("accepted an invalid resolution preset")
	}
	select {
	case got := <-gotInput:
		if !strings.Contains(got, `"type":"control"`) ||
			!strings.Contains(got, `"action":"set_resolution"`) ||
			!strings.Contains(got, `"resolution":"1920x1080"`) {
			t.Errorf("resolution control = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("resolution control not received")
	}
	// Key frames are cached for Snapshot without consuming pk.
	v.mu.Lock()
	cached, seq := len(v.lastKey), v.keySeq
	v.mu.Unlock()
	if cached == 0 || seq == 0 {
		t.Errorf("key frame cache = %d bytes, seq %d; want both > 0", cached, seq)
	}
}

// TestOpenSessionChangedFailsFast covers the signaling_server.py close +
// screen_agent.py re-register race: an offer sent to a session the agent has
// already abandoned gets neither an answer nor a "closed" for the viewer, so
// Open must notice the new session_id and fail fast instead of hanging until
// the caller's timeout.
func TestOpenSessionChangedFailsFast(t *testing.T) {
	var mu sync.Mutex
	session := "s1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws/session/s1", "/ws/session/s2":
			websocket.Handler(func(ws *websocket.Conn) {
				var joined map[string]any
				_ = websocket.JSON.Receive(ws, &joined)
				mu.Lock()
				session = "s2"
				mu.Unlock()
				for {
					var m map[string]any
					if err := websocket.JSON.Receive(ws, &m); err != nil {
						return
					}
				}
			}).ServeHTTP(w, r)
		case "/api/agents/list":
			mu.Lock()
			cur := session
			mu.Unlock()
			_ = json.NewEncoder(w).Encode([]agentItem{{AgentID: "a", SessionID: cur, DeviceName: "PC-1", State: "connected"}})
		case "/api/session/offer", "/api/session/ice":
			w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	_, err := Open(ctx, srv.URL, "tok", "PC-1", "", "1280x720", nil)
	if err == nil || !strings.Contains(err.Error(), "agent session changed") {
		t.Fatalf("Open err = %v, want agent session changed", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("Open took %v to notice the session change", elapsed)
	}
}

// TestViewerCloseReleasesSignalingWS verifies Viewer.Close closes the viewer's
// signaling WebSocket so the server drops that viewer immediately instead of
// keeping a dead viewer in its session registry.
func TestViewerCloseReleasesSignalingWS(t *testing.T) {
	joined := make(chan struct{}, 1)
	serverReadErr := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/session/s1" {
			http.NotFound(w, r)
			return
		}
		websocket.Handler(func(ws *websocket.Conn) {
			var msg map[string]any
			if err := websocket.JSON.Receive(ws, &msg); err != nil {
				return
			}
			joined <- struct{}{}
			var next map[string]any
			serverReadErr <- websocket.JSON.Receive(ws, &next)
		}).ServeHTTP(w, r)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ws, err := websocket.Dial(wsURL+"/ws/session/s1", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := websocket.JSON.Send(ws, map[string]any{"type": "viewer_joined", "viewer_id": "pinky-1"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-joined:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive viewer_joined")
	}

	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	v := &Viewer{pc: pc, ws: ws, done: make(chan struct{})}
	if err := v.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case err := <-serverReadErr:
		if err == nil {
			t.Fatal("server read succeeded after Close; viewer WS still open")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not observe the viewer WS closing")
	}
}
