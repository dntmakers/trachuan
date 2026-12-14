package transport

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type deadlineConn struct {
	net.Conn
	deadlines chan time.Time
}

func (c deadlineConn) SetWriteDeadline(deadline time.Time) error {
	c.deadlines <- deadline
	return c.Conn.SetWriteDeadline(deadline)
}

func TestFetch_WritePacing(t *testing.T) {
	deadlines := make(chan time.Time, 1)
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
	}, Host)
	dial := cfg.Dial
	cfg.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return deadlineConn{Conn: conn, deadlines: deadlines}, nil
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case deadline := <-deadlines:
		if deadline.IsZero() {
			t.Fatal("missing write deadline")
		}
	default:
		t.Fatal("write deadline not set")
	}
}

type partialWriteConn struct {
	net.Conn
	armed atomic.Bool
}

func (c *partialWriteConn) SetWriteDeadline(deadline time.Time) error {
	c.armed.Store(true)
	return c.Conn.SetWriteDeadline(deadline)
}

func (c *partialWriteConn) Write(p []byte) (int, error) {
	if c.armed.Load() && len(p) > 0 {
		n, _ := c.Conn.Write(p[:1])
		return n, errors.New("injected partial write")
	}
	return c.Conn.Write(p)
}

func TestFetch_PartialWriteSent(t *testing.T) {
	cfg := fixture(t, func(conn net.Conn) { _, _ = io.Copy(io.Discard, conn) }, Host)
	dial := cfg.Dial
	cfg.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &partialWriteConn{Conn: conn}, nil
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if err == nil || !got.Sent {
		t.Fatalf("response %+v error %v", got, err)
	}
}

func TestFetch_WriteRefusedBeforeSend(t *testing.T) {
	for _, tc := range []struct {
		name  string
		begin func(context.Context, net.Conn) (func(), error)
	}{
		{"deadline", func(context.Context, net.Conn) (func(), error) { return nil, errors.New("deadline failed") }},
		{"cancelled", func(ctx context.Context, _ net.Conn) (func(), error) { <-ctx.Done(); return nil, ctx.Err() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entered := make(chan struct{})
			cfg := fixture(t, func(conn net.Conn) { _, _ = io.Copy(io.Discard, conn) }, Host)
			cfg.BeginWrite = func(ctx context.Context, conn net.Conn) (func(), error) { close(entered); return tc.begin(ctx, conn) }
			c, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan fetchResult, 1)
			go func() {
				got, err := c.Fetch(ctx, Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
				done <- fetchResult{got, err}
			}()
			<-entered
			if tc.name == "cancelled" {
				cancel()
			}
			got := <-done
			if got.err == nil || got.response.Sent {
				t.Fatalf("result %+v", got)
			}
		})
	}
}

type observedWriteConn struct {
	net.Conn
	armed   atomic.Bool
	started chan struct{}
}

func (c *observedWriteConn) SetWriteDeadline(deadline time.Time) error {
	c.armed.Store(true)
	return c.Conn.SetWriteDeadline(deadline)
}

func (c *observedWriteConn) Write(p []byte) (int, error) {
	if c.armed.CompareAndSwap(true, false) {
		close(c.started)
	}
	return c.Conn.Write(p)
}

func TestFetch_CancelBlockedWrite(t *testing.T) {
	started, releaseServer := make(chan struct{}), make(chan struct{})
	cfg := fixture(t, func(conn net.Conn) {
		if err := conn.(*tls.Conn).Handshake(); err != nil {
			return
		}
		<-releaseServer
	}, Host)
	dial := cfg.Dial
	cfg.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &observedWriteConn{Conn: conn, started: started}, nil
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan fetchResult, 1)
	go func() {
		got, err := c.Fetch(ctx, Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
		result <- fetchResult{got, err}
	}()
	<-started
	cancel()
	got := <-result
	close(releaseServer)
	if !errors.Is(got.err, context.Canceled) || got.response.Sent {
		t.Fatalf("result %+v", got)
	}
}

