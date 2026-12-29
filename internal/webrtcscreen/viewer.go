package webrtcscreen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	"golang.org/x/net/websocket"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/video"
)

const (
	iceGatherWait = 8 * time.Second
	// rembBitrate matches aiortc's Vp8Encoder.MAX_BITRATE (1.5 Mbps). aiortc
	// starts at 500 kbps and only raises it when it receives REMB, so without
	// this a 1080p desktop with text looks blocky next to the web viewer.
	rembBitrate = 1_500_000
	rembEvery   = time.Second
	// sessionPollEvery and sessionGrace bound how long a viewer waits out a
	// transient "state=closed" window while screen_agent.py re-registers.
	sessionPollEvery = 200 * time.Millisecond
	sessionGrace     = 5 * time.Second
	// packetsBuffer is the number of complete frames the viewer may hold
	// ahead of the gateway hub. The hub fans them out at once, so a deep
	// channel would only hide stale pictures behind a slow consumer.
	packetsBuffer = 8
)

// Viewer is a WebRTC receiver for one screen_agent video track, also exposing
// the "input" DataChannel that drives the remote PC through input_bridge.py.
// It implements driver.Stream so Pinky's mirror and frame shots consume it
// like any other stream.
type Viewer struct {
	sig       *signalClient
	pc        *webrtc.PeerConnection
	dc        *webrtc.DataChannel
	sessionID string
	ws        *websocket.Conn
	cancel    context.CancelFunc
	log       *slog.Logger

	pk      chan driver.Packet
	done    chan struct{}
	first   chan struct{} // closed when the first key frame is emitted
	firstOnce sync.Once
	mu      sync.Mutex
	err     error
	ssrc    uint32 // remote video SSRC, for PLI
	w, h    int    // video dimensions from the latest key frame, for Size and input ratios
	// lastKey is the latest complete VP8 key frame, cached for Snapshot without
	// consuming pk (which the gateway's video hub owns). keyCh is closed and
	// replaced whenever a newer key frame arrives.
	lastKey []byte
	keySeq  uint64
	keyCh   chan struct{}
	// resolution is the output size preset last requested from screen_agent.py
	// ("native" or "WxH"). It is re-sent when the DataChannel opens so the
	// choice survives reconnects, like the reference web viewer's onopen hook.
	resolution string
}

