//go:build integration

package fixture

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"danny.vn/trachuan/internal/testpg"
	"danny.vn/trachuan/internal/testwait"
)

type testLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *testLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}
func (l *testLog) Contains(s string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), s)
}

func TestF_Run(t *testing.T) {
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	stateDir := t.TempDir()
	if err := os.Chmod(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	database := testpg.NewDatabase(t)
	logs := &testLog{}
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	go func() {
		err := Run(ctx, Config{Listen: "127.0.0.1:0", Control: "127.0.0.1:0", StateDir: stateDir, DatabaseURL: database, logger: logger}, writer)
		_ = writer.CloseWithError(err)
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var ready struct {
		URL     string `json:"url"`
		Control string `json:"control"`
	}
	if err = json.Unmarshal([]byte(line), &ready); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ready.URL+"/allowlist", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || !strings.Contains(string(body), "Danh sách cho phép") {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if !logs.Contains(`"name":"trachuan_admin_requests_total"`) {
		t.Fatal("bridge request did not produce metric")
	}
	match := regexp.MustCompile(`name="form_token" value="([^"]+)"`).FindSubmatch(body)
	if len(match) != 2 {
		t.Fatal("missing form token")
	}
	seed, err := http.NewRequestWithContext(ctx, http.MethodPost, ready.Control+"/seed", strings.NewReader(`{"entries":[{"email":"owner@example.com","scope":"fixture-scope"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	seed.Header.Set("Content-Type", "application/json")
	seeded, err := http.DefaultClient.Do(seed)
	if err != nil {
		t.Fatal(err)
	}
	_ = seeded.Body.Close()
	if seeded.StatusCode != http.StatusNoContent {
		t.Fatalf("seed status=%d", seeded.StatusCode)
	}
	reset, err := http.NewRequestWithContext(ctx, http.MethodPost, ready.Control+"/reset", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	reset.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(reset)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("reset status=%d", res.StatusCode)
	}
	form := url.Values{"email": {"owner@example.com"}, "scope": {"alpha"}, "form_token": {string(match[1])}}
	post, err := http.NewRequestWithContext(ctx, http.MethodPost, ready.URL+"/allowlist/allow", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	post.Header.Set("Origin", ready.URL)
	submitted, err := http.DefaultClient.Do(post)
	if err != nil {
		t.Fatal(err)
	}
	_ = submitted.Body.Close()
	if submitted.StatusCode != http.StatusForbidden {
		t.Fatalf("old token returned %d", submitted.StatusCode)
	}
	fresh, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	freshBody, err := io.ReadAll(fresh.Body)
	_ = fresh.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if fresh.StatusCode != http.StatusOK || strings.Contains(string(freshBody), "fixture-scope") {
		t.Fatal("reset did not clear fixture entries")
	}
}
