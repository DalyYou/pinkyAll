package webrtcscreen

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
)

// vp8KeyFrame builds a minimal VP8 key frame with the given display size.
func vp8KeyFrame(w, h int) []byte {
	b := make([]byte, 10)
	b[0] = 0x10 // P=0 (key frame), version=0, show_frame=1
	b[3], b[4], b[5] = 0x9d, 0x01, 0x2a
	binary.LittleEndian.PutUint16(b[6:8], uint16(w))
	binary.LittleEndian.PutUint16(b[8:10], uint16(h))
	return b
}

func vp8DeltaFrame() []byte {
	return []byte{0x11, 0xaa, 0xbb, 0xcc} // P=1 (delta frame)
}

func TestVP8PayloadDescriptor(t *testing.T) {
	cases := []struct {
		name  string
		raw   []byte
		start bool
		data  []byte
	}{
		{"simple start", append([]byte{0x10}, []byte{1, 2, 3}...), true, []byte{1, 2, 3}},
		{"simple cont", append([]byte{0x00}, []byte{4, 5}...), false, []byte{4, 5}},
		{"long picture id", []byte{0x90, 0x80, 0x2a, 0x01, 0x10, 0x20}, true, []byte{0x01, 0x10, 0x20}},
		{"short picture id + tl0 + tk", []byte{0x90, 0xf0, 0x2a, 0x07, 0x1f, 0x09, 0x08}, true, []byte{0x09, 0x08}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, start, ok := vp8Payload(tc.raw)
			if !ok || start != tc.start || !bytes.Equal(data, tc.data) {
				t.Fatalf("vp8Payload(%x) = %x, %v, %v; want %x, %v, true", tc.raw, data, start, ok, tc.data, tc.start)
			}
		})
	}
	if _, _, ok := vp8Payload([]byte{0x10}); ok {
		t.Error("truncated descriptor accepted")
	}
	if _, _, ok := vp8Payload([]byte{0x90, 0x80, 0x80}); ok {
		t.Error("truncated long picture id accepted")
	}
}

func TestVP8DepacketizerSingleAndFragmented(t *testing.T) {
	var d vp8Depacketizer
	frame := append(vp8KeyFrame(1280, 720), bytes.Repeat([]byte{0x55}, 40)...)
	// One RTP packet per VP8 frame.
	if got := d.push(append([]byte{0x10}, frame[:10]...), 9000, false); got != nil {
		t.Fatalf("non-marker returned %x", got)
	}
	if got := d.push(append([]byte{0x00}, frame[10:]...), 9000, true); !bytes.Equal(got, frame) {
		t.Fatalf("fragmented = %x, want %x", got, frame)
	}
	// A second frame in a single packet with a new timestamp.
	delta := vp8DeltaFrame()
	if got := d.push(append([]byte{0x10}, delta...), 18000, true); !bytes.Equal(got, delta) {
		t.Fatalf("single = %x, want %x", got, delta)
	}
}

func TestVP8DepacketizerLossDropsFrame(t *testing.T) {
	var d vp8Depacketizer
	frame := vp8KeyFrame(1920, 1080)
	// Lost first packet (S=1): continuation alone must not produce a frame.
	if got := d.push(append([]byte{0x00}, frame[5:]...), 9000, true); got != nil {
		t.Fatalf("orphan continuation produced %x", got)
	}
	// Next frame recovers.
	if got := d.push(append([]byte{0x10}, frame...), 18000, true); !bytes.Equal(got, frame) {
		t.Fatalf("recovery = %x, want %x", got, frame)
	}
	// A frame whose marker never arrives is dropped when the timestamp moves.
	_ = d.push(append([]byte{0x10}, frame[:8]...), 27000, false)
	if got := d.push(append([]byte{0x10}, frame...), 36000, true); !bytes.Equal(got, frame) {
		t.Fatalf("after incomplete frame = %x, want %x", got, frame)
	}
}

func TestVP8FrameInfo(t *testing.T) {
	for _, sz := range [][2]int{{1280, 720}, {1920, 1080}, {1600, 900}} {
		key, w, h := vp8FrameInfo(vp8KeyFrame(sz[0], sz[1]))
		if !key || w != sz[0] || h != sz[1] {
			t.Errorf("vp8FrameInfo(%dx%d) = %v, %d, %d", sz[0], sz[1], key, w, h)
		}
	}
	key, w, h := vp8FrameInfo(vp8DeltaFrame())
	if key || w != 0 || h != 0 {
		t.Errorf("vp8FrameInfo(delta) = %v, %d, %d", key, w, h)
	}
}

func TestVP8Packets(t *testing.T) {
	frame := vp8KeyFrame(1280, 720)
	out := vp8Packets(frame, 90000+45000, 90000)
	if len(out) != 1 {
		t.Fatalf("vp8Packets = %d, want 1", len(out))
	}
	p := out[0]
	if p.Config || !p.KeyFrame || !bytes.Equal(p.Data, frame) || p.PTS != 500*time.Millisecond {
		t.Errorf("vp8Packets = %+v", p)
	}
	var v *Viewer
	if v.Codec() != driver.VP8 {
		t.Errorf("codec = %v", v.Codec())
	}
}