// Open joins the signaling server, offers a receive-only VP8 video track and
// an "input" DataChannel, and returns once the first VP8 key frame arrived.
// VP8 matches the reference web viewer (which negotiates VP8 with aiortc), so
// dynamic resolution changes work without H.264's level-limit or SPS/PPS
// reconfiguration issues. deviceName selects the registered agent from
// /api/agents/list; sessionID, when non-empty, bypasses that lookup.
// resolution, when set, is the output size preset sent as the first control
// message when the DataChannel opens, matching the reference web viewer's
// channel.onopen hook.
func Open(ctx context.Context, sigBase, token, deviceName, sessionID, resolution string, log *slog.Logger) (*Viewer, error) {
	m := &webrtc.MediaEngine{}
	// Only offer VP8 so aiortc must answer with VP8.
	if err := m.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:  webrtc.MimeTypeVP8,
			ClockRate: 90000,
		},
		PayloadType: 96,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, err
	}
	se := webrtc.SettingEngine{}
	se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled) // LAN host candidates only
	api := webrtc.NewAPI(webrtc.WithMediaEngine(m), webrtc.WithSettingEngine(se))
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return nil, err
	}

	sig := newSignalClient(sigBase, token, fmt.Sprintf("pinky-%d", time.Now().UnixNano()))
	v := &Viewer{
		sig: sig, pc: pc, log: logger(log), resolution: resolution,
		pk: make(chan driver.Packet, packetsBuffer), done: make(chan struct{}), first: make(chan struct{}),
		keyCh: make(chan struct{}),
	}
	v.cancel = func() { _ = pc.Close() }

	cleanup := func(err error) {
		v.fail(err)
		_ = pc.Close()
		if v.ws != nil {
			_ = v.ws.Close()
		}
	}
	ok := false
	defer func() {
		if !ok {
			cleanup(errors.New("webrtcscreen: open failed"))
		}
	}()

	dc, err := pc.CreateDataChannel("input", nil)
	if err != nil {
		return nil, err
	}
	v.dc = dc
	// screen_agent.py resets its output preset when a peer reconnects, so
	// send the chosen resolution again whenever the DataChannel opens.
	dc.OnOpen(func() { _ = v.sendResolution() })
	if _, err := pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{
		Direction: webrtc.RTPTransceiverDirectionRecvonly,
	}); err != nil {
		return nil, err
	}
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil || c.ToJSON().Candidate == "" {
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
		go func() {
			sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = sig.postICE(sctx, v.sessionID, icePayload{
				Candidate: j.Candidate, SDPMid: mid, SDPMLineIndex: &idx,
			})
		}()
	})
	pc.OnTrack(func(track *webrtc.TrackRemote, recv *webrtc.RTPReceiver) {
		v.readTrack(track, recv)
	})
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateFailed || state == webrtc.PeerConnectionStateClosed {
			v.fail(fmt.Errorf("webrtcscreen: peer connection %s", state))
		}
	})

	discovered := sessionID == ""
	if discovered {
		sessionID, err = sig.findSessionWithGrace(ctx, deviceName, sessionGrace)
		if err != nil {
			return nil, err
		}
	}
	v.sessionID = sessionID
	// The signaling server forwards answers and agent ICE over this WebSocket,
	// so join before sending the offer.
	ws, err := sig.dialWS(sessionID)
	if err != nil {
		return nil, err
	}
	v.ws = ws

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return nil, err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		return nil, err
	}
	select {
	case <-gathered:
	case <-time.After(iceGatherWait):
		v.log.Warn("webrtcscreen: ICE gathering timed out, offering current candidates")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	loc := pc.LocalDescription()
	if err := sig.postOffer(ctx, sessionID, sdpPayload{Type: loc.Type.String(), SDP: loc.SDP}); err != nil {
		return nil, err
	}
	go v.readSignals()
	if discovered {
		go v.watchSession(ctx, deviceName, sessionID)
	}

	// Wait for the first key frame so the player's first picture is ready when
	// Open returns (same contract as mjpeg.NewStream). readTrack signals it
	// without consuming the packet.
	select {
	case <-v.first:
	case <-v.done:
		return nil, v.Err()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ok = true
	return v, nil
}

func (v *Viewer) readSignals() {
	defer func() {
		_ = v.ws.Close()
		v.fail(errors.New("webrtcscreen: signaling closed"))
		_ = v.pc.Close()
	}()
	for {
		m, err := readMessage(v.ws)
		if err != nil {
			return
		}
		switch m.Type {
		case "answer":
			if m.SDP == nil {
				continue
			}
			if err := v.pc.SetRemoteDescription(webrtc.SessionDescription{
				Type: webrtc.SDPTypeAnswer, SDP: m.SDP.SDP,
			}); err != nil {
				v.log.Warn("webrtcscreen: bad answer", "err", err)
				return
			}
		case "ice":
			if m.Candidate == nil || m.Candidate.Candidate == "" {
				continue
			}
			idx := uint16(0)
			if m.Candidate.SDPMLineIndex != nil {
				idx = uint16(*m.Candidate.SDPMLineIndex)
			}
			mid := m.Candidate.SDPMid
			if err := v.pc.AddICECandidate(webrtc.ICECandidateInit{
				Candidate: m.Candidate.Candidate, SDPMid: &mid, SDPMLineIndex: &idx,
			}); err != nil {
				v.log.Warn("webrtcscreen: bad ICE", "err", err)
			}
		case "closed":
			return
		}
	}
}

// watchSession fails Open fast when the agent re-registers under a new session
// while its answer is pending. signaling_server.py closes a session when its
// last viewer disconnects, and screen_agent.py answers by closing all peers and
// registering a fresh session_id; an offer aimed at the old session would hang
// until the open timeout with neither an answer nor a "closed" for the viewer.
func (v *Viewer) watchSession(ctx context.Context, deviceName, sessionID string) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	misses := 0
	const maxMisses = 5
	for {
		select {
		case <-t.C:
			wctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			cur, err := v.sig.findSession(wctx, deviceName)
			cancel()
			if err != nil {
				// A brief "state=closed" window while screen_agent.py
				// re-registers is not a lost session; tolerate it.
				if errors.Is(err, errNoRegisteredAgent) {
					misses++
					if misses < maxMisses {
						continue
					}
				}
				v.fail(fmt.Errorf("webrtcscreen: agent session lost: %w", err))
				return
			}
			misses = 0
			if cur != sessionID {
				v.fail(errors.New("webrtcscreen: agent session changed"))
				return
			}
		case <-v.done:
			return
		case <-ctx.Done():
			return
		}
	}
}

