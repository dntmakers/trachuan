package fixture

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

func TestCapture_WAFBeforeMalformedHeader(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	certTemplate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: transport.Host}, DNSNames: []string{transport.Host}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, certTemplate, certTemplate, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	for _, tc := range []struct {
		name, payload string
		actions       []string
		overrun       bool
	}{
		{"final-malformed", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\nSet-Cookie: secret-cookie\r\ninvalid header\r\n\r\n", []string{"challenge"}, false},
		{"after-malformed", "HTTP/1.1 200 OK\r\ninvalid header\r\nX-Amzn-Waf-Action: challenge\r\n\r\n", []string{"challenge"}, false},
		{"interim-malformed", "HTTP/1.1 100 Continue\r\nX-Amzn-Waf-Action: challenge\r\n\r\nHTTP/1.1 103 Early Hints\r\nX-Amzn-Waf-Action: captcha\r\ninvalid header\r\n\r\n", []string{"challenge", "captcha"}, false},
		{"upgrade-malformed", "HTTP/1.1 101 Switching Protocols\r\nX-Amzn-Waf-Action: challenge\r\ninvalid header\r\n\r\n", []string{"challenge"}, false},
		{"truncated-final", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\nContent-Type: text/", []string{"challenge"}, false},
		{"unknown-sensitive", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: secret-cookie\r\ninvalid header\r\n\r\n", []string{"redacted"}, false},
		{"oversized-final", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: captcha\r\nX-Large: " + strings.Repeat("x", (1<<20)+1024), []string{"captcha"}, true},
		{"malformed-without-waf", "HTTP/1.1 200 OK\r\ninvalid header\r\n\r\n", []string{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, err := transport.New(transport.Config{UserAgent: "test-bot", RootCAs: roots, Resolve: func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
			}, Dial: func(context.Context, string, string) (net.Conn, error) {
				local, remote := net.Pipe()
				go func() {
					defer func() { _ = remote.Close() }()
					server := tls.Server(remote, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12})
					if _, err := http.ReadRequest(bufio.NewReader(server)); err != nil {
						return
					}
					_, _ = io.WriteString(server, tc.payload)
				}()
				return interimPeer{local}, nil
			}, Start: func(_ context.Context, start func() error) error { return start() }, BeginWrite: func(context.Context, net.Conn) (func(), error) { return func() {}, nil }})
			if err != nil {
				t.Fatal(err)
			}
			cfg, _, store, gate, _, manifest := configForTest()
			cfg.Fetcher = client
			_, repeat, stop, err := runAttempt(context.Background(), cfg, 11, Candidates()[10], ledger.RouteAct, 0, nil)
			var line manifestLine
			if decodeErr := json.Unmarshal(manifest.Bytes(), &line); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			wantStop, wantLedger := "denied", ledger.OutcomeDenied
			if len(tc.actions) == 0 {
				wantStop, wantLedger = "refused", ledger.OutcomeFailure
			}
			if err != nil || repeat || stop != wantStop || line.Outcome != wantStop || !slices.Equal(line.WAFActions, tc.actions) || line.Overrun != tc.overrun || gate.pauses == 0 || len(store.completions) != 1 || store.completions[0].Outcome != wantLedger || strings.Contains(manifest.String(), "secret-cookie") {
				t.Fatalf("stop=%s outcome=%s actions=%v overrun=%v error=%v", stop, line.Outcome, line.WAFActions, line.Overrun, err)
			}
		})
	}
}
