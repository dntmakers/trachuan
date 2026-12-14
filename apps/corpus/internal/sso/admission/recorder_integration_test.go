//go:build integration

package admission_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/fixture"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

type recorderPeer struct{ net.Conn }

func (c recorderPeer) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 443}
}

func TestRecorder_RealDependencies(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certTemplate := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: transport.Host}, DNSNames: []string{transport.Host}, NotBefore: time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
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
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	objects, err := sgcache.Open(root, "fixtures", "recorder")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "locks")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	store := ledger.New(pool)
	manifest := &bytes.Buffer{}
	statuses := []int{200, 404, 403}
	bodies := []string{"Singapore Statutes Online <input type=hidden value=secret>", "missing", "denied"}
	calls := 0
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(19*time.Hour + 2*time.Second) //nolint:forbidigo // Advance the synthetic clock into the collection window.
		if e := admission.Initialize(dir); e != nil {
			t.Fatal(e)
		}
		session, e := admission.Open(dir, admission.Config{RPS: 1, Concurrency: 1, Profile: "fixture-serial"})
		if e != nil {
			t.Fatal(e)
		}
		admission.EnableSyntheticClock(session)
		time.Sleep(2 * time.Second) //nolint:forbidigo // Advance past the synthetic handoff interval.
		client, e := transport.New(transport.Config{UserAgent: "fixture-automated-recorder-test", RootCAs: roots, Resolve: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
		}, Dial: func(context.Context, string, string) (net.Conn, error) {
			i := calls
			calls++
			if i >= len(statuses) {
				return nil, fmt.Errorf("unexpected request")
			}
			client, server := net.Pipe()
			go func() {
				defer func() { _ = server.Close() }()
				tc := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12, SessionTicketsDisabled: true})
				if _, readErr := http.ReadRequest(bufio.NewReader(tc)); readErr != nil {
					return
				}
				_, _ = fmt.Fprintf(tc, "HTTP/1.1 %d Test\r\nContent-Type: text/html\r\nContent-Length: %d\r\n\r\n%s", statuses[i], len(bodies[i]), bodies[i])
			}()
			return recorderPeer{client}, nil
		}})
		if e != nil {
			t.Fatal(e)
		}
		cfg := fixture.Config{ID: "recorder", ClockSynced: true, Now: time.Now, Permission: func() (fixture.Permission, error) {
			return fixture.Permission{Source: "https://sso.agc.gov.sg/Terms-of-Use", Reviewed: time.Now().UTC().Format("2006-01-02"), TermsSHA256: strings.Repeat("a", 64), Uses: []string{"fixtures"}}, nil
		}, Gate: session, Store: store, Fetcher: client, Objects: objects, Manifest: manifest, Session: "recorder-session"}
		result, e := fixture.Capture(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		if result.Recorded != 2 || result.Attempts != 3 || result.Stopped != "denied" {
			t.Fatalf("result %+v", result)
		}
		status, e := admission.Inspect(dir)
		if e != nil || !status.Paused {
			t.Fatalf("status %+v error %v", status, e)
		}
		if e = session.Close(); e != nil {
			t.Fatal(e)
		}
	})
	summary, err := store.Summary(ctx, "fixture:recorder")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Attempts != 3 || summary.Sends != 3 || summary.Pauses != 1 {
		t.Fatalf("summary %+v", summary)
	}
	entries, err := os.ReadDir(filepath.Join(root, "fixtures", "recorder", "objects"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("objects %d error %v", len(entries), err)
	}
	if bytes.Count(manifest.Bytes(), []byte("\n")) != 3 || bytes.Contains(manifest.Bytes(), []byte("secret")) {
		t.Fatalf("manifest %s", manifest.String())
	}
}
