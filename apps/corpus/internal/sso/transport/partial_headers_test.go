package transport

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
)

func TestFetch_TimeoutCause(t *testing.T) {
	for _, external := range []bool{false, true} {
		t.Run(fmt.Sprintf("external-%t", external), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cfg := fixture(t, func(conn net.Conn) {
					if _, readErr := http.ReadRequest(bufio.NewReader(conn)); readErr != nil {
						return
					}
					_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\npart")
					_, _ = io.Copy(io.Discard, conn)
				}, Host)
				client, err := New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				ctx := context.Background()
				if external {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, time.Second) //nolint:forbidigo // synctest advances the deadline without wall-clock timing.
					defer cancel()
				}
				_, fetchErr := client.Fetch(ctx, Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 1000, MaxExpandedBytes: 1000})
				if !errors.Is(fetchErr, ErrTransfer) || errors.Is(fetchErr, admission.ErrAttemptTimeout) == external || !errors.Is(fetchErr, context.DeadlineExceeded) {
					t.Fatalf("error %v", fetchErr)
				}
			})
		})
	}
}

func TestFetch_BodyCancellationCause(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	ready := make(chan struct{})
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 100\r\n\r\npart")
		close(ready)
		<-ctx.Done()
	}, Host)
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, fetchErr := client.Fetch(ctx, Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 1000, MaxExpandedBytes: 1000})
		done <- fetchErr
	}()
	<-ready
	cancel(admission.ErrPaused)
	if fetchErr := <-done; !errors.Is(fetchErr, ErrTransfer) || !errors.Is(fetchErr, admission.ErrPaused) {
		t.Fatalf("error %v", fetchErr)
	}
}

func TestFetch_PartialMediaSafety(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		want         []string
	}{
		{"complete-valid", "Content-Type: text/plain\r\n", []string{"text/plain"}},
		{"complete-invalid", "Content-Type: not-a-media-type\r\n", []string{"not-a-media-type"}},
		{"complete-duplicate", "Content-Type: text/plain\r\nContent-Type: text/html\r\n", []string{"text/plain", "text/html"}},
		{"partial-media", "Content-Type: text/", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixture(t, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					return
				}
				_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\n"+tc.fields+"X-Cut: partial")
			}, Host)
			client, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
			if err == nil || got.Status != 200 || !got.PartialHeaders || !slices.Equal(got.RejectedHeaders.Values("Content-Type"), tc.want) || len(got.Header) != 0 {
				t.Fatalf("status %d partial %v error %v", got.Status, got.PartialHeaders, err)
			}
		})
	}
}

func TestFetch_PartialStatusAndSafety(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		status        int
		retry         []string
		waf           []string
		protocol      bool
	}{
		{"denied-truncated", "HTTP/1.1 403 Forbidden\r\nRetry-After: 120\r\nSet-Cookie: secret-cookie\r\nX-Cut: partial", 403, []string{"120"}, nil, false},
		{"throttled-malformed", "HTTP/1.1 429 Too Many Requests\r\nRetry-After: 60\r\nX-Amzn-Waf-Action: captcha\r\ninvalid header\r\n\r\n", 429, []string{"60"}, []string{"captcha"}, true},
		{"safety-after-malformed", "HTTP/1.1 200 OK\r\ninvalid header\r\nRetry-After: 60\r\nX-Amzn-Waf-Action: challenge\r\n\r\nSet-Cookie: ignored", 200, []string{"60"}, []string{"challenge"}, true},
		{"interim-safety-after-malformed", "HTTP/1.1 103 Early Hints\r\ninvalid header\r\nRetry-After: 90\r\nX-Amzn-Waf-Action: captcha\r\n\r\n", 0, []string{"90"}, []string{"captcha"}, true},
		{"denied-framing-conflict", "HTTP/1.1 403 Forbidden\r\nRetry-After: 30\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\n", 403, []string{"30"}, nil, true},
		{"interim-truncated", "HTTP/1.1 103 Early Hints\r\nRetry-After: 9\r\nX-Cut: partial", 0, []string{"9"}, nil, false},
		{"partial-safety-field", "HTTP/1.1 403 Forbidden\r\nRetry-After: 12", 403, nil, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixture(t, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					return
				}
				_, _ = io.WriteString(conn, tc.payload)
			}, Host)
			received := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
			cfg.Now = func() time.Time { return received }
			client, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
			if err == nil || got.Status != tc.status || (tc.protocol && !errors.Is(err, ErrProtocol)) || !slices.Equal(got.RejectedHeaders.Values("X-Amzn-Waf-Action"), tc.waf) || len(got.RetryAfter) != len(tc.retry) {
				t.Fatalf("status %d retry %+v error %v", got.Status, got.RetryAfter, err)
			}
			for i, value := range tc.retry {
				if got.RetryAfter[i].Value != value || !got.RetryAfter[i].ReceivedAt.Equal(received) {
					t.Fatalf("retry %+v", got.RetryAfter)
				}
			}
			if len(got.Header) != 0 || got.RejectedHeaders.Get("Set-Cookie") != "" || len(got.Body) != 0 {
				t.Fatalf("partial metadata retained: %+v", got)
			}
		})
	}
}

