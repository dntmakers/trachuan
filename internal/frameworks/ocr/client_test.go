package ocr

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClient_DirectTransport(t *testing.T) {
	var proxied atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { proxied.Add(1); w.WriteHeader(http.StatusBadGateway) }))
	defer proxy.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer server.Close()
	t.Setenv("ANTHROPIC_API_KEY", "synthetic")
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	c, err := NewClient(nil)
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := c.http.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil {
		t.Fatal("transport uses a proxy")
	}
	if c.http.CheckRedirect == nil || c.http.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("redirects are not refused")
	}
	resp, err := c.http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || proxied.Load() != 0 {
		t.Fatal("request used proxy")
	}
}

func TestClient_PreflightRefusesExpiredAndMismatchedIdentity(t *testing.T) {
	data, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(data)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	profiles := map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}
	creds := []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p"}`)
	count := 0
	responseBody := `{"input_tokens":1}`
	client := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) { return profiles, nil }, credentials: func() ([]byte, error) { return creds, nil }, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		count++
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "scan sentinel") {
			t.Fatal("preflight sent scan")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(responseBody)), Request: r}, nil
	})}, apiKey: "synthetic"}
	if err := client.Preflight(context.Background()); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("got %d requests", count)
	}
	responseBody = `{"error":"invented"}`
	if testErr := client.Preflight(context.Background()); testErr == nil {
		t.Fatal("accepted preflight error envelope")
	}
	responseBody = `{"input_tokens":1}`
	client.now = func() time.Time { return time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC) }
	if err := client.Preflight(context.Background()); err == nil {
		t.Fatal("accepted expired terms")
	}
	if count != 2 {
		t.Fatal("sent after expiry")
	}
	client.now = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	profiles["claude-commercial-standard"] = Profile{OrganizationID: "other", WorkspaceID: "w"}
	if err := client.Preflight(context.Background()); err == nil {
		t.Fatal("accepted mismatched identity")
	}
	profiles["claude-commercial-standard"] = Profile{OrganizationID: "o", WorkspaceID: "w"}
	delete(reg.OCRProviderTerms, googleTermsID)
	if err := client.Preflight(context.Background()); err != nil || count != 4 {
		t.Fatalf("Claude preflight without Google terms: calls %d error %v", count, err)
	}
}

func TestClient_OpenAIWithoutClaudeApproval(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	if _, err := NewClient(nil); err != nil {
		t.Fatalf("client without Claude key: %v", err)
	}
	_, _, reg, _, client, _, now := prepareVisionFixture(t)
	term := reg.OCRProviderTerms[claudeTermsID]
	term.ReviewUntil = "2026-11-29"
	reg.OCRProviderTerms[claudeTermsID] = term
	client.now = func() time.Time { return *now }
	client.requireAudit = false
	client.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": {"org"}}, Body: io.NopCloser(strings.NewReader(`{"id":"gpt-6-astra"}`)), Request: r}, nil
	})
	snapshot, err := client.checkLocal()
	if err != nil {
		t.Fatal(err)
	}
	if err := client.approveSend(context.Background(), snapshot, false, "openai_preflight"); err != nil {
		t.Fatalf("approval: %v", err)
	}
	if err := client.openaiPreflight(context.Background(), "synthetic"); err != nil {
		t.Fatalf("OpenAI preflight with expired Claude terms: %v", err)
	}
}

func TestClient_ClaudeRequestUsesPreflightKey(t *testing.T) {
	for _, check := range []bool{false, true} {
		t.Run(fmt.Sprintf("check=%t", check), func(t *testing.T) {
			t.Setenv("ANTHROPIC_API_KEY", "verified")
			_, _, _, _, client, _, _ := prepareVisionFixture(t)
			client.apiKey = ""
			client.requireAudit = false
			var keys []string
			client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				keys = append(keys, r.Header.Get("x-api-key"))
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					return nil, err
				}
				if len(keys) == 1 {
					if err := os.Setenv("ANTHROPIC_API_KEY", "unverified"); err != nil {
						t.Fatal(err)
					}
				}
				status := http.StatusOK
				if check && len(keys) == 2 {
					status = http.StatusBadRequest
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(`{"input_tokens":1}`)), Request: r}, nil
			})
			_, _, err := client.claudeRequest(context.Background(), []Page{{Image: []byte("image"), Text: "text"}}, check)
			if (err != nil) != check || len(keys) != 2 || keys[0] != "verified" || keys[1] != "verified" {
				t.Fatalf("preflight and POST keys=%v error=%v", keys, err)
			}
		})
	}
}
