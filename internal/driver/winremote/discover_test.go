package winremote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func fakeAgentsServer(t *testing.T, agents []map[string]string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agents/list" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(agents)
	}))
}

// TestListDiscoversAgents checks that Pinky lists every agent in the portal's
// registry with the "hostname (ip:5005)" name, keeps saved PCs' resolution, and
// can open a discovered PC without adding it by hand.
func TestListDiscoversAgents(t *testing.T) {
	srv := fakeAgentsServer(t, []map[string]string{
		{"agent_id": "a1", "session_id": "s1", "ip": "10.184.38.155", "device_name": "DESKTOP-8TPN5UM", "state": "connected"},
		{"agent_id": "a2", "session_id": "s2", "ip": "10.184.34.209", "device_name": "DESKTOP-EF0P439", "state": "created"},
	})
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "win-remote.json")
	p := NewProvider(path)
	if err := p.saveEntry(entry{
		Control: "10.184.38.155:5005", Token: "tok", Signal: srv.URL,
		DeviceName: "DESKTOP-8TPN5UM", Name: "DESKTOP-8TPN5UM (10.184.38.155:5005)",
		Resolution: "1600x900",
	}); err != nil {
		t.Fatal(err)
	}

	infos, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, in := range infos {
		names[in.ID] = in.Name
	}
	if len(infos) != 2 {
		t.Fatalf("List = %+v, want 2 devices", infos)
	}
	if names["10.184.38.155:5005"] != "DESKTOP-8TPN5UM (10.184.38.155:5005)" {
		t.Errorf("saved PC name = %q", names["10.184.38.155:5005"])
	}
	if names["10.184.34.209:5005"] != "DESKTOP-EF0P439 (10.184.34.209:5005)" {
		t.Errorf("discovered PC name = %q", names["10.184.34.209:5005"])
	}
	// Discovered PCs are not persisted.
	b, err := readFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved []entry
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 {
		t.Errorf("saved entries = %d, want 1 (discovered must not persist)", len(saved))
	}

	// Open works for a discovered PC and uses the signal URL.
	dev, err := p.Open(context.Background(), "10.184.34.209:5005")
	if err != nil {
		t.Fatalf("Open discovered: %v", err)
	}
	d := dev.(*Device)
	if d.deviceName != "DESKTOP-EF0P439" || d.signal != srv.URL || d.signalToken != "tok" {
		t.Errorf("discovered device = %+v", d)
	}
	// Saved PC keeps its resolution.
	sd, err := p.Open(context.Background(), "10.184.38.155:5005")
	if err != nil {
		t.Fatal(err)
	}
	if sd.(*Device).resolution != "1600x900" {
		t.Errorf("saved resolution = %q, want 1600x900", sd.(*Device).resolution)
	}
}

func TestListAgentsUnreachableFallsBackToSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "win-remote.json")
	p := NewProvider(path)
	if err := p.saveEntry(entry{
		Control: "10.184.38.155:5005", Token: "tok", Signal: "http://127.0.0.1:1",
		DeviceName: "DESKTOP-8TPN5UM", Name: "DESKTOP-8TPN5UM (10.184.38.155:5005)",
	}); err != nil {
		t.Fatal(err)
	}
	infos, err := p.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 || infos[0].Name != "DESKTOP-8TPN5UM (10.184.38.155:5005)" {
		t.Fatalf("List = %+v", infos)
	}
}

func readFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func (p *Provider) saveEntry(e entry) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.load()
	p.list = append(p.list, e)
	return p.save()
}
