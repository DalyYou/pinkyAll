package video

import (
	"encoding/binary"
	"testing"
)

func vp8KeyFrame(w, h int) []byte {
	f := make([]byte, 10)
	f[3], f[4], f[5] = 0x9d, 0x01, 0x2a
	binary.LittleEndian.PutUint16(f[6:8], uint16(w))
	binary.LittleEndian.PutUint16(f[8:10], uint16(h))
	return f
}

func TestVP8FrameInfo(t *testing.T) {
	if key, w, h := VP8FrameInfo(nil); key || w != 0 || h != 0 {
		t.Errorf("empty frame: key=%v %dx%d", key, w, h)
	}
	if key, w, h := VP8FrameInfo([]byte{0x10, 0x00}); key || w != 0 || h != 0 {
		t.Errorf("short frame: key=%v %dx%d", key, w, h)
	}
	key := vp8KeyFrame(1280, 720)
	if k, w, h := VP8FrameInfo(key); !k || w != 1280 || h != 720 {
		t.Errorf("key frame: key=%v %dx%d, want true 1280x720", k, w, h)
	}
	delta := append([]byte(nil), key...)
	delta[0] |= 0x01
	if k, w, h := VP8FrameInfo(delta); k || w != 0 || h != 0 {
		t.Errorf("delta frame: key=%v %dx%d, want false 0x0", k, w, h)
	}
	bad := append([]byte(nil), key...)
	bad[3] = 0x00
	if k, w, h := VP8FrameInfo(bad); !k || w != 0 || h != 0 {
		t.Errorf("bad start code: key=%v %dx%d, want true 0x0", k, w, h)
	}
}
