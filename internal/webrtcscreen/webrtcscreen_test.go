package webrtcscreen

import (
	"encoding/json"
	"testing"
)

func TestSignalMessageDecode(t *testing.T) {
	raw := `{"type":"answer","sdp":{"type":"answer","sdp":"v=0..."}}`
	var m signalMessage
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	if m.Type != "answer" || m.SDP == nil || m.SDP.Type != "answer" || m.SDP.SDP != "v=0..." {
		t.Fatalf("answer = %+v", m)
	}

	raw = `{"type":"ice","candidate":{"candidate":"candidate:1 1 udp 1 10.0.0.1 5000 typ host","sdpMid":"0","sdpMLineIndex":0}}`
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	if m.Candidate == nil || m.Candidate.SDPMid != "0" || m.Candidate.SDPMLineIndex == nil || *m.Candidate.SDPMLineIndex != 0 {
		t.Fatalf("ice = %+v", m.Candidate)
	}
}

func TestFindSessionSelectsDevice(t *testing.T) {
	srv := newFakeSignalServer(t, []agentItem{
		{AgentID: "a1", SessionID: "s-1", DeviceName: "PC-A", State: "online"},
		{AgentID: "a2", SessionID: "s-2", DeviceName: "WIN-BOX", State: "online"},
	})
	c := newSignalClient(srv.URL, "secret", "viewer-1")
	got, err := c.findSession(t.Context(), "WIN-BOX")
	if err != nil || got != "s-2" {
		t.Fatalf("findSession = %q, %v", got, err)
	}
	got, err = c.findSession(t.Context(), "")
	if err != nil || got != "s-1" {
		t.Fatalf("findSession(empty) = %q, %v", got, err)
	}
	if _, err := c.findSession(t.Context(), "MISSING"); err == nil {
		t.Fatal("expected error for unknown device")
	}
}

func TestAgents(t *testing.T) {
	srv := newFakeSignalServer(t, []agentItem{
		{AgentID: "a1", SessionID: "s-1", IP: "10.184.38.155", DeviceName: "DESKTOP-8TPN5UM", State: "connected"},
		{AgentID: "a2", SessionID: "s-2", IP: "10.184.34.209", DeviceName: "DESKTOP-EF0P439", State: "created"},
	})
	got, err := Agents(t.Context(), srv.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].DeviceName != "DESKTOP-8TPN5UM" || got[0].IP != "10.184.38.155" ||
		got[1].DeviceName != "DESKTOP-EF0P439" {
		t.Fatalf("Agents = %+v", got)
	}
}
