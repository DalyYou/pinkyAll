// Package ioswda lists iOS devices reached through a WebDriverAgent HTTP
// server on another machine. A phone plugged into a Windows box, for
// instance, can have WDA's port forwarded to 8100 and its MJPEG screen to
// 9100; Pinky then drives it with plain HTTP and no tunnel, usbmuxd or
// signing on this computer.
package ioswda

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/DIYgod/pinky/internal/driver"
	"github.com/DIYgod/pinky/internal/driver/ios"
)

// entry is one remote WDA device the person added.
type entry struct {
	Base  string `json:"base"`
	MJPEG string `json:"mjpeg"`
	Name  string `json:"name,omitempty"`
}

// Provider lists the iOS devices reached by WDA URLs. It stores them in a
// JSON file next to Pinky's other data, so it finds them again on restart.
type Provider struct {
	Path string // the JSON file; empty means do not persist (tests)

	log *slog.Logger

	mu     sync.Mutex
	list   []entry
	forgot map[string]bool
}

// NewProvider returns a provider that keeps its devices in path.
func NewProvider(path string) *Provider {
	return &Provider{Path: path, forgot: map[string]bool{}}
}

// SetLogger sets where the provider writes problems reading or saving its
// file. nil writes nowhere.
func (p *Provider) SetLogger(log *slog.Logger) { p.log = log }

// Platform implements driver.Provider.
func (p *Provider) Platform() driver.Platform { return driver.IOS }

// load reads the JSON file once. The caller holds p.mu.
func (p *Provider) load() {
	if p.Path == "" || p.list != nil {
		return
	}
	b, err := os.ReadFile(p.Path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) && p.log != nil {
			p.log.Warn("ios wda: reading the devices", "err", err)
		}
		p.list = []entry{}
		return
	}
	var list []entry
	if err := json.Unmarshal(b, &list); err != nil {
		if p.log != nil {
			p.log.Warn("ios wda: the devices file is broken", "err", err)
		}
		p.list = []entry{}
		return
	}
	p.list = list
}

// save writes the JSON file through a temporary file and a rename, so a
// reader sees all of the old or all of the new list. The caller holds p.mu.
func (p *Provider) save() error {
	if p.Path == "" {
		return nil
	}
	b, err := json.MarshalIndent(p.list, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(p.Path), 0o700); err != nil {
		return err
	}
	tmp := p.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.Path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (p *Provider) info(e entry) driver.Info {
	// host:port tells two WDA phones apart even when WDA names them both
	// "iPhone" and they share the WDA port on different machines.
	host := hostPortOf(e.Base)
	name := e.Name
	if name != "" {
		name = fmt.Sprintf("%s (%s)", name, host)
	} else {
		name = fmt.Sprintf("iOS (WDA) (%s)", host)
	}
	return driver.Info{
		ID:         e.Base,
		Platform:   driver.IOS,
		Name:       name,
		Backend:    "wda",
		Connection: "remote",
		State:      driver.StateOnline,
		Detail:     e.MJPEG,
	}
}

// List implements driver.Provider.
func (p *Provider) List(ctx context.Context) ([]driver.Info, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.load()
	out := make([]driver.Info, 0, len(p.list))
	for _, e := range p.list {
		if p.forgot[e.Base] {
			continue
		}
		out = append(out, p.info(e))
	}
	return out, nil
}

// Open implements driver.Provider. It opens the device the person added by
// its WDA base URL, through the URL client in the iOS driver.
func (p *Provider) Open(ctx context.Context, id string) (driver.Device, error) {
	p.mu.Lock()
	p.load()
	var found *entry
	for i := range p.list {
		if p.list[i].Base == id && !p.forgot[id] {
			found = &p.list[i]
			break
		}
	}
	p.mu.Unlock()
	if found == nil {
		return nil, fmt.Errorf("%s is not a WDA device Pinky knows: %w", id, driver.ErrNotFound)
	}
	return ios.OpenWDAURLInfo(ctx, p.info(*found), found.Base, found.MJPEG)
}

// ConnectWDA implements driver.WDAConnector. It checks the two URLs and adds
// the device, replacing an entry with the same base URL. It returns the
// device once it is listed; the gateway opens it on its next discovery.
func (p *Provider) ConnectWDA(ctx context.Context, base, mjpeg string) (driver.Info, error) {
	e, err := checkURLs(base, mjpeg)
	if err != nil {
		return driver.Info{}, err
	}
	// Ask WDA once for the phone's name and keep it with the entry, so the
	// name still shows when the phone is offline. A failure here only costs
	// the display name: adding the phone goes ahead either way.
	e.Name = deviceName(ctx, e.Base)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.load()
	for i := range p.list {
		if p.list[i].Base == e.Base {
			p.list[i] = e
			if err := p.save(); err != nil {
				return driver.Info{}, err
			}
			delete(p.forgot, e.Base)
			return p.info(e), nil
		}
	}
	p.list = append(p.list, e)
	if err := p.save(); err != nil {
		return driver.Info{}, err
	}
	delete(p.forgot, e.Base)
	return p.info(e), nil
}

// checkURLs trims and validates the WDA base and MJPEG URLs. The base is
// written without a trailing slash, so the device's ID is stable however
// the person typed it.
func checkURLs(base, mjpeg string) (entry, error) {
	base = strings.TrimSpace(base)
	mjpeg = strings.TrimSpace(mjpeg)
	if _, err := parseURL(base); err != nil {
		return entry{}, fmt.Errorf("WDA URL: %w", err)
	}
	m, err := parseURL(mjpeg)
	if err != nil {
		return entry{}, fmt.Errorf("MJPEG URL: %w", err)
	}
	base = strings.TrimRight(base, "/")
	return entry{Base: base, MJPEG: m.String()}, nil
}

func parseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("expected an http or https URL, got %q", raw)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("no host in %q", raw)
	}
	return u, nil
}

