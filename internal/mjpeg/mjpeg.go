// Package mjpeg turns an HTTP multipart/x-mixed-replace JPEG stream (as
// WebDriverAgent and the Windows screen agent serve) into a driver.Stream of
// Annex B H.264 for Pinky's mirror and recorder, which take only H.264/HEVC.
package mjpeg

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/h264enc"
)

// maxJPEG bounds one frame: a full-size screenshot at high quality is a few
// megabytes.
const maxJPEG = 32 << 20

// Stream settings for an MJPEG source.
const (
	fps     = 15
	bitRate = 2_500_000
	// refresh is how often an unchanged picture is sent again as a key frame,
	// so a viewer that joins late gets a picture without waiting for the
	// screen to change.
	refresh = 10 * time.Second
)

// Frame is one picture from a FrameSource. key identifies its encoded bytes,
// so a picture that did not change is not decoded or encoded again.
type Frame struct {
	Key    uint64
	Decode func() (image.Image, error)
	Size   func() (int, int, error) // reads the encoded size without decoding
}

// FrameSource yields pictures one at a time.
type FrameSource interface {
	Next(ctx context.Context) (Frame, error)
	Close() error
}

// Reader reads a multipart/x-mixed-replace JPEG stream: an HTTP response whose
// parts are each one JPEG, framed as
//
//	--BoundaryString\r\n
//	Content-type: image/jpeg\r\n
//	Content-Length: 79549\r\n
//	\r\n
//	<JPEG bytes>
//
// It is lenient about the blank lines around parts and finds the end of a
// part without Content-Length by its JPEG end marker.
type Reader struct {
	r    *bufio.Reader
	body io.Closer
}

// NewReader reads MJPEG parts from r. c is closed with Close; nil is fine.
func NewReader(r io.Reader, c io.Closer) *Reader {
	return &Reader{r: bufio.NewReaderSize(r, 64<<10), body: c}
}

// Open connects to an MJPEG server and returns its frames.
func Open(ctx context.Context, hc *http.Client, url string) (FrameSource, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MJPEG: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("MJPEG: HTTP %d", resp.StatusCode)
	}
	return NewReader(resp.Body, resp.Body), nil
}

// Next returns the next part's JPEG bytes.
func (m *Reader) nextJPEG() ([]byte, error) {
	length := -1
	inHeaders := false
	for {
		line, err := m.r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "--"):
			inHeaders, length = true, -1
		case inHeaders && line == "":
			return m.body2(length)
		case inHeaders:
			k, v, ok := strings.Cut(line, ":")
			if ok && strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
				if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 && n <= maxJPEG {
					length = n
				}
			}
		}
	}
}

func (m *Reader) body2(length int) ([]byte, error) {
	if length >= 0 {
		b := make([]byte, length)
		if _, err := io.ReadFull(m.r, b); err != nil {
			return nil, err
		}
		return b, nil
	}
	var buf bytes.Buffer
	var prev byte
	for buf.Len() <= maxJPEG {
		c, err := m.r.ReadByte()
		if err != nil {
			return nil, err
		}
		buf.WriteByte(c)
		if prev == 0xFF && c == 0xD9 {
			return buf.Bytes(), nil
		}
		prev = c
	}
	return nil, errors.New("MJPEG: frame too large")
}

// Next implements FrameSource.
func (m *Reader) Next(ctx context.Context) (Frame, error) {
	if err := ctx.Err(); err != nil {
		return Frame{}, err
	}
	b, err := m.nextJPEG()
	if err != nil {
		if ctx.Err() != nil {
			return Frame{}, ctx.Err()
		}
		return Frame{}, fmt.Errorf("MJPEG: %w", err)
	}
	return Frame{
		Key:    Key(b),
		Decode: func() (image.Image, error) { return jpeg.Decode(bytes.NewReader(b)) },
		Size: func() (int, int, error) {
			c, err := jpeg.DecodeConfig(bytes.NewReader(b))
			return c.Width, c.Height, err
		},
	}, nil
}

// Close implements FrameSource.
func (m *Reader) Close() error {
	if m.body != nil {
		return m.body.Close()
	}
	return nil
}

// Key hashes a frame's encoded bytes.
func Key(b []byte) uint64 {
	h := fnv.New64a()
	h.Write(b)
	return h.Sum64()
}

// NewStream opens a source and starts encoding it to H.264, returning once the
// first frame is encoded so Size is known.
func NewStream(ctx context.Context, log *slog.Logger, open func(context.Context) (FrameSource, error),
	screenW, screenH int) (driver.Stream, error) {
	if err := h264enc.Available(); err != nil {
		return nil, fmt.Errorf("the live picture needs an H.264 encoder: %w", err)
	}
	sctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	src, err := open(sctx)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("video: %w", err)
	}
	s := &stream{src: src, log: logTo(log), cancel: cancel, pk: make(chan driver.Packet, 64), done: make(chan struct{}),
		screenW: screenW, screenH: screenH}
	first := make(chan error, 1)
	go s.run(sctx, first)
	select {
	case err := <-first:
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("video: %w", err)
		}
		return s, nil
	case <-ctx.Done():
		s.Close()
		return nil, ctx.Err()
	}
}

type stream struct {
	src     FrameSource
	log     *slog.Logger
	cancel  context.CancelFunc
	pk      chan driver.Packet
	done    chan struct{}
	screenW int
	screenH int
	w, h    int

	mu  sync.Mutex
	err error
}

