package transport

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"danny.vn/trachuan/internal/testwait"
)

type peerConn struct {
	net.Conn
	peer net.Addr
}

func (c peerConn) RemoteAddr() net.Addr { return c.peer }

type bufferedConn struct {
	net.Conn
	writes chan []byte
}

func (c bufferedConn) Write(p []byte) (int, error) {
	c.writes <- bytes.Clone(p)
	return len(p), nil
}

func fixture(t *testing.T, handler func(net.Conn), name string) Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return Config{UserAgent: "test-bot", RootCAs: pool, Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	}, Dial: func(_ context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != "8.8.8.8:443" {
			t.Errorf("dial %s %s", network, address)
		}
		client, server := net.Pipe()
		serverConn := server
		var writes chan []byte
		if name != Host {
			writes = make(chan []byte, 32)
			serverConn = bufferedConn{Conn: server, writes: writes}
			go func() {
				for p := range writes {
					if _, e := server.Write(p); e != nil {
						return
					}
				}
			}()
		}
		go func() {
			defer func() {
				_ = server.Close()
				if writes != nil {
					close(writes)
				}
			}()
			handler(tls.Server(serverConn, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12, SessionTicketsDisabled: true}))
		}()
		return peerConn{client, &net.TCPAddr{IP: net.ParseIP("8.8.8.8"), Port: 443}}, nil
	}, Start: func(_ context.Context, f func() error) error { return f() }, BeginWrite: func(ctx context.Context, conn net.Conn) (func(), error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			return nil, errors.New("missing deadline")
		}
		if err := conn.SetWriteDeadline(deadline); err != nil {
			return nil, err
		}
		return func() {}, nil
	}}
}

func TestFetch_Response(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write([]byte("hello world")); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, encoding, body string
		wire, expanded       int64
		want                 error
	}{
		{"identity", "", "hello world", 100, 100, nil},
		{"wire limit", "", "hello world", 5, 100, ErrTooLarge},
		{"gzip", "gzip", compressed.String(), 100, 100, nil},
		{"expanded limit", "gzip", compressed.String(), 100, 5, ErrTooLarge},
		{"encoding", "br", "hello", 100, 100, ErrEncoding},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			seen := make(chan *http.Request, 1)
			cfg := fixture(t, func(conn net.Conn) {
				req, err := http.ReadRequest(bufio.NewReader(conn))
				if err != nil {
					return
				}
				seen <- req
				_, _ = fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nContent-Encoding: %s\r\nLocation: /other\r\nSet-Cookie: secret=1\r\n\r\n%s", len(tt.body), tt.encoding, tt.body)
			}, Host)
			calls := 0
			dial := cfg.Dial
			cfg.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
				calls++
				return dial(ctx, network, address)
			}
			starts := 0
			cfg.Start = func(_ context.Context, initiate func() error) error { starts++; return initiate() }
			c, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: tt.wire, MaxExpandedBytes: tt.expanded})
			if !errors.Is(err, tt.want) {
				t.Fatalf("error %v, want %v", err, tt.want)
			}
			if calls != 1 || starts != 1 {
				t.Fatalf("dials %d, starts %d", calls, starts)
			}
			if got.Status != 200 || !got.Sent || got.Header.Get("Location") != "/other" || got.Header.Get("Set-Cookie") != "secret=1" {
				t.Fatalf("response %+v", got)
			}
			req := <-seen
			if len(req.Header) != 5 || req.Header.Get("Connection") != "close" || !req.Close {
				t.Fatalf("unexpected request headers: %v", req.Header)
			}
			if req.Host != Host || req.Method != "GET" || req.Header.Get("User-Agent") != "test-bot" || req.Header.Get("Accept") != "text/html,text/plain;q=0.9" || req.Header.Get("Accept-Language") != "en" || req.Header.Get("Accept-Encoding") != "gzip" || req.Header.Get("Cookie") != "" {
				t.Fatalf("request %+v", req)
			}
			if tt.want == nil {
				if string(got.Body) != "hello world" || got.ExpandedBytes != 11 || got.WireBytes != int64(len(tt.body)) {
					t.Fatalf("body/counts %+v", got)
				}
			} else if got.Body != nil {
				t.Fatal("partial body retained")
			}
		})
	}
}

