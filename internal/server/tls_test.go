package server

import (
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kimb-technologies.eu/radio-api/internal/config"
)

func TestSelfSignedCertificate(t *testing.T) {
	cert, err := selfSigned(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	leaf := cert.Leaf
	if leaf == nil {
		t.Fatal("no parsed leaf certificate")
	}
	if _, ok := leaf.PublicKey.(*rsa.PublicKey); !ok {
		t.Errorf("public key is %T, want RSA", leaf.PublicKey)
	}
	if bits := leaf.PublicKey.(*rsa.PublicKey).N.BitLen(); bits != 2048 {
		t.Errorf("key has %d bits, want 2048", bits)
	}
	if !contains(leaf.DNSNames, "localhost") {
		t.Errorf("DNSNames = %v, want localhost", leaf.DNSNames)
	}
	if !hasIP(leaf.IPAddresses, "127.0.0.1") || !hasIP(leaf.IPAddresses, "::1") {
		t.Errorf("IPAddresses = %v, want 127.0.0.1 and ::1", leaf.IPAddresses)
	}
	if err := leaf.VerifyHostname("localhost"); err != nil {
		t.Errorf("certificate does not match localhost: %v", err)
	}

	again, err := selfSigned(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if again.Leaf.SerialNumber.Cmp(leaf.SerialNumber) == 0 {
		t.Error("two generated certificates have the same serial number")
	}
}

func TestTLSConfigSelfSignedWritesNoFiles(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	cfg, err := TLSConfig(config.SelfSigned, config.SelfSigned)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MinVersion != tls.VersionTLS12 || len(cfg.Certificates) != 1 {
		t.Errorf("config = %+v, want TLS 1.2 minimum with one certificate", cfg)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Errorf("self-signed mode wrote files: %v, %v", entries, err)
	}
}

func TestTLSConfigFromFiles(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := writePair(t, dir)

	cfg, err := TLSConfig(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Certificates) != 1 {
		t.Fatalf("certificates = %d, want 1", len(cfg.Certificates))
	}

	if _, err := TLSConfig(filepath.Join(dir, "missing.pem"), keyFile); err == nil {
		t.Error("missing certificate file accepted")
	}
	if _, err := TLSConfig(certFile, config.SelfSigned); err == nil {
		t.Error("file certificate with self key accepted")
	}
}

func TestHTTPSListenerServesRequests(t *testing.T) {
	cfg, err := TLSConfig(config.SelfSigned, config.SelfSigned)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{TLSConfig: cfg, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			http.Error(w, "not TLS", http.StatusBadRequest)
			return
		}
		io.WriteString(w, "secure")
	})}
	go srv.ServeTLS(ln, "", "")
	defer srv.Close()

	// Radios do not check certificates, so the client does not either.
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err := client.Get("https://" + ln.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || string(body) != "secure" {
		t.Errorf("GET over HTTPS = %d %q, want 200 secure", resp.StatusCode, body)
	}
	if resp.TLS == nil || len(resp.TLS.PeerCertificates) == 0 {
		t.Fatal("no peer certificate")
	}
	if resp.TLS.PeerCertificates[0].Issuer.CommonName != "radio-api.local" {
		t.Errorf("issuer = %q, want radio-api.local", resp.TLS.PeerCertificates[0].Issuer.CommonName)
	}
}

// writePair writes a self-signed certificate and its key as PEM files into dir.
func writePair(t *testing.T, dir string) (certFile, keyFile string) {
	t.Helper()
	cert, err := selfSigned(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	if err := os.WriteFile(certFile, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func hasIP(list []net.IP, want string) bool {
	for _, ip := range list {
		if ip.Equal(net.ParseIP(want)) {
			return true
		}
	}
	return false
}
