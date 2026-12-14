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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
	"danny.vn/trachuan/apps/corpus/internal/sso/attempt"
	"danny.vn/trachuan/apps/corpus/internal/sso/fixture"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/apps/corpus/internal/sso/transport"
)

type unusedFixtureObjects struct{}

func (unusedFixtureObjects) Put(context.Context, []byte) (sgcache.Ref, error) {
	return sgcache.Ref{}, errors.New("unexpected object")
}

type permissionWriteStore struct {
	reservations int
	completions  []ledger.Completion
}

func (s *permissionWriteStore) Reserve(context.Context, ledger.Reservation) (bool, error) {
	s.reservations++
	return true, nil
}
func (s *permissionWriteStore) Finish(_ context.Context, _ string, c ledger.Completion) error {
	s.completions = append(s.completions, c)
	return nil
}

func TestGate_FetchAttemptTimeoutCause(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private ACL verification is unavailable on this platform")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{transport.Host}, NotBefore: time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(19*time.Hour + 2*time.Second) //nolint:forbidigo // Move the synthetic clock into the admission window.
		dir := filepath.Join(base, "sso")
		if mkdirErr := os.Mkdir(dir, 0700); mkdirErr != nil {
			t.Fatal(mkdirErr)
		}
		if initErr := admission.Initialize(dir); initErr != nil {
			t.Fatal(initErr)
		}
		session, openErr := admission.Open(dir, admission.Config{RPS: 16, Concurrency: 1, Profile: "fixture-serial"})
		if openErr != nil {
			t.Fatal(openErr)
		}
		admission.EnableSyntheticClock(session)
		time.Sleep(time.Second) //nolint:forbidigo // Advance past the synthetic handoff interval.
		client, clientErr := transport.New(transport.Config{UserAgent: "test-bot", RootCAs: roots, Resolve: func(context.Context, string) ([]netip.Addr, error) {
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
				_, _ = io.Copy(io.Discard, server)
			}()
			return recorderPeer{local}, nil
		}})
		if clientErr != nil {
			t.Fatal(clientErr)
		}
		location, locationErr := time.LoadLocation("Asia/Singapore")
		if locationErr != nil {
			t.Fatal(locationErr)
		}
		permission := fixture.Permission{Source: "https://sso.agc.gov.sg/Terms-of-Use", Reviewed: time.Now().In(location).Format("2006-01-02"), TermsSHA256: strings.Repeat("a", 64), Uses: []string{"fixtures"}}
		progress := make(map[int]fixture.Progress)
		for i := 1; i <= 10; i++ {
			progress[i] = fixture.Progress{Done: true, Attempts: 1}
		}
		store := &permissionWriteStore{}
		var manifest bytes.Buffer
		result, runErr := fixture.Capture(context.Background(), fixture.Config{ID: "test", Resume: true, ClockSynced: true, Permission: func() (fixture.Permission, error) { return permission, nil }, Now: time.Now, Gate: session, Store: store, Fetcher: client, Objects: unusedFixtureObjects{}, Manifest: &manifest, Recorded: progress, Session: "session"})
		if runErr != nil || result.Attempts != 2 || result.Stopped != "failed" || store.reservations != 2 || len(store.completions) != 2 || store.completions[0].Outcome != ledger.OutcomeFailure || store.completions[1].Outcome != ledger.OutcomeFailure || strings.Count(manifest.String(), `"outcome":"failed"`) != 2 {
			t.Fatalf("result %+v error %v reservations %d completions %+v manifest %s", result, runErr, store.reservations, store.completions, manifest.String())
		}
		if closeErr := session.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	})
}

func TestPermission_RevokedAfterTLS(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("private ACL verification is unavailable on this platform")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, private := filepath.Join(base, "sso"), filepath.Join(base, "private")
	for _, path := range []string{dir, private} {
		if err = os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{transport.Host}, NotBefore: time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(19*time.Hour + 2*time.Second) //nolint:forbidigo // Move the synthetic clock into the admission window.
		if err := admission.Initialize(dir); err != nil {
			t.Fatal(err)
		}
		session, err := admission.Open(dir, admission.Config{RPS: 16, Concurrency: 1, Profile: "fixture-serial"})
		if err != nil {
			t.Fatal(err)
		}
		admission.EnableSyntheticClock(session)
		time.Sleep(time.Second) //nolint:forbidigo // Advance past the synthetic handoff interval.
		location, err := time.LoadLocation("Asia/Singapore")
		if err != nil {
			t.Fatal(err)
		}
		permissionPath := filepath.Join(private, "permission.json")
		permission := fixture.Permission{Source: "https://sso.agc.gov.sg/Terms-of-Use", Reviewed: time.Now().In(location).Format("2006-01-02"), TermsSHA256: strings.Repeat("a", 64), Uses: []string{"fixtures"}}
		raw, err := json.Marshal(permission)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(permissionPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		ready, proceed := make(chan struct{}), make(chan struct{})
		requests := make(chan bool, 1)
		client, err := transport.New(transport.Config{UserAgent: "automated-test", RootCAs: roots, Resolve: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
		}, Dial: func(context.Context, string, string) (net.Conn, error) {
			local, remote := net.Pipe()
			go func() {
				defer func() { _ = remote.Close() }()
				server := tls.Server(remote, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12})
				_, readErr := http.ReadRequest(bufio.NewReader(server))
				requests <- readErr == nil
				if readErr == nil {
					_, _ = io.WriteString(server, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
				}
			}()
			return recorderPeer{local}, nil
		}, BeginWrite: func(ctx context.Context, conn net.Conn) (func(), error) {
			close(ready)
			<-proceed
			return admission.AcquireWrite(ctx, conn)
		}})
		if err != nil {
			t.Fatal(err)
		}
		store := &permissionWriteStore{}
		done := make(chan error, 1)
		go func() {
			done <- attempt.Run(context.Background(), func(context.Context) error {
				p, loadErr := fixture.LoadPermission(permissionPath)
				if loadErr != nil {
					return loadErr
				}
				return fixture.CheckPermission(p, time.Now(), true)
			}, store, session, ledger.Reservation{ID: "test-f01-r0", Scope: "fixture:test", Session: "session", Route: ledger.RouteRobots, Purpose: ledger.PurposePolicy, MaxBytes: 100, MaxAttempts: 30, TotalBytes: 3000}, func(ctx context.Context) (attempt.Observation, error) {
				response, fetchErr := client.Fetch(ctx, transport.Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
				return attempt.Observation{Sent: response.Sent, Status: response.Status, WireBytes: response.WireBytes, ExpandedBytes: response.ExpandedBytes}, fetchErr
			})
		}()
		<-ready
		if err = os.Remove(permissionPath); err != nil {
			t.Fatal(err)
		}
		close(proceed)
		runErr := <-done
		if runErr == nil || store.reservations != 1 || len(store.completions) != 1 || store.completions[0].Sent || store.completions[0].Outcome != ledger.OutcomeRefused || !store.completions[0].Paused {
			t.Fatalf("error %v reservations %d completions %+v", runErr, store.reservations, store.completions)
		}
		if <-requests {
			t.Fatal("request written after permission removal")
		}
		if err = session.Close(); err != nil {
			t.Fatal(fmt.Errorf("close session: %w", err))
		}
	})
}
