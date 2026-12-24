package mjpeg

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/h264enc"
)

func jpegFrame(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if x < w/2 {
				img.Set(x, y, color.RGBA{255, 0, 0, 255})
			} else {
				img.Set(x, y, color.RGBA{0, 0, 255, 255})
			}
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestReaderNext(t *testing.T) {
	f := jpegFrame(t, 64, 48)
	var body bytes.Buffer
	body.WriteString("--frame\r\nContent-Type: image/jpeg\r\n")
	body.WriteString("Content-Length: ")
	body.WriteString(itoa(len(f)))
	body.WriteString("\r\n\r\n")
	body.Write(f)
	body.WriteString("\r\n--frame--\r\n")

	r := NewReader(&body, nil)
	fr, err := r.Next(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if fr.Key != Key(f) {
		t.Fatalf("key mismatch")
	}
	img, err := fr.Decode()
	if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 48 {
		t.Fatalf("decode = %v, %v", img, err)
	}
	w, h, err := fr.Size()
	if err != nil || w != 64 || h != 48 {
		t.Fatalf("size = %d,%d,%v", w, h, err)
	}
}

func TestStreamEncodesH264(t *testing.T) {
	if err := h264enc.Available(); err != nil {
		t.Skip("no H.264 encoder:", err)
	}
	f := jpegFrame(t, 160, 120)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		fl, _ := w.(http.Flusher)
		for i := 0; i < 3; i++ {
			w.Write([]byte("--frame\r\nContent-Type: image/jpeg\r\nContent-Length: " + itoa(len(f)) + "\r\n\r\n"))
			w.Write(f)
			w.Write([]byte("\r\n"))
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := NewStream(ctx, nil, func(ctx context.Context) (FrameSource, error) {
		return Open(ctx, srv.Client(), srv.URL)
	}, 160, 120)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Codec() != "h264" {
		t.Fatalf("codec = %v", s.Codec())
	}
	w, h := s.Size()
	if w == 0 || h == 0 {
		t.Fatalf("size = %d,%d", w, h)
	}
	select {
	case p := <-s.Packets():
		if len(p.Data) == 0 {
			t.Fatal("empty packet")
		}
	case <-ctx.Done():
		t.Fatal("no packet")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
