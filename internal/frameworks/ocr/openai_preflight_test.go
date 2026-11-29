package ocr

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestOpenAIPreflight(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name               string
		status             int
		org, project, body string
		billing            bool
		ok                 bool
	}{
		{"success", 200, "org", "project", `{"id":"gpt-6-astra"}`, false, true},
		{"no project header", 200, "org", "", `{"id":"gpt-6-astra"}`, false, true},
		{"wrong org", 200, "wrong", "project", `{"id":"gpt-6-astra"}`, false, false},
		{"duplicate org", 200, "org", "project", `{"id":"gpt-6-astra"}`, false, false},
		{"duplicate project", 200, "org", "project", `{"id":"gpt-6-astra"}`, false, false},
		{"wrong project", 200, "org", "wrong", `{"id":"gpt-6-astra"}`, false, false},
		{"wrong model", 200, "org", "project", `{"id":"wrong"}`, false, false},
		{"non-200", 401, "org", "project", `{}`, false, false},
		{"billing", 429, "org", "project", `{"error":{"code":"credit_balance_exhausted"}}`, true, false},
		{"organization spend", 429, "org", "project", `{"error":{"code":"organization_spend_limit_exceeded"}}`, true, false},
		{"project spend", 429, "org", "project", `{"error":{"code":"project_spend_limit_exceeded"}}`, true, false},
		{"organization usage", 429, "org", "project", `{"error":{"code":"organization_usage_limit_exceeded"}}`, true, false},
		{"quota alone", 429, "org", "project", `{"error":{"type":"insufficient_quota"}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
				return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "c", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
			}, credentials: func() ([]byte, error) {
				return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
			}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.String() != "https://api.openai.com/v1/models/gpt-6-astra" || r.Body != nil || r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get("OpenAI-Organization") != "org" || r.Header.Get("OpenAI-Project") != "project" {
					t.Errorf("unexpected request: %+v", r)
				}
				h := http.Header{}
				h.Add("OpenAI-Organization", tc.org)
				if tc.project != "" {
					h.Add("OpenAI-Project", tc.project)
				}
				if tc.name == "duplicate org" {
					h.Add("OpenAI-Organization", tc.org)
				}
				if tc.name == "duplicate project" {
					h.Add("OpenAI-Project", tc.project)
				}
				return &http.Response{StatusCode: tc.status, Header: h, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			})}}
			err := c.openaiPreflight(context.Background(), "synthetic")
			if (err == nil) != tc.ok || errors.Is(err, errOpenAIBillingRefusal) != tc.billing {
				t.Fatalf("error=%v", err)
			}
			if tc.billing {
				var reason *openaiBillingRefusal
				if !errors.As(err, &reason) || !strings.Contains(tc.body, `"code":"`+reason.Code+`"`) {
					t.Fatalf("wrong billing reason: %v", err)
				}
			}
		})
	}
}

func TestOpenAIBodylessGate(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"identity", "expiry", "audit", "other operation", "other method", "other endpoint"} {
		t.Run(change, func(t *testing.T) {
			now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
			profile := Profile{OrganizationID: "org", ProjectID: "project"}
			calls := 0
			c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
				return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "c", WorkspaceID: "w"}, "openai-frameworks-standard": profile}, nil
			}, credentials: func() ([]byte, error) {
				return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
			}, now: func() time.Time { return now }, http: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("unexpected transport") })}}
			snapshot, err := c.checkLocal()
			if err != nil {
				t.Fatal(err)
			}
			op := "openai_preflight"
			switch change {
			case "identity":
				profile.ProjectID = "other"
			case "expiry":
				now = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
			case "audit":
				c.requireAudit = true
			case "other operation":
				op = "preflight"
			}
			method, endpoint := http.MethodGet, "https://api.openai.com/v1/models/gpt-6-astra"
			if change == "other method" {
				method = http.MethodPost
			}
			if change == "other endpoint" {
				endpoint = "https://api.openai.com/v1/responses"
			}
			req, _ := http.NewRequestWithContext(context.Background(), method, endpoint, nil)
			_, err = c.send(req, snapshot, op)
			if err == nil || calls != 0 {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}