func logTo(log *slog.Logger) *slog.Logger {
	if log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return log
}

func (s *stream) run(ctx context.Context, first chan<- error) {
	defer close(s.done)
	defer close(s.pk)
	var (
		enc     *h264enc.Encoder
		lastKey uint64
		lastAt  time.Time
		start   = time.Now()
		started bool
	)
	defer func() {
		if enc != nil {
			enc.Close()
		}
	}()
	fail := func(err error) {
		s.mu.Lock()
		if s.err == nil {
			s.err = err
		}
		s.mu.Unlock()
		if !started {
			first <- err
		}
	}
	for {
		f, err := s.src.Next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				err = nil
			}
			fail(err)
			return
		}
		now := time.Now()
		forceKey := started && now.Sub(lastAt) >= refresh
		if started && f.Key == lastKey && !forceKey {
			continue
		}
		img, err := f.Decode()
		if err != nil {
			continue // a damaged frame; the next one will do
		}
		y, uv, w, h := toNV12(img)
		if w == 0 {
			continue
		}
		if enc != nil {
			if ew, eh := enc.Size(); ew != w || eh != h {
				enc.Close()
				enc = nil
			}
		}
		if enc == nil {
			if enc, err = h264enc.New(w, h, h264enc.Options{FPS: fps, BitRate: bitRate}); err != nil {
				fail(err)
				return
			}
			s.log.Info("mjpeg: encoding the live picture", "encoder", enc.Name(),
				"size", fmt.Sprintf("%dx%d", w, h), "fps", fps, "bitrate", bitRate)
			forceKey = true
			s.mu.Lock()
			s.w, s.h = w, h
			s.mu.Unlock()
		}
		out, err := enc.Encode(y, uv, now.Sub(start), forceKey)
		if err != nil {
			fail(err)
			return
		}
		taken := enc.PacketTimes()
		lastKey, lastAt = f.Key, now
		for i, e := range out {
			pts := now.Sub(start)
			if i < len(taken) {
				pts = taken[i]
			}
			if e.KeyFrame && len(e.Config) > 0 {
				if !s.send(ctx, driver.Packet{Data: e.Config, PTS: pts, Config: true}) {
					return
				}
			}
			if !s.send(ctx, driver.Packet{Data: e.Data, PTS: pts, KeyFrame: e.KeyFrame}) {
				return
			}
			if !started && e.KeyFrame {
				started = true
				first <- nil
			}
		}
	}
}

func (s *stream) send(ctx context.Context, p driver.Packet) bool {
	select {
	case s.pk <- p:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *stream) Codec() driver.Codec { return driver.H264 }

func (s *stream) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w, s.h
}

func (s *stream) Packets() <-chan driver.Packet { return s.pk }

func (s *stream) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *stream) Close() error {
	s.cancel()
	err := s.src.Close()
	<-s.done
	return err
}

func videoRangeTable(base, span int, centred bool) (t [256]byte) {
	for v := range t {
		if centred {
			n := (v - 128) * span
			if n >= 0 {
				n += 127
			} else {
				n -= 127
			}
			t[v] = clamp8(base + n/255)
			continue
		}
		t[v] = clamp8(base + (v*span+127)/255)
	}
	return t
}

var (
	fullToVideoY = videoRangeTable(16, 219, false)
	fullToVideoC = videoRangeTable(128, 224, true)
)

func clamp8(v int) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// toNV12 converts a picture to NV12 planes, cropped to even sizes.
func toNV12(img image.Image) (y, uv []byte, w, h int) {
	b := img.Bounds()
	w, h = b.Dx()&^1, b.Dy()&^1
	if w <= 0 || h <= 0 {
		return nil, nil, 0, 0
	}
	y = make([]byte, w*h)
	uv = make([]byte, w*h/2)
	if yc, ok := img.(*image.YCbCr); ok && yc.SubsampleRatio == image.YCbCrSubsampleRatio420 {
		for row := 0; row < h; row++ {
			src := yc.Y[yc.YOffset(b.Min.X, b.Min.Y+row):]
			dst := y[row*w : (row+1)*w]
			for col := 0; col < w; col++ {
				dst[col] = fullToVideoY[src[col]]
			}
		}
		for row := 0; row < h/2; row++ {
			ci := yc.COffset(b.Min.X, b.Min.Y+2*row)
			dst := uv[row*w : (row+1)*w]
			for col := 0; col < w/2; col++ {
				dst[2*col] = fullToVideoC[yc.Cb[ci+col]]
				dst[2*col+1] = fullToVideoC[yc.Cr[ci+col]]
			}
		}
		return y, uv, w, h
	}
	for row := 0; row < h; row += 2 {
		for col := 0; col < w; col += 2 {
			var cb, cr int
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					r, g, bl, _ := img.At(b.Min.X+col+dx, b.Min.Y+row+dy).RGBA()
					r8, g8, b8 := int(r>>8), int(g>>8), int(bl>>8)
					y[(row+dy)*w+col+dx] = clamp8((66*r8+129*g8+25*b8+128)>>8 + 16)
					cb += (-38*r8 - 74*g8 + 112*b8 + 128) >> 8
					cr += (112*r8 - 94*g8 - 18*b8 + 128) >> 8
				}
			}
			uv[(row/2)*w+col] = clamp8(cb/4 + 128)
			uv[(row/2)*w+col+1] = clamp8(cr/4 + 128)
		}
	}
	return y, uv, w, h
}
