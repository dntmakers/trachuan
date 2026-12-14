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

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestOpenAIPreflight(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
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
		{"billing short length", 429, "org", "project", `{"error":{"code":"credit_balance_exhausted"}}`, false, false},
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
				response := &http.Response{StatusCode: tc.status, Header: h, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}
				if tc.name == "billing short length" {
					response.ContentLength = int64(len(tc.body) + 1)
				}
				return response, nil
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
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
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

func TestOpenAIPreflight_AuditedBodyless(t *testing.T) {
	managed, work, _, cap, c, _, now := prepareVisionFixture(t)
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	c.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}
	c.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": []string{"org"}}, Body: io.NopCloser(strings.NewReader(`{"id":"gpt-6-astra"}`)), Request: r}, nil
	})}
	ctx := withCheckerScope(context.Background(), l, cap, "", strings.Repeat("b", 64), strings.Repeat("c", 64))
	if err = c.openaiPreflight(ctx, "synthetic"); err != nil {
		t.Fatal(err)
	}
	if len(l.records) != 3 || l.records[1].Kind != "send" || l.records[1].Operation != "preflight" || l.records[1].TermsID != openAITermsID || l.records[2].Kind != "preflight_ok" || l.records[2].Parent != l.records[1].ID {
		t.Fatalf("unexpected preflight records: %+v", l.records)
	}
}

func TestOpenAIPreflight_IdentityMismatchCannotAuthorize(t *testing.T) {
	managed, work, _, cap, c, _, now := prepareVisionFixture(t)
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	c.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}
	c.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": []string{"wrong"}}, Body: io.NopCloser(strings.NewReader(`{"id":"gpt-6-astra"}`)), Request: r}, nil
	})}
	ctx := withCheckerScope(context.Background(), l, cap, "", strings.Repeat("b", 64), strings.Repeat("c", 64))
	if err = c.openaiPreflight(ctx, "synthetic"); err == nil || len(l.records) != 2 {
		t.Fatalf("identity mismatch: err=%v records=%d", err, len(l.records))
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if len(l.records) != 2 {
		t.Fatalf("unexpected recovery records: %+v", l.records)
	}
}

func TestOpenAIPreflight_RecordsBillingRefusal(t *testing.T) {
	managed, work, _, cap, c, _, now := prepareVisionFixture(t)
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	c.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}
	c.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Header: http.Header{"Openai-Organization": {"org"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"credit_balance_exhausted"}}`)), Request: r}, nil
	})}
	ctx := withCheckerScope(context.Background(), l, cap, "", strings.Repeat("b", 64), strings.Repeat("c", 64))
	err = c.openaiPreflight(ctx, "synthetic")
	if !errors.Is(err, errOpenAIBillingRefusal) || len(l.records) != 3 {
		t.Fatalf("error=%v records=%+v", err, l.records)
	}
	refusal := l.records[2]
	if refusal.Kind != "not_sent" || refusal.Parent != l.records[1].ID || refusal.Reason != "credit_balance_exhausted" || refusal.ID != "" {
		t.Fatalf("refusal=%+v", refusal)
	}
}

func TestPreflight_SwitchCarriesRefusal(t *testing.T) {
	managed, work, _, cap, c, _, now := prepareVisionFixture(t)
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	c.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}
	fixture, err := os.ReadFile("testdata/claude-credit-refusal.json")
	if err != nil {
		t.Fatal(err)
	}
	c.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			_, _ = io.ReadAll(r.Body)
			return &http.Response{StatusCode: 400, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(string(fixture))), Request: r}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": {"org"}}, Body: io.NopCloser(strings.NewReader(`{"id":"gpt-6-astra"}`)), Request: r}, nil
	})}
	ctx := withCheckerScope(context.Background(), l, cap, "", strings.Repeat("b", 64), strings.Repeat("c", 64))
	if err = c.Preflight(ctx); !errors.Is(err, errClaudeBillingRefusal) {
		t.Fatalf("Claude refusal: %v", err)
	}
	digest := l.head
	if err = c.openaiPreflight(ctx, "synthetic"); err != nil {
		t.Fatalf("alternate preflight: %v", err)
	}
	n := len(l.records)
	if l.records[n-2].SwitchedAfterSHA256 != digest || l.records[n-1].SwitchedAfterSHA256 != digest {
		t.Fatal("missing switch binding")
	}
}