func (v *Viewer) readTrack(track *webrtc.TrackRemote, recv *webrtc.RTPReceiver) {
	var d vp8Depacketizer
	var base uint32
	hasBase := false
	v.mu.Lock()
	v.ssrc = uint32(track.SSRC())
	v.mu.Unlock()
	go v.readRTCP(recv)
	defer func() {
		v.fail(errors.New("webrtcscreen: video track ended"))
		_ = v.pc.Close()
	}()
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		if !hasBase {
			base, hasBase = pkt.Timestamp, true
		}
		frame := d.push(pkt.Payload, pkt.Timestamp, pkt.Marker)
		if frame == nil {
			continue
		}
		key, w, h := vp8FrameInfo(frame)
		if key && w > 0 && h > 0 {
			v.mu.Lock()
			v.w, v.h = w, h
			v.lastKey = append([]byte(nil), frame...)
			v.keySeq++
			close(v.keyCh)
			v.keyCh = make(chan struct{})
			v.mu.Unlock()
		}
		for _, out := range vp8Packets(frame, pkt.Timestamp, base) {
			select {
			case v.pk <- out:
			case <-v.done:
				return
			}
			if out.KeyFrame {
				v.firstOnce.Do(func() { close(v.first) })
			}
		}
	}
}

// readRTCP drains RTCP and answers NACKs; dropping them would make pion's
// retransmission buffer grow without bound. It also sends REMB bandwidth
// estimates so aiortc raises its VP8 bitrate from 500 kbps to 1.5 Mbps,
// matching the REMB Chrome's WebRTC stack sends for the reference web viewer.
func (v *Viewer) readRTCP(recv *webrtc.RTPReceiver) {
	go v.sendREMB()
	for {
		if _, _, err := recv.ReadRTCP(); err != nil {
			return
		}
	}
}

// sendREMB periodically reports a 1.5 Mbps bandwidth estimate for the remote
// video SSRC. aiortc's rtcrtpsender applies REMB to Vp8Encoder.target_bitrate
// on arrival, so one report is enough to raise the bitrate; repeating it keeps
// the encoder there after a reconnect or a resolution change.
func (v *Viewer) sendREMB() {
	send := func() {
		v.mu.Lock()
		ssrc := v.ssrc
		v.mu.Unlock()
		if ssrc == 0 {
			return
		}
		_ = v.pc.WriteRTCP([]rtcp.Packet{&rtcp.ReceiverEstimatedMaximumBitrate{
			Bitrate:    rembBitrate,
			SenderSSRC: 1, // local sender SSRC; aiortc only matches SSRCs
			SSRCs:      []uint32{ssrc},
		}})
	}
	send()
	t := time.NewTicker(rembEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			send()
		case <-v.done:
			return
		}
	}
}

// RequestKeyFrame asks aiortc for a fresh key frame, implementing video's
// keyFrameRequester so the decoder can recover after a lost packet.
func (v *Viewer) RequestKeyFrame() {
	v.mu.Lock()
	ssrc := v.ssrc
	v.mu.Unlock()
	if ssrc == 0 {
		return
	}
	_ = v.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: ssrc}})
}

// snapshotWait bounds how long Snapshot waits for a key frame requested by PLI.
const snapshotWait = time.Second