func TestFetch_InterimResponses(t *testing.T) {
	cases := []struct {
		name, payload string
		status        int
		fail          bool
	}{
		{"403", "HTTP/1.1 100 Continue\r\nRetry-After: 1\r\n\r\nHTTP/1.1 103 Early Hints\r\nRetry-After: 2\r\n\r\nHTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n", 403, false},
		{"429", "HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 103 Early Hints\r\n\r\nHTTP/1.1 429 Too Many Requests\r\nContent-Length: 0\r\n\r\n", 429, false},
		{"malformed", "HTTP/1.1 xyz Bad\r\n\r\n", 0, true},
		{"upgrade", "HTTP/1.1 101 Switching Protocols\r\nConnection: upgrade\r\nUpgrade: test\r\n\r\n", 0, true},
		{"eight", strings.Repeat("HTTP/1.1 100 Continue\r\n\r\n", 8) + "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n", 200, false},
		{"nine", strings.Repeat("HTTP/1.1 100 Continue\r\n\r\n", 9) + "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n", 0, true},
		{"combined cap", strings.Repeat("HTTP/1.1 103 Early Hints\r\nX-Large: "+strings.Repeat("a", 140000)+"\r\n\r\n", 8) + "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixture(t, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					return
				}
				for start := 0; start < len(tc.payload); start += 997 {
					end := min(start+997, len(tc.payload))
					if _, err := io.WriteString(conn, tc.payload[start:end]); err != nil {
						return
					}
				}
			}, Host)
			c, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
			if got.Status != tc.status || (err != nil) != tc.fail {
				t.Fatalf("response %+v error %v", got, err)
			}
			if tc.name == "403" && (len(got.InterimRetryAfter) != 2 || got.InterimRetryAfter[0] != "1" || got.InterimRetryAfter[1] != "2") {
				t.Fatalf("interim retry values %v", got.InterimRetryAfter)
			}
			if (tc.name == "upgrade" || tc.name == "nine" || tc.name == "malformed") && !errors.Is(err, ErrProtocol) {
				t.Fatalf("expected protocol refusal, got %v", err)
			}
			if tc.name == "combined cap" && !errors.Is(err, ErrTooLarge) {
				t.Fatalf("expected overrun, got %v", err)
			}
		})
	}
}

func TestFetch_AddressAndAdmission(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "192.0.2.1", "2001:db8::1", "::1"} {
		t.Run(addr, func(t *testing.T) {
			calls := 0
			c, err := New(Config{UserAgent: "honest-bot", Resolve: func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr(addr)}, nil
			}, Dial: func(context.Context, string, string) (net.Conn, error) {
				calls++
				return nil, errors.New("unexpected dial")
			}, Start: func(_ context.Context, f func() error) error { return f() }})
			if err != nil {
				t.Fatal(err)
			}
			r, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
			if !errors.Is(err, ErrAddress) || calls != 0 || r.Sent {
				t.Fatalf("response %+v, error %v, dials %d", r, err, calls)
			}
		})
	}
}

func TestFetch_StartCallbackFailure(t *testing.T) {
	denied := errors.New("denied")
	calls := 0
	c, err := New(Config{UserAgent: "test-bot", Resolve: func(context.Context, string) ([]netip.Addr, error) {
		calls++
		return nil, errors.New("unexpected resolve")
	}, Start: func(_ context.Context, f func() error) error {
		if err := f(); err != nil {
			return err
		}
		return denied
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 10, MaxExpandedBytes: 10})
	if !errors.Is(err, denied) || got.Sent || calls != 0 {
		t.Fatalf("response %+v error %v calls %d", got, err, calls)
	}
}

func TestFetch_StartFailure(t *testing.T) {
	denied := errors.New("denied")
	called := 0
	c, err := New(Config{UserAgent: "honest-bot", Start: func(context.Context, func() error) error { called++; return denied }})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if !errors.Is(err, denied) || r.Sent || called != 1 {
		t.Fatalf("response %+v error %v calls %d", r, err, called)
	}
}
