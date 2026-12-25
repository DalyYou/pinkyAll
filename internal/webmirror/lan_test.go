package webmirror

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"github.com/DIYgod/pinky/internal/driver"
)

func TestIsPrivateIPv4(t *testing.T) {
	for _, ip := range []string{"10.0.0.5", "172.16.0.1", "172.31.255.254", "192.168.1.20"} {
		if !isPrivateIPv4(net.ParseIP(ip).To4()) {
			t.Fatalf("%s should be private", ip)
		}
	}
	for _, ip := range []string{"127.0.0.1", "8.8.8.8", "172.15.0.1", "172.32.0.1", "192.169.0.1"} {
		if isPrivateIPv4(net.ParseIP(ip).To4()) {
			t.Fatalf("%s should not be private", ip)
		}
	}
}

func TestMakeCert(t *testing.T) {
	ips := []net.IP{net.ParseIP("192.168.1.20"), net.ParseIP("10.0.0.5")}
	cert, pemBytes, fp, err := makeCert(ips)
	if err != nil {
		t.Fatal(err)
	}
	leaf := cert.Leaf
	if leaf == nil {
		t.Fatal("no leaf")
	}
	if leaf.Subject.CommonName != "Pinky Web Mirror" {
		t.Fatalf("common name %q", leaf.Subject.CommonName)
	}
	if leaf.IsCA {
		t.Fatal("should not be a CA")
	}
	for _, want := range []string{"192.168.1.20", "10.0.0.5", "127.0.0.1", "::1"} {
		found := false
		for _, ip := range leaf.IPAddresses {
			if ip.String() == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("SAN missing %s: %v", want, leaf.IPAddresses)
		}
	}
	if len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != "localhost" {
		t.Fatalf("DNSNames %v", leaf.DNSNames)
	}
	if !strings.HasPrefix(string(pemBytes), "-----BEGIN CERTIFICATE-----") {
		t.Fatalf("not PEM: %q", pemBytes)
	}
	if len(strings.Split(fp, ":")) != 32 {
		t.Fatalf("fingerprint %q should be 32 hex bytes", fp)
	}
	// Parse the PEM back and check the fingerprint matches.
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		t.Fatal("PEM did not decode")
	}
	if got := certFingerprint(block.Bytes); got != fp {
		t.Fatalf("fingerprint %q, want %q", got, fp)
	}
}

func TestLoadCertPersistsAndRenews(t *testing.T) {
	dir := t.TempDir()
	ips := []net.IP{net.ParseIP("192.168.1.20")}
	_, pem1, fp1, err := loadCert(dir, ips)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, lanCertFile)); err != nil {
		t.Fatal("certificate not saved:", err)
	}
	keyInfo, err := os.Stat(filepath.Join(dir, lanKeyFile))
	if err != nil {
		t.Fatal("key not saved:", err)
	}
	if runtime.GOOS != "windows" && keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %o, want 600", keyInfo.Mode().Perm())
	}
	// A restart with the same address reuses the certificate.
	_, pem2, fp2, err := loadCert(dir, ips)
	if err != nil {
		t.Fatal(err)
	}
	if fp2 != fp1 || string(pem2) != string(pem1) {
		t.Fatal("restart did not reuse the persistent certificate")
	}
	// A DHCP address change makes a new certificate covering the new IP.
	newIPs := []net.IP{net.ParseIP("192.168.1.20"), net.ParseIP("10.0.0.9")}
	_, _, fp3, err := loadCert(dir, newIPs)
	if err != nil {
		t.Fatal(err)
	}
	if fp3 == fp1 {
		t.Fatal("did not renew for a new LAN address")
	}
	cert4, _, fp4, err := loadCert(dir, newIPs)
	if err != nil {
		t.Fatal(err)
	}
	if fp4 != fp3 {
		t.Fatal("did not reuse the renewed certificate")
	}
	if !certCoversIPs(cert4.Leaf, newIPs) {
		t.Fatal("renewed certificate does not cover the new IP")
	}
	// An empty directory keeps it in memory only.
	_, _, _, err = loadCert("", ips)
	if err != nil {
		t.Fatal(err)
	}
}

