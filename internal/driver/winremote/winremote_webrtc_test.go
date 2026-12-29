package winremote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

type sdpPayload struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

type icePayload struct {
	Candidate     string `json:"candidate"`
	SDPMid        string `json:"sdpMid"`
	SDPMLineIndex *int   `json:"sdpMLineIndex"`
}

type agentItem struct {
	AgentID    string `json:"agent_id"`
	SessionID  string `json:"session_id"`
	DeviceName string `json:"device_name"`
	State      string `json:"state"`
}

// TestWebRTCSignalPath stands up a pion answerer speaking the signaling_server
// protocol and checks that a signal-configured winremote.Device streams VP8
// and sends pointer/keyboard/text input over the "input" DataChannel with
// coordinates relative to the video frame.
func TestWebRTCSignalPath(t *testing.T) {
	ctrl := newTCPServer(t, "secret", "WIN-BOX")
	_ = ctrl
	m := &webrtc.MediaEngine{}
	if err := m.RegisterDefaultCodecs(); err != nil {
		t.Fatal(err)
	}
	pc, err := webrtc.NewAPI(webrtc.WithMediaEngine(m)).NewPeerConnection(webrtc.Configuration{})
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
	inputs := make(chan map[string]any, 16)
	controls := make(chan map[string]any, 16)
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		dc.OnMessage(func(msg webrtc.DataChannelMessage) {
			var payload map[string]any
			if json.Unmarshal(msg.Data, &payload) != nil {
				return
			}
			switch payload["type"] {
			case "input":
				if ev, ok := payload["event"].(map[string]any); ok {
					inputs <- ev
				}
			case "control":
				controls <- payload
			}
		})
	})

	// A 1280x720 VP8 key frame (S=1/PID=0 descriptor, frame tag, start code,
	// 14-bit width/height) as one RTP packet with marker=1.
	frame := []byte{0x10, 0x10, 0x00, 0x00, 0x9d, 0x01, 0x2a, 0x00, 0x05, 0xd0, 0x02, 0xff}
	go func() {
		for i := 0; i < 100 && pc.ConnectionState() != webrtc.PeerConnectionStateConnected; i++ {
			time.Sleep(50 * time.Millisecond)
		}
		for n := 0; n < 8; n++ {
			_ = track.WriteRTP(&rtp.Packet{
				Header:  rtp.Header{Version: 2, PayloadType: 96, Timestamp: uint32(9000 * n), SequenceNumber: uint16(n), Marker: true},
				Payload: frame,
			})
			time.Sleep(40 * time.Millisecond)
		}
	}()

	type relay struct {
		Type      string          `json:"type"`
		SDP       *sdpPayload     `json:"sdp"`
		Candidate *icePayload     `json:"candidate"`
	}
	msgs := make(chan relay, 32)
	var viewerWS *websocket.Conn
	send := func(v any) {
		if viewerWS != nil {
			_ = websocket.JSON.Send(viewerWS, v)
		}
	}
	var mu sync.Mutex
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
		send(map[string]any{"type": "ice", "candidate": icePayload{Candidate: j.Candidate, SDPMid: mid, SDPMLineIndex: &idx}})
		mu.Unlock()
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ws/session/s1":
			websocket.Handler(func(ws *websocket.Conn) {
				var joined map[string]any
				if websocket.JSON.Receive(ws, &joined) != nil {
					return
				}
				mu.Lock()
				viewerWS = ws
				mu.Unlock()
				for {
					var msg relay
					if websocket.JSON.Receive(ws, &msg) != nil {
						return
					}
					msgs <- msg
				}
			}).ServeHTTP(w, r)
		case "/api/agents/list":
			_ = json.NewEncoder(w).Encode([]agentItem{{AgentID: "a", SessionID: "s1", DeviceName: "WIN-BOX", State: "online"}})
		case "/api/session/offer":
			var body struct {
				SDP sdpPayload `json:"sdp"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			msgs <- relay{Type: "offer", SDP: &body.SDP}
			w.Write([]byte(`{"ok":true}`))
		case "/api/session/ice":
			var body struct {
				Candidate icePayload `json:"candidate"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			msgs <- relay{Type: "ice", Candidate: &body.Candidate}
			w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	go func() {
		for msg := range msgs {
			switch msg.Type {
			case "offer":
				if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: msg.SDP.SDP}); err != nil {
					return
				}
				answer, err := pc.CreateAnswer(nil)
				if err != nil {
					return
				}
				gathered := webrtc.GatheringCompletePromise(pc)
				if err := pc.SetLocalDescription(answer); err != nil {
					return
				}
				<-gathered
				loc := pc.LocalDescription()
				mu.Lock()
				send(map[string]any{"type": "answer", "sdp": sdpPayload{Type: loc.Type.String(), SDP: loc.SDP}})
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

	path := filepath.Join(t.TempDir(), "win-remote.json")
	p := NewProvider(path)
	info, err := p.ConnectWin(context.Background(), ctrl.ln.Addr().String(), "secret", "http://h:9100", srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	_ = info
	dev, err := p.Open(context.Background(), ctrl.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	st, err := dev.Stream(ctx, driver.StreamOptions{})
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if st.Codec() != driver.VP8 {
		t.Fatalf("codec = %v", st.Codec())
	}
	if w, h := st.Size(); w != 1280 || h != 720 {
		t.Errorf("Size = %dx%d, want 1280x720", w, h)
	}
	select {
	case pkt := <-st.Packets():
		if len(pkt.Data) == 0 {
			t.Error("empty packet")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no video packet")
	}

	// TouchDown/Move/Up go as mouse_move/mouse_click with video-relative ratios.
	if err := dev.(driver.Toucher).Touch(ctx, driver.TouchDown, screen.Point{X: 640, Y: 360}); err != nil {
		t.Fatal(err)
	}
	if err := dev.(driver.Toucher).Touch(ctx, driver.TouchMove, screen.Point{X: 320, Y: 180}); err != nil {
		t.Fatal(err)
	}
	if err := dev.(driver.Toucher).Touch(ctx, driver.TouchUp, screen.Point{X: 320, Y: 180}); err != nil {
		t.Fatal(err)
	}
	mc := dev.(driver.MouseClicker)
	if err := mc.MouseClick(ctx, driver.MouseRight, screen.Point{X: 640, Y: 360}); err != nil {
		t.Fatal(err)
	}
	if err := mc.MouseClick(ctx, driver.MouseMiddle, screen.Point{X: 320, Y: 180}); err != nil {
		t.Fatal(err)
	}
	// MouseScroll moves the cursor and sends a wheel event, without any click.
	if err := dev.(driver.MouseScroller).MouseScroll(ctx, screen.Point{X: 640, Y: 360}, 0, 99); err != nil {
		t.Fatal(err)
	}
	if err := dev.Type(ctx, "hello", driver.TypeOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := dev.Key(ctx, driver.KeyEnter); err != nil {
		t.Fatal(err)
	}
	if err := dev.Key(ctx, driver.KeyHome); err != nil {
		t.Fatal(err)
	}
	if err := dev.Key(ctx, driver.KeyRecents); err != nil {
		t.Fatal(err)
	}

	want := []struct {
		typ    string
		button string
		x      float64
		y      float64
	}{
		{"mouse_move", "", 0.5, 0.5}, {"mouse_move", "", 0.25, 0.25}, {"mouse_click", "left", 0.25, 0.25},
		{"mouse_click", "right", 0.5, 0.5}, {"mouse_click", "middle", 0.25, 0.25},
		{"mouse_move", "", 0.5, 0.5}, {"mouse_wheel", "", 0.5, 0.5},
	}
	for _, w := range want {
		select {
		case ev := <-inputs:
			if ev["type"] != w.typ || ev["x_ratio"].(float64) < w.x-0.01 || ev["x_ratio"].(float64) > w.x+0.01 ||
				ev["y_ratio"].(float64) < w.y-0.01 || ev["y_ratio"].(float64) > w.y+0.01 ||
				(w.button != "" && ev["button"] != w.button) {
				t.Errorf("input = %v, want %s %s at %.2f,%.2f", ev, w.typ, w.button, w.x, w.y)
			}
			if w.typ == "mouse_wheel" && ev["delta_y"].(float64) != 99 {
				t.Errorf("wheel delta_y = %v, want 99", ev["delta_y"])
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("missing %s input", w.typ)
		}
	}
	select {
	case ev := <-inputs:
		if !strings.Contains(ev["type"].(string), "text") || ev["text"] != "hello" {
			t.Errorf("text input = %v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing text input")
	}
	select {
	case ev := <-inputs:
		if ev["type"] != "key" || ev["key"] != "Enter" {
			t.Errorf("key input = %v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing key input")
	}
	for _, w := range []struct {
		key  string
		mod  string
	}{
		{"d", "meta"},     // KeyHome -> Win+D (show desktop)
		{"Tab", "alt"},    // KeyRecents -> Alt+Tab (switch windows)
	} {
		select {
		case ev := <-inputs:
			if ev["type"] != "key" || ev["key"] != w.key || ev[w.mod] != true {
				t.Errorf("%s key input = %v, want key=%s %s=true", w.key, ev, w.key, w.mod)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("missing %s key input", w.key)
		}
	}

	// Opening the stream sends the default resolution first.
	select {
	case msg := <-controls:
		if msg["type"] != "control" || msg["action"] != "set_resolution" || msg["resolution"] != defaultStreamResolution {
			t.Errorf("initial control = %v, want resolution %s", msg, defaultStreamResolution)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing initial set_resolution control")
	}
	// SetStreamResolution sends a top-level control message and persists the
	// choice so the next open re-applies it.
	sr := dev.(driver.StreamResolutionSetter)
	if err := sr.SetStreamResolution(ctx, "1920x1080"); err != nil {
		t.Fatalf("SetStreamResolution: %v", err)
	}
	if sr.StreamResolution() != "1920x1080" {
		t.Errorf("StreamResolution = %q", sr.StreamResolution())
	}
	select {
	case msg := <-controls:
		if msg["type"] != "control" || msg["action"] != "set_resolution" || msg["resolution"] != "1920x1080" {
			t.Errorf("control = %v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing set_resolution control")
	}
	if err := sr.SetStreamResolution(ctx, "bogus"); err == nil {
		t.Error("accepted an invalid resolution preset")
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), `"resolution": "1920x1080"`) {
		t.Errorf("resolution not persisted: %s", saved)
	}
}

// TestStreamNoSignalNoMJPEG verifies that a device added with only a signal URL
// surfaces the WebRTC error instead of trying to fetch an empty MJPEG URL.
func TestStreamNoSignalNoMJPEG(t *testing.T) {
	p := NewProvider("")
	e := entry{Control: "10.0.0.1:5005", Token: "tok", Signal: "http://127.0.0.1:1", Resolution: defaultStreamResolution}
	d := &Device{info: p.info(e), control: e.Control, token: e.Token, signal: e.Signal, resolution: e.Resolution}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := d.Stream(ctx, driver.StreamOptions{})
	if err == nil || !strings.Contains(err.Error(), "WebRTC stream") || strings.Contains(err.Error(), "unsupported protocol scheme") {
		t.Fatalf("Stream err = %v, want the WebRTC error rather than an empty MJPEG URL", err)
	}
}
