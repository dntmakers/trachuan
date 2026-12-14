//go:build integration

package fixture

import (
	"bytes"
	"compress/gzip"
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
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

type overrunPeer struct{ net.Conn }

func (c overrunPeer) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 443}
}

func TestCapture_TransportOverrunLedger(t *testing.T) {
	var packed bytes.Buffer
	gz := gzip.NewWriter(&packed)
	if _, err := gz.Write(bytes.Repeat([]byte("x"), int(limit)+1)); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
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
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = io.Copy(w, bytes.NewReader(packed.Bytes()))
	}))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)
	client, err := transport.New(transport.Config{UserAgent: "test-bot", RootCAs: roots, Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		c, e := (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
		if e != nil {
			return nil, e
		}
		return overrunPeer{c}, nil
	}, Start: func(_ context.Context, f func() error) error { return f() }, BeginWrite: func(context.Context, net.Conn) (func(), error) { return func() {}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cfg, _, _, gate, objects, manifest := configForTest()
	cfg.Fetcher = client
	store := ledger.New(pool)
	cfg.Store = store
	_, repeat, stop, err := runAttempt(ctx, cfg, 1, Candidates()[0], ledger.RouteRobots, 0, nil)
	if err != nil || repeat || stop != "invalid_body" || gate.pauses == 0 || len(objects.bodies) != 0 {
		t.Fatalf("repeat=%v stop=%s err=%v pauses=%d", repeat, stop, err, gate.pauses)
	}
	var line struct {
		Overrun bool   `json:"overrun"`
		Outcome string `json:"outcome"`
	}
	if err = json.Unmarshal(manifest.Bytes(), &line); err != nil || !line.Overrun || line.Outcome != "invalid_body" {
		t.Fatalf("line=%+v err=%v", line, err)
	}
	var bit bool
	var outcome string
	if err = pool.QueryRow(ctx, `SELECT overrun,outcome FROM sso_attempt WHERE id='test-f01-r0'`).Scan(&bit, &outcome); err != nil || !bit || outcome != "failure" {
		t.Fatalf("overrun=%v outcome=%s err=%v", bit, outcome, err)
	}
	summary, err := store.Summary(ctx, "fixture:test")
	if err != nil || !summary.Overrun || summary.ChargedBytes != 2*limit {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
}
