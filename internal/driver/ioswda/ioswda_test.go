package ioswda

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"

	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DIYgod/pinky/internal/driver"
)

// wdaServer is the smallest WebDriverAgent that Open needs: a status, a
// screen size, a session, and a screenshot.
type wdaServer struct {
	name string // device name returned at /wda/deviceInfo; empty means no name
}

func (s wdaServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.Method + " " + r.URL.Path {
	case "GET /wda/deviceInfo", "GET /wda/device/info":
		if s.name == "" {
			fmt.Fprint(w, `{"value":{}}`)
		} else {
			out, _ := json.Marshal(map[string]any{"value": map[string]any{"name": s.name}})
			fmt.Fprint(w, string(out))
		}
	case "GET /status":
		fmt.Fprint(w, `{"value":{"ready":true,"build":{"version":"16.17.6"},"os":{"version":"18.5"}},"sessionId":null}`)
	case "POST /session":
		fmt.Fprint(w, `{"value":{"sessionId":"s1","capabilities":{}},"sessionId":"s1"}`)
	case "GET /session/s1/wda/screen", "GET /wda/screen":
		fmt.Fprint(w, `{"value":{"scale":3,"screenSize":{"width":390,"height":844}}}`)
	case "GET /session/s1/screenshot", "GET /screenshot":
		img := image.NewRGBA(image.Rect(0, 0, 1170, 2532))
		img.Set(0, 0, color.White)
		var b bytes.Buffer
		png.Encode(&b, img)
		out, _ := json.Marshal(base64.StdEncoding.EncodeToString(b.Bytes()))
		fmt.Fprintf(w, `{"value":%s}`, out)
	default:
		w.WriteHeader(200)
		fmt.Fprint(w, `{"value":null}`)
	}
}

func newTestProvider(t *testing.T) (*Provider, string) {
	t.Helper()
	return NewProvider(filepath.Join(t.TempDir(), "ios-wda.json")), ""
}

func TestConnectAndList(t *testing.T) {
	srv := httptest.NewServer(wdaServer{})
	defer srv.Close()
	p, _ := newTestProvider(t)
	ctx := context.Background()

	info, err := p.ConnectWDA(ctx, srv.URL+"/", srv.URL+"/mjpeg")
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != srv.URL || info.Connection != "remote" || info.Backend != "wda" {
		t.Fatalf("ConnectWDA info = %+v", info)
	}
	infos, err := p.List(ctx)
	if err != nil || len(infos) != 1 || infos[0].ID != srv.URL {
		t.Fatalf("List = %+v, %v", infos, err)
	}
}

func TestOpen(t *testing.T) {
	srv := httptest.NewServer(wdaServer{})
	defer srv.Close()
	p, _ := newTestProvider(t)
	ctx := context.Background()
	if _, err := p.ConnectWDA(ctx, srv.URL, srv.URL+"/mjpeg"); err != nil {
		t.Fatal(err)
	}
	dev, err := p.Open(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	if got := dev.Info().Connection; got != "remote" {
		t.Fatalf("Connection = %q, want remote", got)
	}
}

func TestBadURLs(t *testing.T) {
	p, _ := newTestProvider(t)
	for _, tc := range [][2]string{
		{"ftp://host:8100", "http://host:9100"},
		{"http://host:8100", "not a url"},
		{"", "http://host:9100"},
	} {
		if _, err := p.ConnectWDA(context.Background(), tc[0], tc[1]); err == nil {
			t.Errorf("ConnectWDA(%q, %q) accepted bad URLs", tc[0], tc[1])
		}
	}
}

func TestForgetAndRestart(t *testing.T) {
	srv := httptest.NewServer(wdaServer{})
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "ios-wda.json")
	p := NewProvider(path)
	ctx := context.Background()
	info, err := p.ConnectWDA(ctx, srv.URL, srv.URL+"/mjpeg")
	if err != nil {
		t.Fatal(err)
	}
	p.Forget(info.ID)
	infos, _ := p.List(ctx)
	if len(infos) != 0 {
		t.Fatalf("after Forget: %+v", infos)
	}
	// A new provider reads the file; the removed device stays gone.
	p2 := NewProvider(path)
	infos, _ = p2.List(ctx)
	if len(infos) != 0 {
		t.Fatalf("after restart: %+v", infos)
	}
	p2.Remember(info.ID)
	if _, err := p2.ConnectWDA(ctx, srv.URL, srv.URL+"/mjpeg"); err != nil {
		t.Fatal(err)
	}
	if _, err := p2.Open(ctx, srv.URL); err != nil {
		t.Fatal(err)
	}
}