// Forget implements driver.Forgetter. It drops the device from the list and
// the file, so removing it does not bring it back at the next start.
func (p *Provider) Forget(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.load()
	p.forgot[id] = true
	kept := p.list[:0]
	for _, e := range p.list {
		if e.Base != id {
			kept = append(kept, e)
		}
	}
	p.list = kept
	if err := p.save(); err != nil && p.log != nil {
		p.log.Warn("ios wda: saving after a removal", "err", err)
	}
}

// Remember implements driver.Forgetter.
func (p *Provider) Remember(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.forgot, id)
}

// Disconnect implements driver.Forgetter. A remote WDA device has no
// network connection of Pinky's to drop, so there is nothing to do.
func (p *Provider) Disconnect(ctx context.Context, id string) error { return nil }

// hostPortOf returns the "host:port" of a WDA base URL, e.g.
// "192.168.2.101:8100", keeping the host so phones on different machines with
// the same WDA port still have distinct names.
func hostPortOf(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	return u.Host
}

// deviceName asks WDA once for the phone's name. Different WDA builds expose
// it at /wda/deviceInfo or /wda/device/info, with the name under "value" or
// at the top level. It returns "" if neither gives a name, so adding the
// phone still succeeds and falls back to a port-based display name.
func deviceName(ctx context.Context, base string) string {
	client := &http.Client{Timeout: 5 * time.Second}
	for _, path := range []string{"/wda/deviceInfo", "/wda/device/info"} {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(c, http.MethodGet, strings.TrimRight(base, "/")+path, nil)
		if err != nil {
			cancel()
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		cancel()
		if err != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		var top map[string]any
		if json.Unmarshal(body, &top) != nil {
			continue
		}
		if name := wdaName(top); name != "" {
			return name
		}
	}
	return ""
}

// wdaName pulls the device's name out of a WDA device-info reply, looking in
// "value" first and then at the top level, for "name" or "Name".
func wdaName(obj map[string]any) string {
	for _, key := range []string{"value", ""} {
		m := obj
		if key != "" {
			v, ok := obj[key].(map[string]any)
			if !ok {
				continue
			}
			m = v
		}
		for _, field := range []string{"name", "Name"} {
			if s, ok := m[field].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}
