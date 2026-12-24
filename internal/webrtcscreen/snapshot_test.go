package webrtcscreen

import (
	"context"
	"errors"
	"testing"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/video"
)

// A real 64x64 red VP8 key frame (ffmpeg -f lavfi -i color=c=red:size=64x64:rate=1
// -frames:v 1 -c:v libvpx -b:v 20k -qmin 0 -qmax 10 -f ivf -). Snapshot decodes
// this to check the fallback path without a live peer connection.
var snapshotRedFrame = []byte{
	0xf0, 0x03, 0x00, 0x9d, 0x01, 0x2a, 0x40, 0x00, 0x40, 0x00, 0x00, 0x07, 0x08, 0x85, 0x85, 0x88,
	0x99, 0x84, 0x88, 0x00, 0xa6, 0x10, 0x13, 0xad, 0x50, 0x1f, 0xc0, 0x1f, 0xd0, 0x10, 0x38, 0xd2,
	0x7e, 0x41, 0x6a, 0x42, 0x60, 0x0a, 0xb1, 0x80, 0x00, 0xfe, 0xfd, 0x6e, 0xf3, 0xff, 0xef, 0x1f,
	0xa0, 0xf8, 0xec, 0x83, 0xfe, 0xf1, 0xff, 0xff, 0xf9, 0xdd, 0x4b, 0x57, 0xdc, 0x83, 0x67, 0xff,
	0xce, 0xc4, 0x00,
}

func TestViewerSnapshot(t *testing.T) {
	if err := video.Load(); err != nil {
		if errors.Is(err, video.ErrNotFound) {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if _, err := video.NewDecoder(driver.VP8, video.DecoderOptions{Software: true}); err != nil {
		t.Skip(err) // system FFmpeg may lack a vp8 decoder
	}
	v := &Viewer{
		lastKey: append([]byte(nil), snapshotRedFrame...),
		keyCh:   make(chan struct{}),
		done:    make(chan struct{}),
	}
	defer v.fail(errors.New("test done"))
	img, err := v.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 64 {
		t.Errorf("Snapshot bounds = %v, want 64x64", b)
	}
	// Snapshot must not consume pk (owned by the gateway's video hub).
	select {
	case p := <-v.Packets():
		t.Errorf("Snapshot consumed a packet: %+v", p)
	default:
	}
}