func TestFetch_PartialWAFBound(t *testing.T) {
	payload := "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\nSet-Cookie: secret-cookie\r\nX-Large: " + strings.Repeat("x", 2<<20)
	written := make(chan int, 1)
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			written <- 0
			return
		}
		n, _ := io.WriteString(conn, payload)
		written <- n
	}, Host)
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 20000000, MaxExpandedBytes: 100})
	if !errors.Is(err, ErrTooLarge) || !response.Overrun || response.RejectedHeaders.Get("X-Amzn-Waf-Action") != "challenge" || response.RejectedHeaders.Get("Set-Cookie") != "" {
		t.Fatalf("error %v overrun %v", err, response.Overrun)
	}
	if n := <-written; n >= len(payload) {
		t.Fatalf("read entire oversized response: %d", n)
	}
}

func TestPeekResponseHeaders_PartialWAF(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		limit     int64
		want      []string
		tooLarge  bool
	}{
		{"malformed-final", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\ninvalid header\r\n\r\n", 1024, []string{"challenge"}, false},
		{"malformed-interim", "HTTP/1.1 103 Early Hints\r\nX-Amzn-Waf-Action: captcha\r\ninvalid header\r\n\r\n", 1024, []string{"captcha"}, false},
		{"malformed-upgrade", "HTTP/1.1 101 Switching Protocols\r\nX-Amzn-Waf-Action: challenge\r\ninvalid header\r\n\r\n", 1024, []string{"challenge"}, false},
		{"after-error", "HTTP/1.1 200 OK\r\ninvalid header\r\nX-Amzn-Waf-Action: challenge\r\n\r\n", 1024, []string{"challenge"}, false},
		{"body-not-header", "HTTP/1.1 200 OK\r\ninvalid header\r\n\r\nX-Amzn-Waf-Action: challenge\r\n", 1024, nil, false},
		{"truncated-after-field", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\nContent-Type: text/", 1024, []string{"challenge"}, false},
		{"truncated-action", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge", 1024, nil, false},
		{"truncated-continuation", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\n continuation", 1024, nil, false},
		{"unrelated-truncated-continuation", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\nX-Other: value\r\n continuation", 1024, []string{"challenge"}, false},
		{"oversized", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: captcha\r\nX-Large: " + strings.Repeat("x", 300), 128, []string{"captcha"}, true},
		{"invalid-value", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\x01\r\n\r\n", 1024, nil, false},
		{"multiple", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\nX-Amzn-Waf-Action: captcha\r\ninvalid header\r\n\r\n", 1024, []string{"challenge", "captcha"}, false},
		{"empty", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action:\r\ninvalid header\r\n\r\n", 1024, []string{""}, false},
		{"earlier-valid-later-invalid", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\nX-Amzn-Waf-Action: bad\x01\r\nX-Amzn-Waf-Action: captcha\r\n\r\n", 1024, []string{"challenge", "captcha"}, false},
		{"folded-field-complete", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\n continuation\r\ninvalid header\r\n\r\n", 1024, []string{"challenge continuation"}, false},
		{"earlier-complete-later-cut", "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action: challenge\r\nX-Amzn-Waf-Action: capt", 1024, []string{"challenge"}, false},
		{"invalid-status", "invalid\r\nX-Amzn-Waf-Action: challenge\r\ninvalid header\r\n\r\n", 1024, nil, false},
		{"invalid-status-complete", "invalid\r\nX-Amzn-Waf-Action: challenge\r\n\r\n", 1024, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers, err := peekResponseHeaders(bufio.NewReaderSize(strings.NewReader(tc.raw), 2048), tc.limit)
			if err == nil || (tc.tooLarge && !errors.Is(err, ErrTooLarge)) {
				t.Fatalf("error %v", err)
			}
			got := headers.Values("X-Amzn-Waf-Action")
			if !slices.Equal(got, tc.want) {
				t.Fatalf("actions %v want %v error %v", got, tc.want, err)
			}
			for key := range headers {
				if !strings.EqualFold(key, "X-Amzn-Waf-Action") {
					t.Fatalf("unexpected retained header %q", key)
				}
			}
			if errors.Is(err, io.EOF) && tc.tooLarge {
				t.Fatal("size breach reported as EOF")
			}
		})
	}
}
