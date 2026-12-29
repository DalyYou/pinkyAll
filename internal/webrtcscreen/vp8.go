// Package webrtcscreen implements a WebRTC viewer for the screen_agent.py
// used by windows_remote: it joins the signaling server, receives the VP8
// video track as complete frames for Pinky's mirror, and sends pointer and
// keyboard input back over the "input" DataChannel.
package webrtcscreen

import (
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/video"
)

const (
	clockRate       = 90000   // VP8 RTP clock
	maxVP8FrameLen  = 4 << 20 // a single fragmented key frame, e.g. 1080p
)

// vp8Depacketizer reassembles RFC 7741 RTP payloads into complete VP8 frames.
// aiortc's Vp8Encoder packetizes one encoded frame into consecutive RTP
// packets sharing a timestamp, with S=1/PID=0 on the first, and marker=1 on
// the last. A frame whose first packet was lost is dropped rather than fed
// half-decoded to FFmpeg.
type vp8Depacketizer struct {
	buf    []byte
	ts     uint32
	have   bool
	broken bool
}

func (d *vp8Depacketizer) reset() {
	d.buf = d.buf[:0]
	d.have = false
	d.broken = false
}

// vp8Payload splits an RFC 7741 descriptor off payload, returning the frame
// data and whether this packet starts a partition (S=1).
func vp8Payload(p []byte) (data []byte, start bool, ok bool) {
	if len(p) < 2 {
		return nil, false, false
	}
	octet := p[0]
	extended := octet&0x80 != 0
	start = octet&0x10 != 0
	pos := 1
	if extended {
		ext := p[pos]
		pos++
		if ext&0x80 != 0 { // I: PictureID, 7 or 15 bits
			if len(p) <= pos {
				return nil, false, false
			}
			if p[pos]&0x80 != 0 {
				pos += 2
			} else {
				pos++
			}
		}
		if ext&0x40 != 0 { // L: TL0PICIDX
			pos++
		}
		if ext&0x30 != 0 { // T or K: one byte
			pos++
		}
	}
	if pos > len(p) {
		return nil, false, false
	}
	return p[pos:], start, true
}

// push adds one RTP payload and returns the completed VP8 frame when marker is
// set, or nil while a frame is still in progress. ts is the RTP timestamp;
// marker is the RTP packet's marker bit (1 on the last packet of a frame).
func (d *vp8Depacketizer) push(payload []byte, ts uint32, marker bool) []byte {
	data, start, ok := vp8Payload(payload)
	if !ok {
		d.reset()
		return nil
	}
	if !d.have || ts != d.ts {
		// A new frame. If the previous one never saw its marker, drop it.
		d.buf = append(d.buf[:0], data...)
		d.ts = ts
		d.have = true
		d.broken = !start // missing the first packet of the frame
	} else {
		d.buf = append(d.buf, data...)
	}
	if len(d.buf) > maxVP8FrameLen {
		d.reset()
		return nil
	}
	if !marker {
		return nil
	}
	frame, broken := d.buf, d.broken
	d.buf, d.have, d.broken = nil, false, false
	if broken || len(frame) == 0 {
		return nil
	}
	return frame
}

// vp8FrameInfo is video.VP8FrameInfo, kept local for this package's callers.
func vp8FrameInfo(frame []byte) (key bool, w, h int) { return video.VP8FrameInfo(frame) }

// vp8Packets turns one complete VP8 frame into driver.Packets. VP8 has no
// separate configuration packets: dimensions and key frame state are in the
// frame itself.
func vp8Packets(frame []byte, ts, base uint32) []driver.Packet {
	key, _, _ := video.VP8FrameInfo(frame)
	return []driver.Packet{{
		Data:     frame,
		PTS:      time.Duration(ts-base) * time.Second / clockRate,
		KeyFrame: key,
		Arrived:  time.Now(),
	}}
}
