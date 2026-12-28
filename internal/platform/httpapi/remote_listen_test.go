package httpapi_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

// selfSigned writes a certificate for 127.0.0.1 and its key, and returns the paths and the pool.
func selfSigned(t *testing.T) (certPath, keyPath string, pool *x509.CertPool) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "hub"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, BasicConstraintsValid: true, IsCA: true,
	}

	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	certPath, keyPath = filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")

	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}

	leaf, _ := x509.ParseCertificate(der)
	pool = x509.NewCertPool()
	pool.AddCert(leaf)

	return certPath, keyPath, pool
}

func TestListenRemote_ServesTLSWhenGivenACertificate(t *testing.T) {
	t.Parallel()

	certPath, keyPath, pool := selfSigned(t)

	ln, err := httpapi.ListenRemote(t.Context(), "127.0.0.1:0", certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}

	srv := httpapi.NewServer(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	go func() { _ = srv.Serve(ln) }()

	t.Cleanup(func() { _ = srv.Close() })

	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}

	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+ln.Addr().String()+"/", http.NoBody)

	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	_ = res.Body.Close()

	if res.StatusCode != http.StatusNoContent || res.TLS == nil || res.TLS.Version < tls.VersionTLS12 {
		t.Fatalf("status %d tls %+v", res.StatusCode, res.TLS)
	}

	// Plain HTTP on the TLS port gets no answer from the handler.
	plain := &http.Client{Timeout: 2 * time.Second}

	req, _ = http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String()+"/", http.NoBody)

	if res, err := plain.Do(req); err == nil {
		_ = res.Body.Close()

		if res.StatusCode == http.StatusNoContent {
			t.Fatal("plain HTTP reached the handler on a TLS listener")
		}
	}
}

func TestListenRemote_WithoutCertificateIsPlainTCP(t *testing.T) {
	t.Parallel()

	ln, err := httpapi.ListenRemote(t.Context(), "127.0.0.1:0", "", "")
	if err != nil {
		t.Fatal(err)
	}

	_ = ln.Close()
}

func TestListenRemote_BadCertificateFailsLoudly(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	bad := filepath.Join(dir, "x.pem")

	if err := os.WriteFile(bad, []byte("not pem"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := httpapi.ListenRemote(t.Context(), "127.0.0.1:0", bad, bad); err == nil {
		t.Fatal("a broken certificate started a listener")
	}

	if _, err := httpapi.ListenRemote(t.Context(), "127.0.0.1:0", filepath.Join(dir, "missing.pem"), bad); err == nil {
		t.Fatal("a missing certificate started a listener")
	}
}