// Snapshot decodes one complete VP8 key frame of this stream into an RGBA
// picture without consuming pk (which the gateway's video hub owns). It is
// used for screen reads when the control port's winapp screenshot is
// unavailable. It asks aiortc for a fresh key frame once, waiting up to
// snapshotWait for one and falling back to the last cached key frame (Open
// already waited for the first one, so it is non-empty).
func (v *Viewer) Snapshot(ctx context.Context) (image.Image, error) {
	v.mu.Lock()
	keyCh, key := v.keyCh, append([]byte(nil), v.lastKey...)
	v.mu.Unlock()
	if len(key) == 0 {
		return nil, errors.New("webrtcscreen: no VP8 key frame yet")
	}
	v.RequestKeyFrame()
	timer := time.NewTimer(snapshotWait)
	defer timer.Stop()
	select {
	case <-keyCh:
		v.mu.Lock()
		key = append([]byte(nil), v.lastKey...)
		v.mu.Unlock()
	case <-timer.C:
	case <-v.done:
		return nil, v.Err()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dec, err := video.NewDecoder(driver.VP8, video.DecoderOptions{Software: true})
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	if err := dec.Send(driver.Packet{Data: key, KeyFrame: true}); err != nil {
		return nil, err
	}
	pic, ok, err := dec.Receive()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("webrtcscreen: no picture from VP8 key frame")
	}
	dst := image.NewRGBA(image.Rect(0, 0, pic.Width, pic.Height))
	if err := dec.Convert(dst); err != nil {
		return nil, err
	}
	return dst, nil
}

// SetResolution asks screen_agent.py to change its encoded output size, as a
// top-level {"type":"control","action":"set_resolution","resolution":...}
// message over the "input" DataChannel (not wrapped in an input event). It
// remembers the preset so sendResolution can re-apply it on reconnect.
func (v *Viewer) SetResolution(preset string) error {
	if !driver.ValidStreamResolutionPreset(preset) {
		return fmt.Errorf("webrtcscreen: invalid resolution preset %q", preset)
	}
	v.mu.Lock()
	v.resolution = preset
	v.mu.Unlock()
	return v.sendResolution()
}

// sendResolution sends the remembered preset if the DataChannel is open; it
// is a no-op while the channel is still connecting.
func (v *Viewer) sendResolution() error {
	v.mu.Lock()
	preset := v.resolution
	v.mu.Unlock()
	if preset == "" || v.dc == nil || v.dc.ReadyState() != webrtc.DataChannelStateOpen {
		return nil
	}
	b, err := json.Marshal(map[string]any{
		"type": "control", "action": "set_resolution", "resolution": preset,
	})
	if err != nil {
		return err
	}
	return v.dc.SendText(string(b))
}

// SendInput sends one input event to screen_agent's input_bridge.py over the
// "input" DataChannel, as {"type":"input","event":{...}}.
func (v *Viewer) SendInput(event map[string]any) error {
	if v.dc == nil || v.dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("webrtcscreen: input channel is not open")
	}
	b, err := json.Marshal(map[string]any{"type": "input", "event": event})
	if err != nil {
		return err
	}
	return v.dc.SendText(string(b))
}

// InputOpen reports whether the DataChannel is ready for input.
func (v *Viewer) InputOpen() bool {
	return v.dc != nil && v.dc.ReadyState() == webrtc.DataChannelStateOpen
}

// driver.Stream implementation.

func (v *Viewer) Codec() driver.Codec { return driver.VP8 }
func (v *Viewer) Size() (int, int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.w, v.h
}
func (v *Viewer) Packets() <-chan driver.Packet { return v.pk }
func (v *Viewer) Err() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.err
}
func (v *Viewer) fail(err error) {
	v.mu.Lock()
	if v.err == nil {
		v.err = err
	}
	v.mu.Unlock()
	select {
	case <-v.done:
	default:
		close(v.done)
	}
}
func (v *Viewer) Close() error {
	v.fail(errors.New("webrtcscreen: closed"))
	if v.ws != nil {
		_ = v.ws.Close()
	}
	return v.pc.Close()
}

func logger(log *slog.Logger) *slog.Logger {
	if log == nil {
		return slog.New(slog.NewTextHandler(discardWriter{}, nil))
	}
	return log
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }
