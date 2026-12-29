package winremote

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/screen"
)

// tcpServer is the smallest windows_remote/server.py that speaks JSON lines.
type tcpServer struct {
	ln             net.Listener
	token          string
	host           string
	shot           []byte
	cmds           []string
	deleted        []string
	failShot       bool
	windowsJSON    string
	windowsPlain   string
	shotPath       string // path written by the screenshot command
	hwndFailures   int    // fail the next N screenshot commands and rotate the HWND
	winappOut      string // stdout of a winapp ui command the fake does not know
	winappErr      string // stderr of such a command
	winappExit     int    // exit code of such a command
	winappTimedOut bool   // such a command was stopped at the server's timeout
	winappFail     bool   // such a command failed at the server (ok=false)
}

func newTCPServer(t *testing.T, token, host string) *tcpServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var buf image.RGBA = *image.NewRGBA(image.Rect(0, 0, 320, 180))
	buf.Set(0, 0, color.RGBA{255, 255, 255, 255})
	var pngBuf strings.Builder
	_ = png.Encode(&pngBuf, &buf)
	s := &tcpServer{ln: ln, token: token, host: host, shot: []byte(pngBuf.String())}
	go s.serve()
	t.Cleanup(func() { ln.Close() })
	return s
}

func (s *tcpServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *tcpServer) handle(conn net.Conn) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return
	}
	var req struct {
		Token   string `json:"token"`
		Action  string `json:"action"`
		Command string `json:"command"`
		Path    string `json:"path"`
	}
	_ = json.Unmarshal([]byte(line), &req)
	if req.Token != s.token {
		fmt.Fprintln(conn, `{"ok":false,"error":"Authentication failed"}`)
		return
	}
	if req.Action != "get_file" {
		s.cmds = append(s.cmds, req.Command)
	}
	var resp map[string]any
	switch {
	case req.Action == "get_file":
		if s.shotPath != "" && req.Path == s.shotPath {
			resp = map[string]any{"ok": true, "action": "get_file", "path": req.Path,
				"content_b64": base64.StdEncoding.EncodeToString(s.shot)}
		} else {
			resp = map[string]any{"ok": false, "error": "File not found: " + req.Path}
		}
	case strings.Contains(req.Command, "hostname"):
		resp = map[string]any{"ok": true, "exit_code": 0, "stdout": s.host + "\n"}
	case strings.Contains(req.Command, "screenshot"):
		if s.failShot {
			resp = map[string]any{"ok": false, "error": "winapp ui screenshot failed"}
		} else if s.hwndFailures > 0 {
			s.hwndFailures--
			s.windowsPlain = `HWND 66106: "Program Manager" (window, 6400x2160) [Progman] (explorer, PID 16744)` + "\n"
			resp = map[string]any{"ok": false, "error": "winapp ui screenshot failed: stale HWND"}
		} else {
			s.shotPath = screenshotOutput(req.Command)
			resp = map[string]any{"ok": true, "exit_code": 0, "stdout": `{"path":"` + s.shotPath + `"}`}
		}
	case strings.Contains(req.Command, "del /f /q"):
		s.deleted = append(s.deleted, strings.TrimSpace(strings.TrimPrefix(req.Command, "del /f /q")))
		resp = map[string]any{"ok": true, "exit_code": 0, "stdout": ""}
	case strings.Contains(req.Command, "list-windows"):
		out := s.windowsJSON
		if strings.Contains(req.Command, "--json") {
			if out == "" {
				out = `[{"title":"Notepad","process":"notepad.exe"}]`
			}
		} else {
			out = s.windowsPlain
			if out == "" {
				out = `HWND 66210: "Program Manager" (window, 6400x2160) [Progman] (explorer, PID 16744)` + "\n"
			}
		}
		resp = map[string]any{"ok": true, "exit_code": 0, "stdout": out}
	case strings.Contains(req.Command, "winapp ui"):
		switch {
		case s.winappTimedOut:
			resp = map[string]any{"ok": false, "timed_out": true, "exit_code": nil,
				"stdout": s.winappOut, "stderr": s.winappErr, "error": "Command timed out after 30s"}
		case s.winappFail:
			resp = map[string]any{"ok": false, "error": "Execution failed: boom"}
		default:
			resp = map[string]any{"ok": true, "exit_code": s.winappExit, "stdout": s.winappOut, "stderr": s.winappErr}
		}
	default:
		resp = map[string]any{"ok": true, "exit_code": 0, "stdout": ""}
	}
	b, _ := json.Marshal(resp)
	fmt.Fprintln(conn, string(b))
}

// screenshotOutput extracts the -o <path> argument from a winapp screenshot command.
func screenshotOutput(cmd string) string {
	fields := strings.Fields(cmd)
	for i, f := range fields {
		if f == "-o" && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	return ""
}

func TestConnectAndList(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	mjpeg := "http://192.168.2.101:9100"
	p := NewProvider(filepath.Join(t.TempDir(), "win-remote.json"))
	info, err := p.ConnectWin(context.Background(), srv.ln.Addr().String(), "secret", mjpeg, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != srv.ln.Addr().String() || info.Platform != driver.Windows || info.Connection != "remote" {
		t.Fatalf("info = %+v", info)
	}
	if info.Name != "WIN-BOX-1 ("+srv.ln.Addr().String()+")" {
		t.Fatalf("name = %q", info.Name)
	}
	infos, _ := p.List(context.Background())
	if len(infos) != 1 || infos[0].ID != info.ID {
		t.Fatalf("List = %+v", infos)
	}
}

func TestBadAddresses(t *testing.T) {
	p := NewProvider("")
	for _, tc := range [][3]string{
		{"", "secret", "http://h:9100"},
		{"host-no-port", "secret", "http://h:9100"},
		{"h:5000", "", "http://h:9100"},
		{"h:5000", "secret", "ftp://h:9100"},
	} {
		if _, err := p.ConnectWin(context.Background(), tc[0], tc[1], tc[2], "", ""); err == nil {
			t.Errorf("accepted bad addresses %v", tc)
		}
	}
}

func TestDeviceOperations(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	p := NewProvider("")
	if _, err := p.ConnectWin(context.Background(), srv.ln.Addr().String(), "secret", "http://h:9100", "", ""); err != nil {
		t.Fatal(err)
	}
	dev, err := p.Open(context.Background(), srv.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	ctx := context.Background()

	sc, err := dev.Observe(ctx, driver.ObserveOptions{})
	if err != nil || sc.Width != 320 || sc.Height != 180 || sc.App.Name != "Notepad" {
		t.Fatalf("Observe = %+v, %v", sc, err)
	}
	img, err := dev.Screenshot(ctx)
	if err != nil || img.Bounds().Dx() != 320 {
		t.Fatalf("Screenshot = %v, %v", img, err)
	}
	if err := dev.Tap(ctx, screen.Point{X: 10, Y: 20}, driver.TapOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := dev.Type(ctx, "hello world", driver.TypeOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := dev.Key(ctx, driver.KeyEnter); err != nil {
		t.Fatal(err)
	}
	if err := dev.Launch(ctx, "notepad.exe"); err != nil {
		t.Fatal(err)
	}
	if err := dev.Swipe(ctx, screen.Point{}, screen.Point{}, 0); !errors.Is(err, driver.ErrUnsupported) {
		t.Fatalf("Swipe = %v", err)
	}
	joined := strings.Join(srv.cmds, " | ")
	for _, want := range []string{"send-keys", "start"} {
		if !strings.Contains(joined, want) {
			t.Errorf("commands %q missing %q", joined, want)
		}
	}
}

func TestForgetAndRestart(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	path := filepath.Join(t.TempDir(), "win-remote.json")
	p := NewProvider(path)
	info, _ := p.ConnectWin(context.Background(), srv.ln.Addr().String(), "secret", "http://h:9100", "", "")
	p.Forget(info.ID)
	if infos, _ := p.List(context.Background()); len(infos) != 0 {
		t.Fatalf("after Forget = %+v", infos)
	}
	p2 := NewProvider(path)
	if infos, _ := p2.List(context.Background()); len(infos) != 0 {
		t.Fatalf("after restart = %+v", infos)
	}
}

func TestStreamMJPEG(t *testing.T) {
	f := jpegBytes(t, 160, 120)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		fl, _ := w.(http.Flusher)
		for i := 0; i < 2; i++ {
			fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(f))
			w.Write(f)
			w.Write([]byte("\r\n"))
			if fl != nil {
				fl.Flush()
			}
		}
	}))
	defer srv.Close()
	d := &Device{mjpeg: srv.URL}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := d.Stream(ctx, driver.StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Codec() != driver.H264 {
		t.Fatalf("codec = %v", s.Codec())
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

// TestObserveFallsBackToMJPEG: when winapp ui screenshot fails (the common
// case on a PC without winapp installed), Observe and Screenshot still get a
// real picture and dimensions from the MJPEG stream, so the agent never reads
// a 0x0 blank screen.
func TestObserveFallsBackToMJPEG(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	srv.failShot = true
	srv.windowsJSON = `{"windows":[{"title":"Notepad","process":"notepad.exe"}]}`
	f := jpegBytes(t, 160, 120)
	mjpeg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		for i := 0; i < 3; i++ {
			fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(f))
			w.Write(f)
			w.Write([]byte("\r\n"))
		}
	}))
	defer mjpeg.Close()
	p := NewProvider("")
	info, err := p.ConnectWin(context.Background(), srv.ln.Addr().String(), "secret", mjpeg.URL, "", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = info
	dev, err := p.Open(context.Background(), srv.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	sc, err := dev.Observe(context.Background(), driver.ObserveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Width != 160 || sc.Height != 120 {
		t.Errorf("Observe size = %dx%d, want 160x120", sc.Width, sc.Height)
	}
	if sc.App.Name != "Notepad" {
		t.Errorf("app = %q, want Notepad (wrapped list-windows JSON)", sc.App.Name)
	}
	img, err := dev.Screenshot(context.Background())
	if err != nil || img.Bounds().Dx() != 160 {
		t.Errorf("Screenshot = %v, %v", img, err)
	}
}

// TestWinappScreenshotDesktop: whole-desktop screenshot resolves the Program
// Manager HWND, writes to an absolute C:\Temp path, downloads by that exact
// path, and deletes the remote temp file. The fake get_file intentionally
// rejects any path other than the one winapp wrote (the original bug).
func TestWinappScreenshotDesktop(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	p := NewProvider("")
	if _, err := p.ConnectWin(context.Background(), srv.ln.Addr().String(), "secret", "", "http://h:8080", ""); err != nil {
		t.Fatal(err)
	}
	dev, err := p.Open(context.Background(), srv.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()

	img, err := dev.Screenshot(context.Background())
	if err != nil || img.Bounds().Dx() != 320 || img.Bounds().Dy() != 180 {
		t.Fatalf("Screenshot = %v, %v", img, err)
	}
	joined := strings.Join(srv.cmds, " | ")
	if !strings.Contains(joined, "screenshot -w 66210 --capture-screen -o "+remoteShotDir+`\pinky_shot_`) {
		t.Errorf("screenshot command missing Program Manager HWND or absolute output: %s", joined)
	}
	if !strings.HasPrefix(srv.shotPath, remoteShotDir+`\pinky_shot_`) || !strings.HasSuffix(srv.shotPath, ".png") {
		t.Errorf("shotPath = %q", srv.shotPath)
	}
	if len(srv.deleted) != 1 || strings.Trim(srv.deleted[0], `"`) != srv.shotPath {
		t.Errorf("deleted = %v, want [%q]", srv.deleted, srv.shotPath)
	}
}

func TestDesktopHWNDMissing(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	srv.windowsPlain = `HWND 123: "Notepad" (window, 800x600) [Notepad] (notepad.exe, PID 42)` + "\n"
	d := &Device{control: srv.ln.Addr().String(), token: "secret"}
	if _, err := d.desktopHWND(context.Background()); err == nil || !strings.Contains(err.Error(), "Program Manager HWND not found") {
		t.Fatalf("desktopHWND = %v", err)
	}
}

// refusedControlAddr returns a local TCP address on nothing (dial fails with
// "actively refused"), reproducing a dynamically discovered agent whose
// server.py is not running on port 5005.
func refusedControlAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// TestObserveControlDownUsesWebRTC: when the control port is down and MJPEG is
// absent, Observe falls back to a decoded VP8 frame and keeps a stable app
// identity so the gateway's recordableScreen/errNoAppShot check accepts it.
func TestObserveControlDownUsesWebRTC(t *testing.T) {
	d := &Device{
		control:    refusedControlAddr(t),
		token:      "secret",
		deviceName: "DESKTOP-8TPN5UM",
		shotFn: func(context.Context) (image.Image, error) {
			return image.NewRGBA(image.Rect(0, 0, 640, 360)), nil
		},
	}
	sc, err := d.Observe(context.Background(), driver.ObserveOptions{})
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if sc.Width != 640 || sc.Height != 360 {
		t.Errorf("size = %dx%d, want 640x360", sc.Width, sc.Height)
	}
	if sc.App.Name != "DESKTOP-8TPN5UM" {
		t.Errorf("app.Name = %q, want hostname fallback", sc.App.Name)
	}
}

func TestScreenshotWebRTCFallback(t *testing.T) {
	d := &Device{
		control: refusedControlAddr(t),
		token:   "secret",
		shotFn: func(context.Context) (image.Image, error) {
			return image.NewRGBA(image.Rect(0, 0, 1280, 720)), nil
		},
	}
	img, err := d.Screenshot(context.Background())
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 1280 || b.Dy() != 720 {
		t.Errorf("bounds = %v, want 1280x720", b)
	}
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.White)
	var b strings.Builder
	_ = jpeg.Encode(&b, img, nil)
	return []byte(b.String())
}

func TestInterfaces(t *testing.T) {
	var _ driver.Provider = NewProvider("")
	var _ driver.WinRemoteConnector = NewProvider("")
	var _ driver.Forgetter = NewProvider("")
	var _ driver.Device = (*Device)(nil)
	var _ driver.FrameShooter = (*Device)(nil)
}

// fakeLiveFrame stands in for an open WebRTC viewer without a signaling server.
type fakeLiveFrame struct {
	w, h   int
	img    image.Image
	err    error
	called bool
}

func (f *fakeLiveFrame) Snapshot(context.Context) (image.Image, error) {
	f.called = true
	return f.img, f.err
}
func (f *fakeLiveFrame) Size() (int, int) { return f.w, f.h }
func (f *fakeLiveFrame) Err() error       { return f.err }

func countCmd(cmds []string, needle string) int {
	n := 0
	for _, c := range cmds {
		if strings.Contains(c, needle) {
			n++
		}
	}
	return n
}

// TestObserveReusesLiveFrame: once the WebRTC mirror is open, Observe gets its
// dimensions from the viewer and takes no winapp screenshot at all.
func TestObserveReusesLiveFrame(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	d := &Device{
		control:   srv.ln.Addr().String(),
		token:     "secret",
		frameStub: &fakeLiveFrame{w: 1280, h: 720},
	}
	frameCalls := 0
	for i := 0; i < 3; i++ {
		sc, err := d.Observe(context.Background(), driver.ObserveOptions{
			Frame: func(context.Context) (image.Image, error) {
				frameCalls++
				return image.NewRGBA(image.Rect(0, 0, 1280, 720)), nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if sc.Width != 1280 || sc.Height != 720 || sc.App.Name != "Notepad" {
			t.Fatalf("Observe = %+v", sc)
		}
	}
	if frameCalls != 0 {
		t.Errorf("Frame called %d times, want 0", frameCalls)
	}
	if n := countCmd(srv.cmds, "screenshot"); n != 0 {
		t.Errorf("winapp screenshot called %d times, want 0: %v", n, srv.cmds)
	}
	if n := countCmd(srv.cmds, "list-windows --json"); n != 3 {
		t.Errorf("list-windows --json called %d times, want 3: %v", n, srv.cmds)
	}
}

// TestObserveUsesOptFrameWithoutLiveViewer: with no mirror open but a gateway
// live frame available, Observe uses the frame's size instead of a screenshot.
func TestObserveUsesOptFrameWithoutLiveViewer(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	d := &Device{control: srv.ln.Addr().String(), token: "secret"}
	sc, err := d.Observe(context.Background(), driver.ObserveOptions{
		Frame: func(context.Context) (image.Image, error) {
			return image.NewRGBA(image.Rect(0, 0, 1920, 1080)), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Width != 1920 || sc.Height != 1080 {
		t.Errorf("size = %dx%d, want 1920x1080", sc.Width, sc.Height)
	}
	if n := countCmd(srv.cmds, "screenshot"); n != 0 {
		t.Errorf("winapp screenshot called %d times, want 0: %v", n, srv.cmds)
	}
}

// TestScreenshotPrefersLiveFrame: a ready WebRTC frame answers Screenshot
// without any winapp command or get_file download.
func TestScreenshotPrefersLiveFrame(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	stub := &fakeLiveFrame{img: image.NewRGBA(image.Rect(0, 0, 1600, 900))}
	d := &Device{control: srv.ln.Addr().String(), token: "secret", frameStub: stub}
	for i := 0; i < 3; i++ {
		img, err := d.Screenshot(context.Background())
		if err != nil || img.Bounds().Dx() != 1600 || img.Bounds().Dy() != 900 {
			t.Fatalf("Screenshot = %v, %v", img, err)
		}
	}
	if countCmd(srv.cmds, "screenshot") != 0 || len(srv.cmds) != 0 {
		t.Errorf("unexpected commands: %v", srv.cmds)
	}
}

// TestScreenshotFromFrame: the gateway's frame path is used only while the
// WebRTC viewer is live; otherwise the driver takes its own screenshot.
func TestScreenshotFromFrame(t *testing.T) {
	want := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	frame := func(context.Context) (image.Image, error) { return want, nil }
	live := &Device{frameStub: &fakeLiveFrame{w: 1280, h: 720}}
	img, ok := live.ScreenshotFromFrame(context.Background(), frame)
	if !ok || img != want {
		t.Fatalf("ScreenshotFromFrame = %v, %v; want the live frame", img, ok)
	}
	down := &Device{}
	if img, ok := down.ScreenshotFromFrame(context.Background(), frame); ok || img != nil {
		t.Fatalf("ScreenshotFromFrame without viewer = %v, %v; want nil, false", img, ok)
	}
}

// TestDesktopHWNDCachedAndInvalidated: the Program Manager HWND is resolved
// once, and a stale cached HWND is refreshed on a failed screenshot.
func TestDesktopHWNDCachedAndInvalidated(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	srv.windowsPlain = `HWND 66210: "Program Manager" (window, 6400x2160) [Progman] (explorer, PID 16744)` + "\n"
	d := &Device{control: srv.ln.Addr().String(), token: "secret"}
	for i := 0; i < 3; i++ {
		hwnd, err := d.desktopHWND(context.Background())
		if err != nil || hwnd != "66210" {
			t.Fatalf("desktopHWND = %q, %v", hwnd, err)
		}
	}
	if n := countCmd(srv.cmds, "list-windows"); n != 1 {
		t.Errorf("list-windows called %d times, want 1: %v", n, srv.cmds)
	}
	srv.hwndFailures = 1
	if _, err := d.Screenshot(context.Background()); err != nil {
		t.Fatalf("Screenshot after stale HWND: %v", err)
	}
	if n := countCmd(srv.cmds, "screenshot -w 66210"); n != 1 {
		t.Errorf("stale HWND used %d times, want 1: %v", n, srv.cmds)
	}
	if n := countCmd(srv.cmds, "screenshot -w 66106"); n != 1 {
		t.Errorf("fresh HWND 66106 not used: %v", srv.cmds)
	}
}

// TestRunWinApp: a winapp ui command runs over the control connection with
// each arg as a token, quoting an arg with spaces; stdout, stderr, a
// non-zero exit code and a server timeout all come back as a result, while
// bad args, a wrong token and a server error return an error.
func TestRunWinApp(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	d := &Device{control: srv.ln.Addr().String(), token: "secret"}
	ctx := context.Background()

	srv.winappOut, srv.winappErr = "clicked\n", "a warning\n"
	res, err := d.RunWinApp(ctx, []string{"click", "Name", "-a", "Smart Connect"})
	if err != nil {
		t.Fatalf("RunWinApp: %v", err)
	}
	if res.Stdout != "clicked\n" || res.Stderr != "a warning\n" || res.ExitCode != 0 || res.TimedOut {
		t.Fatalf("result = %+v", res)
	}
	want := `winapp ui click Name -a "Smart Connect"`
	if got := srv.cmds[len(srv.cmds)-1]; got != want {
		t.Errorf("command = %q, want %q", got, want)
	}

	srv.winappOut, srv.winappErr, srv.winappExit = "", "no such window", 2
	res, err = d.RunWinApp(ctx, []string{"click", "Name", "-w", "123456"})
	if err != nil {
		t.Fatalf("non-zero exit should be a result: %v", err)
	}
	if res.ExitCode != 2 || res.Stdout != "" || res.Stderr != "no such window" || res.TimedOut {
		t.Fatalf("non-zero result = %+v", res)
	}

	srv.winappOut, srv.winappErr, srv.winappExit, srv.winappTimedOut = "partial", "", 0, true
	res, err = d.RunWinApp(ctx, []string{"wait-for", "Saved", "-a", "Smart Connect", "--timeout", "30000"})
	if err != nil {
		t.Fatalf("timeout should return the partial result: %v", err)
	}
	if !res.TimedOut || res.Stdout != "partial" {
		t.Fatalf("timeout result = %+v", res)
	}
	srv.winappTimedOut = false

	srv.winappFail = true
	if _, err := d.RunWinApp(ctx, []string{"status", "-a", "App"}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("server error = %v", err)
	}
	srv.winappFail = false

	sent := len(srv.cmds)
	for _, args := range [][]string{
		nil,
		{},
		{"--help"},
		{"ui", "list-windows"},
		{"bash", "-c", "whoami"},
		{"click", `"Name"`, "-a", "Smart Connect"},
		{"click", "100%", "-a", "Smart Connect"},
		{"click", "Name\nother", "-a", "Smart Connect"},
		{"send-keys", "enter", "-a", "App", "--allow-system-keys"},
		{"send-keys", "enter", "-a", "App", "--allow-system-keys=true"},
		{"click", strings.Repeat("a", 2000), "-a", "App"},
		{"click", strings.Repeat("a", 1000), strings.Repeat("b", 1000)},
	} {
		if _, err := d.RunWinApp(ctx, args); err == nil {
			t.Errorf("RunWinApp accepted %q", args)
		}
	}
	if len(srv.cmds) != sent {
		t.Errorf("invalid args reached the server: %q", srv.cmds[sent:])
	}

	wrong := &Device{control: srv.ln.Addr().String(), token: "wrong"}
	if _, err := wrong.RunWinApp(ctx, []string{"list-windows"}); err == nil || !strings.Contains(err.Error(), "Authentication failed") {
		t.Fatalf("wrong token: %v", err)
	}
}

// TestLaunchWithSpacedPath: phone_launch opens an app by its full path on
// a Windows PC; the path's spaces stay inside one quoted argument.
func TestLaunchWithSpacedPath(t *testing.T) {
	srv := newTCPServer(t, "secret", "WIN-BOX-1")
	d := &Device{control: srv.ln.Addr().String(), token: "secret"}
	app := `C:\Program Files\Lenovo\Ready For Assistant\SmartConnect.exe`
	if err := d.Launch(context.Background(), app); err != nil {
		t.Fatal(err)
	}
	want := `cmd /c start "" "` + app + `"`
	if got := srv.cmds[len(srv.cmds)-1]; got != want {
		t.Errorf("launch command = %q, want %q", got, want)
	}
}
