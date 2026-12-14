package ocr

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestClaudePreflight_BillingRefusal(t *testing.T) {
	fixture, err := os.ReadFile("testdata/claude-credit-refusal.json")
	if err != nil {
		t.Fatal(err)
	}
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
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		billing bool
	}{
		{"fixture", 400, string(fixture), true},
		{"identity", 400, string(fixture), false},
		{"status", 429, string(fixture), false},
		{"type", 400, strings.Replace(string(fixture), "invalid_request_error", "other", 1), false},
		{"message", 400, strings.Replace(string(fixture), "too low", "low", 1), false},
		{"truncated", 400, string(fixture[:len(fixture)-3]), false},
		{"short length", 400, string(fixture), false},
		{"oversize", 400, string(fixture) + strings.Repeat(" ", 65537), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) { return profiles, nil }, credentials: func() ([]byte, error) { return creds, nil }, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, apiKey: "synthetic", http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				response := &http.Response{StatusCode: tc.status, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}
				if tc.name == "identity" {
					response.Header.Set("Anthropic-Organization-Id", "other")
				}
				if tc.name == "short length" {
					response.ContentLength = int64(len(tc.body) + 1)
				}
				return response, nil
			})}}
			err := c.Preflight(context.Background())
			if tc.name == "identity" && (err == nil || err.Error() != "checker identity does not match approved profile") {
				t.Fatalf("identity error=%v", err)
			}
			if err == nil || (err.Error() == "claude billing refusal") != tc.billing {
				t.Fatalf("billing=%v error=%v", tc.billing, err)
			}
		})
	}
}
