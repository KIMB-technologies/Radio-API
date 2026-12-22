package server

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"os"
	"time"

	"kimb-technologies.eu/radio-api/internal/config"
)

// selfSignedValidity is the lifetime of a generated certificate. It is only kept in memory and replaced on each
// start, so the long lifetime does not matter.
const selfSignedValidity = 10 * 365 * 24 * time.Hour

// TLSConfig returns the TLS settings of the HTTPS listener. If certFile and keyFile are both config.SelfSigned, it
// generates a certificate in memory; it is never written to disk and changes on each start. Otherwise both are
// read as PEM files, which must exist now, so a wrong path fails at startup and not when serving.
func TLSConfig(certFile, keyFile string) (*tls.Config, error) {
	var cert tls.Certificate
	var err error
	switch {
	case certFile == config.SelfSigned && keyFile == config.SelfSigned:
		cert, err = selfSigned(time.Now())
	case certFile == config.SelfSigned || keyFile == config.SelfSigned:
		err = fmt.Errorf("CERT_FILE and KEY_FILE must both be %q, or both be files", config.SelfSigned)
	default:
		cert, err = tls.LoadX509KeyPair(certFile, keyFile)
	}
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}, nil
}

// selfSigned creates an RSA 2048 certificate for the local names of this machine, valid from one hour before now.
// The key is RSA because the radios' TLS stacks are older and support RSA certificates most widely.
func selfSigned(now time.Time) (tls.Certificate, error) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generate key: %w", err)
	}
	// A positive 128-bit serial number; the +1 keeps it away from zero.
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("generate serial: %w", err)
	}
	dnsNames := []string{"localhost", "*.wifiradiofrontier.com", "*.internetradiofrontier.com"}
	if host, err := os.Hostname(); err == nil && host != "" {
		dnsNames = append(dnsNames, host)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial.Add(serial, big.NewInt(1)),
		Subject:               pkix.Name{CommonName: "radio-api.local"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(selfSignedValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              dnsNames,
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("create certificate: %w", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("parse certificate: %w", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, nil
}