func TestFetch_MultipleEncodings(t *testing.T) {
	cfg := fixture(t, func(conn net.Conn) {
		_, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 1\r\nContent-Encoding: identity\r\nContent-Encoding: br\r\n\r\nx")
	}, Host)
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if !errors.Is(err, ErrEncoding) || got.Body != nil {
		t.Fatalf("response %+v error %v", got, err)
	}
}

func TestFetch_WrongCertificate(t *testing.T) {
	cfg := fixture(t, func(c net.Conn) { _, _ = io.Copy(io.Discard, c) }, "wrong.example")
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	var nameErr x509.HostnameError
	if !errors.As(err, &nameErr) || got.Sent {
		t.Fatalf("response %+v error %v", got, err)
	}
}

func TestFetch_AttemptTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := fixture(t, func(c net.Conn) {
			req, err := http.ReadRequest(bufio.NewReader(c))
			if err == nil {
				_, _ = io.Copy(io.Discard, req.Body)
				_, _ = io.Copy(io.Discard, c)
			}
		}, Host)
		c, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		started := time.Now()
		got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
		if time.Since(started) != AttemptTimeout || !errors.Is(err, context.DeadlineExceeded) || !got.Sent || got.Body != nil {
			t.Fatalf("response %+v error %v", got, err)
		}
	})
}

func TestFetch_OverLimitDoesNotDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := fixture(t, func(conn net.Conn) {
			_, err := http.ReadRequest(bufio.NewReader(conn))
			if err != nil {
				return
			}
			_, err = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\n123456")
			if err != nil {
				return
			}
			_, _ = io.Copy(io.Discard, conn)
		}, Host)
		c, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 5, MaxExpandedBytes: 100})
		if !errors.Is(err, ErrTooLarge) || got.WireBytes != 6 {
			t.Fatalf("response %+v error %v", got, err)
		}
	})
}

func TestFetch_CancelBody(t *testing.T) {
	ready := make(chan struct{})
	cfg := fixture(t, func(conn net.Conn) {
		_, err := http.ReadRequest(bufio.NewReader(conn))
		if err != nil {
			return
		}
		_, err = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 20\r\n\r\npart")
		if err != nil {
			return
		}
		close(ready)
		_, _ = io.Copy(io.Discard, conn)
	}, Host)
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan fetchResult, 1)
	go func() {
		r, e := c.Fetch(ctx, Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
		done <- fetchResult{r, e}
	}()
	guard := testwait.Context(t, context.Background())
	select {
	case <-ready:
	case <-guard.Done():
		t.Fatal("server did not send body")
	}
	cancel()
	select {
	case result := <-done:
		if !errors.Is(result.err, context.Canceled) || result.response.Body != nil || result.response.ExpandedBytes != 4 {
			t.Fatalf("result %+v", result)
		}
	case <-guard.Done():
		t.Fatal("fetch did not cancel")
	}
}

func TestFetch_ResponseFramingLimit(t *testing.T) {
	for _, tc := range []struct{ name, prefix, suffix string }{
		{"headers", "HTTP/1.1 200 OK\r\nX-Large: ", "\r\nContent-Length: 0\r\n\r\n"},
		{"chunk extension", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n1;", "\r\nx\r\n0\r\n\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload := tc.prefix + strings.Repeat("a", 2<<20) + tc.suffix
			written := make(chan int, 1)
			cfg := fixture(t, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					written <- 0
					return
				}
				n, _ := io.WriteString(conn, payload)
				written <- n
			}, Host)
			c, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
			if !errors.Is(err, ErrTooLarge) || got.Body != nil {
				t.Fatalf("response %+v error %v", got, err)
			}
			if n := <-written; n >= len(payload) {
				t.Fatalf("read entire oversized response: %d", n)
			}
		})
	}
}

func TestNew_UserAgent(t *testing.T) {
	cases := []struct {
		value string
		valid bool
	}{
		{"corpus automated client", true}, {"ExampleBot/1.0", true}, {"AUTOMATED research", true},
		{"", false}, {"test-client", false}, {" bot", false}, {"bot ", false}, {"   ", false},
		{"Mozilla/5.0 bot", false}, {"mOzIlLa bot", false}, {"bot AppleWebKit", false},
		{"bot Gecko", false}, {"bot Chrome/123", false}, {"bot Safari/123", false},
		{"bot Firefox/123", false}, {"bot EdG/123", false}, {"bot opera", false},
		{"bot\nclient", false}, {strings.Repeat("x", 201), false},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			_, err := New(Config{UserAgent: tc.value})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v error=%v", tc.valid, err)
			}
		})
	}
}
