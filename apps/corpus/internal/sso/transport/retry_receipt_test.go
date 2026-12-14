package transport

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"reflect"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/sso/admission"
)

func TestFetch_RetryAfterReceiptTimes(t *testing.T) {
	cfg := fixture(t, func(conn net.Conn) {
		if _, err := http.ReadRequest(bufio.NewReader(conn)); err != nil {
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 103 Early Hints\r\nRetry-After: 1\r\nRetry-After:\r\n\r\nHTTP/1.1 100 Continue\r\nRetry-After: 3\r\n\r\nHTTP/1.1 200 OK\r\nRetry-After: 4\r\nContent-Length: 0\r\n\r\n")
	}, Host)
	base := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	cfg.Now = func() time.Time { v := base.Add(time.Duration(calls) * time.Minute); calls++; return v }
	client, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Fetch(context.Background(), Request{URL: "https://sso.agc.gov.sg/", MaxWireBytes: 100, MaxExpandedBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	want := []admission.RetryAfter{{Value: "1", ReceivedAt: base}, {Value: "", ReceivedAt: base}, {Value: "3", ReceivedAt: base.Add(time.Minute)}, {Value: "4", ReceivedAt: base.Add(2 * time.Minute)}}
	if calls != 3 || !reflect.DeepEqual(got.RetryAfter, want) {
		t.Fatalf("clock calls=%d values=%+v", calls, got.RetryAfter)
	}
}
