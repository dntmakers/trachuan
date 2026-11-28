package ocrrequest

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type synchronizedLog struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *synchronizedLog) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}
func (b *synchronizedLog) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.String()
}

func TestDirectHTTPClient_ExtraResponseBytesNeverReachLogs(t *testing.T) {
	var captured synchronizedLog
	previous := log.Writer()
	log.SetOutput(&captured)
	defer log.SetOutput(previous)
	sendExtra := make(chan struct{})
	finished := make(chan struct{})
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer close(finished)
		defer func() { _ = conn.Close() }()
		_, _ = fmt.Fprint(buffer, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")
		_ = buffer.Flush()
		<-sendExtra
		_, _ = conn.Write([]byte("synthetic-private-response"))
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.Copy(io.Discard, conn)
	}))
	defer server.Close()
	client := DirectHTTPClient(server.Client())
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	close(sendExtra)
	<-finished
	if strings.Contains(captured.String(), "synthetic-private-response") {
		t.Fatal("unsolicited response bytes reached logs")
	}
}
