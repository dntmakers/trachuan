package fixture

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type observedPartialFetcher struct {
	client   *transport.Client
	response transport.Response
}

func (f *observedPartialFetcher) Fetch(ctx context.Context, r transport.Request) (transport.Response, error) {
	response, err := f.client.Fetch(ctx, r)
	f.response = response
	return response, err
}

func TestCapture_CanceledBodyRead(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{transport.Host}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan struct{})
	client, err := transport.New(transport.Config{UserAgent: "test-bot", RootCAs: roots, Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}, Dial: func(context.Context, string, string) (net.Conn, error) {
		local, remote := net.Pipe()
		go func() {
			defer func() { _ = remote.Close() }()
			server := tls.Server(remote, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12})
			if _, readErr := http.ReadRequest(bufio.NewReader(server)); readErr != nil {
				return
			}
			_, _ = io.WriteString(server, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\npart")
			close(ready)
			<-ctx.Done()
		}()
		return interimPeer{local}, nil
	}, Start: func(_ context.Context, start func() error) error { return start() }, BeginWrite: func(context.Context, net.Conn) (func(), error) { return func() {}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, store, _, objects, manifest := configForTest()
	skipToAct(&cfg)
	cfg.Fetcher = client
	done := make(chan Result, 1)
	failure := make(chan error, 1)
	go func() {
		result, captureErr := Capture(ctx, cfg)
		done <- result
		failure <- captureErr
	}()
	<-ready
	cancel()
	result, captureErr := <-done, <-failure
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if captureErr != nil || result.Stopped != "cancelled" || result.Attempts != 1 || line.Outcome != "interrupted" || len(objects.bodies) != 0 || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeInterrupted {
		t.Fatalf("result %+v line %+v error %v completions %+v", result, line, captureErr, store.completions)
	}
}

func TestCapture_PartialHTTPDenialNoRetry(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{transport.Host}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	dials := 0
	received := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	client, err := transport.New(transport.Config{UserAgent: "test-bot", RootCAs: roots, Now: func() time.Time { return received }, Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}, Dial: func(context.Context, string, string) (net.Conn, error) {
		dials++
		local, remote := net.Pipe()
		go func() {
			defer func() { _ = remote.Close() }()
			server := tls.Server(remote, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12})
			if _, readErr := http.ReadRequest(bufio.NewReader(server)); readErr != nil {
				return
			}
			_, _ = io.WriteString(server, "HTTP/1.1 403 Forbidden\r\nRetry-After: 60\r\nSet-Cookie: secret-cookie\r\nX-Cut: partial")
		}()
		return interimPeer{local}, nil
	}, Start: func(_ context.Context, start func() error) error { return start() }, BeginWrite: func(context.Context, net.Conn) (func(), error) { return func() {}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, store, gate, _, manifest := configForTest()
	skipToAct(&cfg)
	fetch := &observedPartialFetcher{client: client}
	cfg.Fetcher = fetch
	result, err := Capture(context.Background(), cfg)
	var line manifestLine
	if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	if err != nil || result.Stopped != "denied" || dials != 1 || line.Status != 403 || line.Outcome != "denied" || len(store.completions) != 1 || store.completions[0].Outcome != ledger.OutcomeDenied || !store.completions[0].Paused || gate.pauses == 0 {
		t.Fatalf("result %+v status %d outcome %s dials %d error %v", result, line.Status, line.Outcome, dials, err)
	}
	if len(fetch.response.RetryAfter) != 1 || fetch.response.RetryAfter[0].Value != "60" || !fetch.response.RetryAfter[0].ReceivedAt.Equal(received) || strings.Contains(manifest.String(), "secret-cookie") || line.Headers["retry-after"] != "" {
		t.Fatalf("unsafe partial evidence or missing retry deadline")
	}
}
