package transport

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/testwait"
)

func TestFetch_CancelWhileReadingHeaders(t *testing.T) {
	ready := make(chan struct{})
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		close(ready)
		_, _ = io.Copy(io.Discard, conn)
	}, Host)
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, e := client.Fetch(ctx, Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
		done <- e
	}()
	guard := testwait.Context(t, context.Background())
	select {
	case <-ready:
	case <-guard.Done():
		t.Fatal("request did not arrive")
	}
	cancel()
	select {
	case err = <-done:
		if !errors.Is(err, context.Canceled) || errors.Is(err, ErrProtocol) {
			t.Fatalf("error %v", err)
		}
	case <-guard.Done():
		t.Fatal("cancellation did not stop fetch")
	}
}

func TestFetch_WAFHeaderSurvivesFramingError(t *testing.T) {
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nX-Amzn-Waf-Action:\r\nRetry-After: 30\r\nContent-Length: invalid\r\n\r\n")
	}, Host)
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	_, present := response.RejectedHeaders[http.CanonicalHeaderKey("X-Amzn-Waf-Action")]
	if err == nil || !present || len(response.RetryAfter) != 1 || response.RetryAfter[0].Value != "30" {
		t.Fatalf("waf=%v error=%v", present, err)
	}
}

func TestFetch_TransferEncodingHeaderRetained(t *testing.T) {
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n")
	}, Host)
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if err != nil || response.Header.Get("Transfer-Encoding") != "chunked" {
		t.Fatalf("header=%q error=%v", response.Header.Get("Transfer-Encoding"), err)
	}
}

func TestFetch_AllHeaders(t *testing.T) {
	large := strings.Repeat("a", 5000)
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/html\r\nContent-Type: text/plain\r\nLocation: /Act/A\r\nLocation: /Act/B\r\nX-Large: "+large+"\r\nContent-Length: 0\r\nContent-Length: 0\r\n\r\n")
	}, Host)
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Header.Values("Content-Type"), []string{"text/html", "text/plain"}) || !reflect.DeepEqual(got.Header.Values("Location"), []string{"/Act/A", "/Act/B"}) || got.Header.Get("X-Large") != large || !reflect.DeepEqual(got.Header.Values("Content-Length"), []string{"0", "0"}) {
		t.Fatal("headers lost values or were truncated")
	}
}