func TestLanOwnHostAndProxied(t *testing.T) {
	ips := []net.IP{net.ParseIP("192.168.1.20")}
	s := New(Options{Source: fakeSource{st: &fakeStream{}}})
	handler := s.lanHandler(ips)
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"192.168.1.20:7467", true},
		{"192.168.1.20", true},
		{"127.0.0.1:7467", true},
		{"localhost:7467", true},
		{"192.168.1.21:7467", false},
		{"evil.example:7467", false},
	} {
		req := httptest.NewRequest("GET", "https://"+tc.host+"/", nil)
		if got := s.lanOwnHost(req, ips); got != tc.want {
			t.Fatalf("lanOwnHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
	// A LAN request marked by the LAN handler is local, not through
	// Tailscale; the same host on the main handler is treated as proxied.
	req := httptest.NewRequest("GET", "https://192.168.1.20:7467/", nil)
	if !Proxied(req) {
		t.Fatal("LAN host on the main handler should count as proxied")
	}
	req = req.WithContext(context.WithValue(req.Context(), contextKey{}, true))
	if Proxied(req) {
		t.Fatal("marked LAN request counted as proxied")
	}
	_ = handler
}

func TestLANHandlerServesPageCertAndWebSocket(t *testing.T) {
	ips := []net.IP{net.ParseIP("192.168.1.20")}
	st := &fakeStream{ch: make(chan driver.Packet, 8), keys: make(chan struct{}, 8)}
	s := New(Options{Source: fakeSource{st: st}, Addr: "127.0.0.1:0", LANPort: "0", LANConfigDir: t.TempDir()})
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.SetLAN(true); err != nil {
		t.Fatal(err)
	}
	cert := s.lanCert
	// Use a real TLS server on an ephemeral port with our certificate and
	// the LAN handler, so we test the HTTPS path without binding 7467.
	hs := httptest.NewUnstartedServer(s.lanHandler(ips))
	hs.TLS = &tls.Config{Certificates: []tls.Certificate{*cert}, MinVersion: tls.VersionTLS12}
	hs.StartTLS()
	defer hs.Close()

	pool := x509.NewCertPool()
	pool.AddCert(cert.Leaf)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}

	// The page is served at the LAN host name.
	req, _ := http.NewRequest("GET", hs.URL+"/", nil)
	req.Host = "192.168.1.20:7467"
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "window.isSecureContext") {
		t.Fatalf("page: status %d, body %q", resp.StatusCode, body)
	}

	// A rebound host is refused.
	req, _ = http.NewRequest("GET", hs.URL+"/", nil)
	req.Host = "evil.example:7467"
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("rebound host: status %d, want 403", resp.StatusCode)
	}

	// The certificate is downloadable on the loopback listener only, and
	// approvals are not mounted on the LAN listener.
	certResp, err := client.Get("http://" + s.ln.Addr().String() + "/cert.pem")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(certResp.Body)
	certResp.Body.Close()
	if certResp.StatusCode != http.StatusOK || !strings.Contains(string(body), "BEGIN CERTIFICATE") {
		t.Fatalf("cert.pem: status %d", certResp.StatusCode)
	}
	resp, err = client.Get(hs.URL + "/cert.pem")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cert.pem on LAN: status %d, want 404", resp.StatusCode)
	}
	resp, err = client.Get(hs.URL + ApprovalsPath)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("approvals on LAN: status %d, want 404", resp.StatusCode)
	}

	// A control-token WebSocket works through LAN (decision 1B).
	s.SetControl(true)
	defer s.SetControl(false)
	if ctl := s.ControlToken(); ctl == "" {
		t.Fatal("no control token")
	}
	wsURL := "wss" + strings.TrimPrefix(hs.URL, "https") + WebSocketPath
	cfg, err := websocket.NewConfig(wsURL, hs.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.TlsConfig = &tls.Config{RootCAs: pool}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetDeadline(time.Now().Add(5 * time.Second))
	websocket.JSON.Send(ws, hello{Token: s.ControlToken()})
	if m := receive(t, ws); m.Type != "devices" || !m.Control {
		t.Fatalf("got %+v, want the device list with control", m)
	}
}

func TestSetLANLifecycle(t *testing.T) {
	ips := []net.IP{net.ParseIP("192.168.1.20")}
	s := New(Options{Source: fakeSource{st: &fakeStream{}}, Addr: "127.0.0.1:0", LANPort: "0", LANIPs: func() []net.IP { return ips }, LANConfigDir: t.TempDir()})
	// LAN requires the mirror to be on.
	if err := s.SetLAN(true); err == nil {
		t.Fatal("SetLAN before Set should fail")
	}
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SetLAN(true); err != nil {
		t.Fatal(err)
	}
	if s.LANURL() == "" || len(s.CertPEM()) == 0 || s.CertFingerprint() == "" {
		t.Fatalf("LAN state incomplete: url=%q cert=%d fp=%q", s.LANURL(), len(s.CertPEM()), s.CertFingerprint())
	}
	if !strings.HasPrefix(s.LANURL(), "https://192.168.1.20:") {
		t.Fatalf("LANURL %q", s.LANURL())
	}
	// Turning the mirror off stops LAN too.
	if err := s.Set(false); err != nil {
		t.Fatal(err)
	}
	if s.LANURL() != "" || s.CertPEM() != nil {
		t.Fatal("LAN state not cleared when mirror turned off")
	}
	// The certificate persists for the next start.
	if _, err := os.Stat(filepath.Join(s.opt.LANConfigDir, lanCertFile)); err != nil {
		t.Fatal("certificate did not persist:", err)
	}
}
