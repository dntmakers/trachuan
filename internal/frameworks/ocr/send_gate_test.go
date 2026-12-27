package ocr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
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

func TestSendGate_RefusesExpiryAtFinalCheck(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	checks := 0
	var sent int
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time {
		checks++
		if checks >= 3 {
			return time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
		}
		return time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	}, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		data, readErr := io.ReadAll(r.Body)
		sent += len(data)
		return nil, readErr
	})}}
	snapshot, err := c.checkLocal()
	if err != nil {
		t.Fatal(err)
	}
	checks = 0
	req, err := http.NewRequest(http.MethodPost, "https://vision.googleapis.com/v1/images:annotate", strings.NewReader("invented"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.send(req, snapshot, "vision"); err == nil || sent != 0 {
		t.Fatalf("sent=%d error=%v", sent, err)
	}
}

func TestSendGate_ClosesBodyWhenTransportReturnsEarly(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	var guarded io.ReadCloser
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		guarded = r.Body
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
	})}}
	snapshot, err := c.checkLocal()
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, "https://vision.googleapis.com/v1/images:annotate", strings.NewReader("invented"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.send(req, snapshot, "vision")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	body, err := io.ReadAll(guarded)
	if err == nil || len(body) != 0 {
		t.Fatalf("late body bytes=%d error=%v", len(body), err)
	}
}

func TestSendGate_ExpiryDuringDialSendsNoBody(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	var received atomic.Int64
	var clock atomic.Int64
	clock.Store(time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC).Unix())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		received.Add(n)
		w.WriteHeader(http.StatusOK)
	}))
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		clock.Add(2)
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Unix(clock.Load(), 0).UTC() }, http: &http.Client{Transport: transport}}
	snapshot, err := c.checkLocal()
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("invented page"))
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	resp, sendErr := c.send(req, snapshot, "vision")
	if resp != nil {
		_ = resp.Body.Close()
	}
	server.Close()
	if sendErr == nil || received.Load() != 0 {
		t.Fatalf("received=%d error=%v", received.Load(), sendErr)
	}
}

func TestSendGate_ChangedCredentialDuringDialSendsNoBody(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	var received atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := io.Copy(io.Discard, r.Body)
		received.Add(n)
		w.WriteHeader(http.StatusOK)
	}))
	creds := []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"first"}`)
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		creds = []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"second"}`)
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) { return creds, nil }, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, http: &http.Client{Transport: transport}}
	snapshot, err := c.checkLocal()
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, server.URL, strings.NewReader("invented page"))
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	resp, sendErr := c.send(req, snapshot, "vision")
	if resp != nil {
		_ = resp.Body.Close()
	}
	server.Close()
	if sendErr == nil || received.Load() != 0 {
		t.Fatalf("received=%d error=%v", received.Load(), sendErr)
	}
}

func TestSendGate_RequiresLedgerForRealClient(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	sent := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, requireAudit: true, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		data, err := io.ReadAll(r.Body)
		sent += len(data)
		return nil, err
	})}}
	if testErr := c.Preflight(context.Background()); testErr == nil || sent != 0 {
		t.Fatalf("sent=%d error=%v", sent, testErr)
	}
}

func TestSendGate_ZeroLengthReadDoesNotConsumeGate(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	creds := []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"first"}`)
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) { return creds, nil }, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }}
	snapshot, err := c.checkLocal()
	if err != nil {
		t.Fatal(err)
	}
	body := &approvalBody{body: io.NopCloser(strings.NewReader("invented")), client: c, expected: snapshot}
	if n, err := body.Read(nil); n != 0 || err != nil {
		t.Fatalf("zero read n=%d error=%v", n, err)
	}
	creds = []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"second"}`)
	if n, err := body.Read(make([]byte, 20)); n != 0 || err == nil {
		t.Fatalf("changed identity n=%d error=%v", n, err)
	}
}

func TestSendGate_RefusesChangesDuringConnect(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"profile", "credentials", "expiry"} {
		t.Run(change, func(t *testing.T) {
			profiles := map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}
			creds := []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"first"}`)
			now := time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
			calls, sent := 0, 0
			c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
				out := map[string]Profile{}
				for k, v := range profiles {
					out[k] = v
				}
				return out, nil
			}, credentials: func() ([]byte, error) { return creds, nil }, now: func() time.Time { return now }, apiKey: "synthetic", http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 2 {
					switch change {
					case "profile":
						profiles["claude-commercial-standard"] = Profile{OrganizationID: "other", WorkspaceID: "w"}
					case "credentials":
						creds = []byte(`{"type":"service_account","client_email":"a","project_id":"p","private_key":"second"}`)
					case "expiry":
						now = now.Add(2 * time.Second)
					}
				}
				body, readErr := io.ReadAll(r.Body)
				if calls == 2 {
					sent += len(body)
				}
				if readErr != nil {
					return nil, readErr
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(`{"input_tokens":1}`)), Request: r}, nil
			})}}
			if _, testErr := c.CountTokens(context.Background(), []Page{{Image: []byte("invented"), Text: "invented"}}); testErr == nil || calls != 2 || sent != 0 {
				t.Fatalf("calls=%d sent=%d error=%v", calls, sent, testErr)
			}
		})
	}
}

func TestSendGate_SlowResponseKeepsUsage(t *testing.T) {
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	calls := 0
	c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, apiKey: "synthetic", http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if _, ok := r.Context().Deadline(); ok {
			t.Error("approval deadline cuts response")
		}
		if _, testErr := io.ReadAll(r.Body); testErr != nil {
			return nil, testErr
		}
		body := `{"input_tokens":1}`
		if calls == 2 {
			now = now.Add(2 * time.Second)
			body = `{"stop_reason":"end_turn","usage":{"input_tokens":123,"output_tokens":45},"content":[{"type":"text","text":"{\"coverage\":[{\"page\":1}],\"findings\":[]}"}]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}}
	_, usage, err := c.claudeRequest(context.Background(), []Page{{Image: []byte("invented"), Text: "invented"}}, true)
	if err != nil || !usage.Final || usage.Input != 123 || usage.Output != 45 {
		t.Fatalf("usage=%+v error=%v", usage, err)
	}
}

func TestClaudeIdentityCheckedOnPreflightBeforeRefusal(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "synthetic")
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		failureCall int
		check       bool
	}{
		{1, true},
		{2, true},
		{2, false},
	} {
		t.Run(fmt.Sprintf("%d-check-%t", tc.failureCall, tc.check), func(t *testing.T) {
			calls := 0
			c := &Client{terms: reg.OCRProviderTerms, profiles: func() (map[string]Profile, error) {
				return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
			}, credentials: func() ([]byte, error) {
				return []byte(`{"type":"service_account","client_email":"a","project_id":"p"}`), nil
			}, now: func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if _, readErr := io.Copy(io.Discard, r.Body); readErr != nil {
					return nil, readErr
				}
				status := http.StatusOK
				header := http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}
				if calls == tc.failureCall {
					status = http.StatusUnauthorized
					header.Set("Anthropic-Organization-Id", "wrong")
				}
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(`{"input_tokens":1}`)), Request: r}, nil
			})}}
			_, _, err := c.claudeRequest(context.Background(), []Page{{Image: []byte("image"), Text: "text"}}, tc.check)
			if (tc.failureCall == 1 || !tc.check) && (err == nil || err.Error() != "checker identity does not match approved profile") {
				t.Fatalf("error=%v", err)
			}
			if tc.failureCall == 2 && tc.check && !errors.Is(err, errCheckerProviderRefusal) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}
