package plugins

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/asrinfopro/vigil/internal/activechecks"
)

func generateTestCert(t *testing.T, notBefore, notAfter time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName:   "localhost",
			Organization: []string{"Test Org"},
		},
		Issuer: pkix.Name{
			CommonName:   "Test CA",
			Organization: []string{"Test Org"},
		},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("failed to create certificate: %v", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyDER, _ := x509.MarshalECPrivateKey(key)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("failed to parse key pair: %v", err)
	}
	return tlsCert
}

func startTLSServer(t *testing.T, cert tls.Certificate) net.Listener {
	t.Helper()
	tlsConf := &tls.Config{
		Certificates: []tls.Certificate{cert},
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", tlsConf)
	if err != nil {
		t.Fatalf("failed to start TLS listener: %v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			// Complete the TLS handshake and keep connection open briefly
			go func(c net.Conn) {
				defer c.Close()
				// Read triggers the TLS handshake to complete on the server side
				buf := make([]byte, 1)
				c.SetReadDeadline(time.Now().Add(5 * time.Second))
				c.Read(buf)
			}(conn)
		}
	}()
	return ln
}

func TestTLSPlugin_Type(t *testing.T) {
	p := NewTLSPlugin()
	if p.Type() != "tls" {
		t.Fatalf("expected 'tls', got %q", p.Type())
	}
}

func TestTLSPlugin_ValidCert(t *testing.T) {
	cert := generateTestCert(t, time.Now().Add(-1*time.Hour), time.Now().Add(365*24*time.Hour))
	ln := startTLSServer(t, cert)
	defer ln.Close()

	p := NewTLSPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"warning_days":30,"critical_days":7,"check_chain":false}`
	result, err := p.Execute(ctx, ln.Addr().String(), json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusUp {
		t.Fatalf("expected StatusUp, got %v: %s", result.Status, result.Message)
	}
	if result.Details["Connected"] != true {
		t.Fatal("expected Connected to be true")
	}
}

func TestTLSPlugin_ExpiringSoon(t *testing.T) {
	// Cert expires in 15 days (between critical 7 and warning 30)
	cert := generateTestCert(t, time.Now().Add(-1*time.Hour), time.Now().Add(15*24*time.Hour))
	ln := startTLSServer(t, cert)
	defer ln.Close()

	p := NewTLSPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"warning_days":30,"critical_days":7,"check_chain":false}`
	result, err := p.Execute(ctx, ln.Addr().String(), json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDegraded {
		t.Fatalf("expected StatusDegraded (expiring within warning), got %v: %s", result.Status, result.Message)
	}
}

func TestTLSPlugin_CriticalExpiry(t *testing.T) {
	// Cert expires in 3 days (below critical 7)
	cert := generateTestCert(t, time.Now().Add(-1*time.Hour), time.Now().Add(3*24*time.Hour))
	ln := startTLSServer(t, cert)
	defer ln.Close()

	p := NewTLSPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cfg := `{"warning_days":30,"critical_days":7,"check_chain":false}`
	result, err := p.Execute(ctx, ln.Addr().String(), json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown (below critical), got %v: %s", result.Status, result.Message)
	}
}

func TestTLSPlugin_ConnectionRefused(t *testing.T) {
	p := NewTLSPlugin()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	cfg := `{"check_chain":false}`
	result, err := p.Execute(ctx, "127.0.0.1:1", json.RawMessage(cfg))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != activechecks.StatusDown {
		t.Fatalf("expected StatusDown for connection refused, got %v: %s", result.Status, result.Message)
	}
}

func TestTLSPlugin_DefaultConfig(t *testing.T) {
	p := NewTLSPlugin()
	cfg := p.DefaultConfig()
	if len(cfg) == 0 {
		t.Fatal("expected non-empty default config")
	}
}