func TestForgetterInterface(t *testing.T) {
	var _ driver.Forgetter = NewProvider("")
	var _ driver.WDAConnector = NewProvider("")
	var _ driver.Provider = NewProvider("")
}

func TestPersistAcrossRestart(t *testing.T) {
	srv := httptest.NewServer(wdaServer{})
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "ios-wda.json")
	p := NewProvider(path)
	if _, err := p.ConnectWDA(context.Background(), srv.URL, srv.URL+"/mjpeg"); err != nil {
		t.Fatal(err)
	}
	// The file exists.
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	p2 := NewProvider(path)
	infos, _ := p2.List(context.Background())
	if len(infos) != 1 || !strings.HasPrefix(infos[0].ID, "http://") {
		t.Fatalf("restored = %+v", infos)
	}
}

// TestDeviceName: connecting asks WDA for the phone's name and shows it with
// host:port, so two phones with the same WDA name are still told apart.
func TestDeviceName(t *testing.T) {
	srv := httptest.NewServer(wdaServer{name: "iPhone 15"})
	defer srv.Close()
	host := hostPortOf(srv.URL)
	p, _ := newTestProvider(t)
	info, err := p.ConnectWDA(context.Background(), srv.URL, srv.URL+"/mjpeg")
	if err != nil {
		t.Fatal(err)
	}
	want := "iPhone 15 (" + host + ")"
	if info.Name != want {
		t.Fatalf("Name = %q, want %q", info.Name, want)
	}
	infos, _ := p.List(context.Background())
	if len(infos) != 1 || infos[0].Name != want {
		t.Fatalf("List = %+v, want name %q", infos, want)
	}
	// Re-adding from a fresh provider keeps the name from the file (offline).
	p2 := NewProvider(p.Path)
	infos, _ = p2.List(context.Background())
	if len(infos) != 1 || infos[0].Name != want {
		t.Fatalf("after restart = %+v", infos)
	}
}

// TestDeviceNameFallback: when WDA gives no name, fall back to host:port.
func TestDeviceNameFallback(t *testing.T) {
	srv := httptest.NewServer(wdaServer{})
	defer srv.Close()
	p, _ := newTestProvider(t)
	info, err := p.ConnectWDA(context.Background(), srv.URL, srv.URL+"/mjpeg")
	if err != nil {
		t.Fatal(err)
	}
	want := "iOS (WDA) (" + hostPortOf(srv.URL) + ")"
	if info.Name != want {
		t.Fatalf("Name = %q, want %q", info.Name, want)
	}
}

// TestDistinctNames: phones that WDA names the same still get distinct
// display names when they are on different hosts or different ports.
func TestDistinctNames(t *testing.T) {
	p := NewProvider("")
	base := []entry{
		{Base: "http://192.168.2.101:8100", Name: "iPhone"},
		{Base: "http://192.168.2.102:8100", Name: "iPhone"},
		{Base: "http://192.168.2.101:8101", Name: "iPhone"},
	}
	seen := map[string]bool{}
	for _, e := range base {
		name := p.info(e).Name
		if seen[name] {
			t.Errorf("duplicate display name %q for %s", name, e.Base)
		}
		seen[name] = true
	}
}

func TestWdaNameShapes(t *testing.T) {
	for _, tc := range []struct {
		body string
		want string
	}{
		{`{"value":{"name":"My iPhone"}}`, "My iPhone"},
		{`{"value":{"Name":"My iPhone"}}`, "My iPhone"},
		{`{"name":"My iPhone"}`, "My iPhone"},
		{`{"value":{}}`, ""},
		{`garbage`, ""},
	} {
		var m map[string]any
		_ = json.Unmarshal([]byte(tc.body), &m)
		if got := wdaName(m); got != tc.want {
			t.Errorf("wdaName(%s) = %q, want %q", tc.body, got, tc.want)
		}
	}
}
