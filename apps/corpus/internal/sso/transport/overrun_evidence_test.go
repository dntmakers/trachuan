package transport

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestFetch_OverrunSurvivesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, strings.Repeat("HTTP/1.1 100 Continue\r\n\r\n", 9))
	}, Host)
	calls := 0
	cfg.Now = func() time.Time {
		calls++
		if calls == 9 {
			cancel()
		}
		return time.Now()
	}
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Fetch(ctx, Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if !got.Overrun || !errors.Is(err, context.Canceled) || !errors.Is(err, ErrProtocol) {
		t.Fatalf("response=%+v error=%v", got, err)
	}
}

func TestFetch_OverrunEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		wire, expanded int64
	}{
		{"wire", "HTTP/1.1 200 OK\r\nContent-Length: 8\r\n\r\n12345678", 4, 100},
		{"expanded", "HTTP/1.1 200 OK\r\nContent-Length: 8\r\n\r\n12345678", 100, 4},
		{"framing", "HTTP/1.1 200 OK\r\nX-Large: " + strings.Repeat("x", (1<<20)+10) + "\r\n\r\n", 100, 100},
		{"interim", strings.Repeat("HTTP/1.1 100 Continue\r\n\r\n", 9) + "HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n", 100, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := fixture(t, func(conn net.Conn) {
				if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
					return
				}
				_, _ = io.WriteString(conn, tc.response)
			}, Host)
			client, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			got, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: tc.wire, MaxExpandedBytes: tc.expanded})
			var v struct{ Overrun bool }
			data, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			if e = json.Unmarshal(data, &v); e != nil {
				t.Fatal(e)
			}
			if !v.Overrun || err == nil || got.Body != nil {
				t.Fatalf("response=%+v err=%v", got, err)
			}
			if tc.name != "interim" && !errors.Is(err, ErrTooLarge) {
				t.Fatal(fmt.Errorf("missing size error: %w", err))
			}
		})
	}
}
