package transport

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestFetch_ExcessInterimRetainsWAF(t *testing.T) {
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, strings.Repeat("HTTP/1.1 100 Continue\r\n\r\n", 8)+"HTTP/1.1 103 Early Hints\r\nX-Amzn-Waf-Action: captcha\r\nLocation: /Act/A\r\n\r\n")
	}, Host)
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if !errors.Is(err, ErrProtocol) || !response.Overrun || len(response.InterimHeaders) != 8 || response.RejectedHeaders.Get("X-Amzn-Waf-Action") != "captcha" || response.Header != nil {
		t.Fatalf("interim=%d overrun=%v error=%v", len(response.InterimHeaders), response.Overrun, err)
	}
}

func TestFetch_InterimHeaders(t *testing.T) {
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 103 Early Hints\r\nX-Amzn-Waf-Action: challenge\r\nLocation: /Act/A\r\nLocation: /Act/B\r\nX-Large: "+strings.Repeat("a", 5000)+"\r\n\r\nHTTP/1.1 100 Continue\r\nX-Other: sample\r\n\r\nHTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 0\r\n\r\n")
	}, Host)
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(response.InterimHeaders) != 2 || response.InterimHeaders[0].Get("X-Amzn-Waf-Action") != "challenge" || response.InterimHeaders[0].Get("Location") != "/Act/A" || len(response.InterimHeaders[0].Values("Location")) != 2 || len(response.InterimHeaders[0].Get("X-Large")) != 5000 || response.InterimHeaders[1].Get("X-Other") != "sample" {
		t.Fatalf("interim headers=%v", response.InterimHeaders)
	}
}
