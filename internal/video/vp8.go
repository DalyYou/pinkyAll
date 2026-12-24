package video

import "encoding/binary"

// VP8FrameInfo reads the frame type from the VP8 frame tag and, for a key
// frame, the exact display dimensions from the key frame header (RFC 6386
// §9.2/§9.3): 3-byte tag, 3-byte start code 0x9d 0x01 0x2a, 14-bit width and
// height. Delta frames carry no dimensions, so they return 0, 0.
func VP8FrameInfo(frame []byte) (key bool, w, h int) {
	if len(frame) < 3 {
		return false, 0, 0
	}
	key = frame[0]&0x01 == 0
	if !key || len(frame) < 10 {
		return key, 0, 0
	}
	if frame[3] != 0x9d || frame[4] != 0x01 || frame[5] != 0x2a {
		return key, 0, 0
	}
	w = int(binary.LittleEndian.Uint16(frame[6:8]) & 0x3fff)
	h = int(binary.LittleEndian.Uint16(frame[8:10]) & 0x3fff)
	return key, w, h
}
