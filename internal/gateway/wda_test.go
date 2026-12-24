package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/DIYgod/pinky/internal/demo"
	"github.com/DIYgod/pinky/internal/driver"
)

// wdaProvider adds an iOS device by its WDA URLs and lists it.
type wdaProvider struct {
	*demo.Provider
	listed []driver.Info
}

func (p *wdaProvider) List(context.Context) ([]driver.Info, error) {
	return append([]driver.Info(nil), p.listed...), nil
}

func (p *wdaProvider) ConnectWDA(_ context.Context, base, mjpeg string) (driver.Info, error) {
	info := driver.Info{ID: base, Platform: driver.IOS, Name: "iPhone (WDA)", Backend: "wda",
		Connection: "remote", State: driver.StateOffline, Detail: mjpeg}
	p.listed = append(p.listed, info)
	return info, nil
}

// TestConnectWDA: the gateway forwards a WDA connection to the provider and
// the added phone shows up in Devices at once.
func TestConnectWDA(t *testing.T) {
	p := &wdaProvider{Provider: demo.NewProvider(driver.IOS)}
	g, err := New(Options{Providers: []driver.Provider{p}, DataDir: t.TempDir(), NoScreenshots: true, DiscoverEvery: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	ctx := context.Background()
	info, err := g.ConnectWDA(ctx, "http://192.168.2.101:8100", "http://192.168.2.101:9100")
	if err != nil || info.ID != "http://192.168.2.101:8100" || info.Connection != "remote" {
		t.Fatalf("ConnectWDA = %+v, %v", info, err)
	}
	found := false
	for _, d := range g.Devices() {
		if d.Info.ID == "http://192.168.2.101:8100" {
			found = true
		}
	}
	if !found {
		t.Errorf("the phone is not in Devices: %+v", g.Devices())
	}
}
