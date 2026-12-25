package webmirror

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Files in the config dir holding the LAN HTTPS certificate and its private
// key, kept across restarts so devices trust it once (decision 2B).
const (
	lanCertFile    = "webmirror-lan-cert.pem"
	lanKeyFile     = "webmirror-lan-key.pem"
	lanCertLife    = 365 * 24 * time.Hour
	lanRenewBefore = 30 * 24 * time.Hour
	// DefaultLANPort is the port of the separate HTTPS listener for same-LAN
	// access, next to Addr's 7466.
	DefaultLANPort = "7467"
)

// lanIPs returns this computer's private IPv4 addresses, in a stable order,
// for the LAN certificate's SAN and the LAN listener's host check.
func lanIPs() []net.IP {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []net.IP
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		if ip4 := ip.To4(); ip4 != nil && !ip4.IsLoopback() && isPrivateIPv4(ip4) {
			out = append(out, ip4)
		}
	}
	slices.SortFunc(out, func(a, b net.IP) int { return strings.Compare(a.String(), b.String()) })
	return slices.CompactFunc(out, func(a, b net.IP) bool { return a.Equal(b) })
}

func isPrivateIPv4(ip net.IP) bool {
	return ip[0] == 10 ||
		(ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31) ||
		(ip[0] == 192 && ip[1] == 168)
}

// makeCert returns a self-signed ECDSA P-256 certificate for ips, plus its
// PEM and SHA-256 fingerprint (colon-separated hex for the person to check).
func makeCert(ips []net.IP) (*tls.Certificate, []byte, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, nil, "", err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Pinky Web Mirror", Organization: []string{"Pinky"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(lanCertLife),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
	}
	seen := map[string]bool{}
	for _, ip := range append([]net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}, ips...) {
		if ip == nil || seen[ip.String()] {
			continue
		}
		seen[ip.String()] = true
		if v4 := ip.To4(); v4 != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, v4)
		} else {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return nil, nil, "", err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, "", err
	}
	cert := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return cert, pemBytes, certFingerprint(der), nil
}

// loadCert loads the persistent LAN certificate from dir, or makes and saves
// one when none fits: missing, near expiry, or without all current ips (a
// DHCP address change). With an empty dir it keeps the certificate in memory.
func loadCert(dir string, ips []net.IP) (*tls.Certificate, []byte, string, error) {
	if dir != "" {
		certPEM, err1 := os.ReadFile(filepath.Join(dir, lanCertFile))
		keyPEM, err2 := os.ReadFile(filepath.Join(dir, lanKeyFile))
		if err1 == nil && err2 == nil {
			cert, err := tls.X509KeyPair(certPEM, keyPEM)
			if err == nil {
				leaf, err := x509.ParseCertificate(cert.Certificate[0])
				if err == nil && time.Now().Add(lanRenewBefore).Before(leaf.NotAfter) && certCoversIPs(leaf, ips) {
					return &cert, certPEM, certFingerprint(leaf.Raw), nil
				}
			}
		}
	}
	cert, pemBytes, fp, err := makeCert(ips)
	if err != nil {
		return nil, nil, "", err
	}
	if dir != "" {
		keyDER, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
		if err != nil {
			return nil, nil, "", err
		}
		keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, "", err
		}
		if err := os.WriteFile(filepath.Join(dir, lanKeyFile), keyPEM, 0o600); err != nil {
			return nil, nil, "", err
		}
		if err := os.WriteFile(filepath.Join(dir, lanCertFile), pemBytes, 0o600); err != nil {
			return nil, nil, "", err
		}
	}
	return cert, pemBytes, fp, nil
}

func certCoversIPs(leaf *x509.Certificate, ips []net.IP) bool {
	for _, ip := range append([]net.IP{net.IPv4(127, 0, 0, 1)}, ips...) {
		found := false
		for _, own := range leaf.IPAddresses {
			if own.Equal(ip) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func certFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	h := strings.ToUpper(hex.EncodeToString(sum[:]))
	parts := make([]string, 0, len(h)/2)
	for i := 0; i < len(h); i += 2 {
		parts = append(parts, h[i:i+2])
	}
	return strings.Join(parts, ":")
}
