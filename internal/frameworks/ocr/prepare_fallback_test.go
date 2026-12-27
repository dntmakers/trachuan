package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestPrepareCheck_ClaudeBillingFallbackOpenAI(t *testing.T) {
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{
		{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID},
		{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID},
	}}
	activation := activationFixture(t)
	activation.PageCount = 2
	if _, err := writeOpenAIActivation(work, activation); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "synthetic")
	client.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project"}}, nil
	}
	fixture, err := os.ReadFile("testdata/claude-credit-refusal.json")
	if err != nil {
		t.Fatal(err)
	}
	calls := &fakeCheckTransport{}
	openAI := 0
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.anthropic.com" {
			_, _ = io.Copy(io.Discard, r.Body)
			return &http.Response{StatusCode: 400, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(string(fixture))), Request: r}, nil
		}
		if r.URL.Host == "api.openai.com" {
			openAI++
			response := `{"id":"gpt-6-astra"}`
			if r.Method == http.MethodPost {
				_, _ = io.Copy(io.Discard, r.Body)
				response = settlementResponse("completed", 10, 5)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": {"org"}}, Body: io.NopCloser(strings.NewReader(response)), Request: r}, nil
		}
		return calls.RoundTrip(r)
	})
	err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err != nil || openAI != 2 {
		t.Fatalf("fallback: openai=%d error=%v", openAI, err)
	}
	bundles, err := filepath.Glob(filepath.Join(work, "ocr", "check", "*"))
	if err != nil || len(bundles) != 1 {
		t.Fatalf("check bundles: %v, %v", bundles, err)
	}
	if removeErr := os.RemoveAll(bundles[0]); removeErr != nil {
		t.Fatal(removeErr)
	}
	client.http.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected provider request during recovery")
		return nil, errors.New("unexpected request")
	})
	if recoverErr := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client); recoverErr != nil {
		t.Fatalf("recover OpenAI success: %v", recoverErr)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	var refusal, switched string
	for _, record := range l.records {
		if record.Kind == "not_sent" && record.Reason == "claude_credit_balance" {
			data, marshalErr := json.Marshal(record)
			if marshalErr != nil {
				t.Fatal(marshalErr)
			}
			refusal = hashLine(data)
		}
		if record.Kind == "openai" {
			switched = record.SwitchedAfterSHA256
		}
	}
	if refusal == "" || switched != refusal {
		t.Fatalf("switch binding: refusal=%s switched=%s", refusal, switched)
	}
}

func TestPrepareCheck_OpenAIMissingActivationStopsBeforeRequest(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}}
	f := &fakeCheckTransport{}
	client.http.Transport = f
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || f.vision != 2 || f.preflight != 0 || f.count != 0 || f.checker != 0 {
		t.Fatalf("missing activation: calls=%+v error=%v", f, err)
	}
}

func TestPrepareCheck_ClaudeBillingWithoutFallbackStops(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}}}
	fixture, err := os.ReadFile("testdata/claude-credit-refusal.json")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeCheckTransport{}
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.anthropic.com" {
			return f.RoundTrip(r)
		}
		_, _ = io.Copy(io.Discard, r.Body)
		return &http.Response{StatusCode: 400, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(string(fixture))), Request: r}, nil
	})
	err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "all checker providers refused billing") {
		t.Fatalf("billing without fallback: %v", err)
	}
}

func TestPrepareCheck_ClaudeSuccessDoesNotLoadOpenAIProfile(t *testing.T) {
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}, {CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}}
	load := client.profiles
	client.profileMode = func(openAI bool) (map[string]Profile, error) {
		if openAI {
			t.Error("read OpenAI profile")
		}
		return load()
	}
	t.Setenv("OPENAI_API_KEY", "")
	f := &fakeCheckTransport{}
	client.http.Transport = f
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err != nil || f.checker != 1 {
		t.Fatalf("Claude success: calls=%+v error=%v", f, err)
	}
}

func TestPrepareCheck_GeneratingRefusalStopsFallback(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}, {CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}}
	f := &fakeCheckTransport{}
	posts := 0
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.openai.com" {
			posts++
			return nil, errors.New("unexpected OpenAI call")
		}
		if r.URL.Path == "/v1/messages" {
			_, _ = io.Copy(io.Discard, r.Body)
			return &http.Response{StatusCode: 429, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(`{"type":"error"}`)), Request: r}, nil
		}
		return f.RoundTrip(r)
	})
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || posts != 0 {
		t.Fatalf("generating refusal: OpenAI calls=%d error=%v", posts, err)
	}
}

func TestPrepareOpenAI_RejectsChangedIdentityBeforePost(t *testing.T) {
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}}
	activation := activationFixture(t)
	activation.PageCount = 2
	if _, err := writeOpenAIActivation(work, activation); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENAI_API_KEY", "key-B")
	client.profiles = func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: "project-B"}}, nil
	}
	f := &fakeCheckTransport{}
	posts := 0
	calls := 0
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.openai.com" {
			return f.RoundTrip(r)
		}
		calls++
		if r.Method == http.MethodPost {
			posts++
			_, _ = io.Copy(io.Discard, r.Body)
		}
		response := `{"id":"gpt-6-astra"}`
		if r.Method == http.MethodPost {
			response = settlementResponse("completed", 10, 5)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": {"org"}}, Body: io.NopCloser(strings.NewReader(response)), Request: r}, nil
	})
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || calls != 0 || posts != 0 {
		t.Fatalf("changed identity: calls=%d posts=%d error=%v", calls, posts, err)
	}
}

func TestPrepareOpenAI_SelectsIdentityBeforeBudget(t *testing.T) {
	for _, project := range []string{"project", "project-B"} {
		t.Run(project, func(t *testing.T) {
			managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
			reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "gpt-6-astra/high/framework-ocr-check-2", CheckerTerms: openAITermsID}}}
			a := activationFixture(t)
			a.PageCount = 2
			a.FramingInputTokens = 50000
			b := activationFixture(t)
			b.PageCount = 2
			b.IdentitySHA256 = hashLine([]byte(`{"organization_id":"org","project_id":"project-B"}`))
			_, bDigest, err := encodeOpenAIActivation(b)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; ; i++ {
				a.FramingRequestSHA256 = hashLine([]byte(fmt.Sprint(i)))
				_, digest, e := encodeOpenAIActivation(a)
				if e != nil {
					t.Fatal(e)
				}
				if digest < bDigest {
					break
				}
			}
			for _, record := range []openAIActivation{a, b} {
				if _, writeErr := writeOpenAIActivation(work, record); writeErr != nil {
					t.Fatal(writeErr)
				}
			}
			t.Setenv("OPENAI_API_KEY", "synthetic")
			client.profiles = func() (map[string]Profile, error) {
				return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}, "openai-frameworks-standard": {OrganizationID: "org", ProjectID: project}}, nil
			}
			f := &fakeCheckTransport{}
			calls := 0
			client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "api.openai.com" {
					return f.RoundTrip(r)
				}
				calls++
				response := `{"id":"gpt-6-astra"}`
				if r.Method == http.MethodPost {
					_, _ = io.Copy(io.Discard, r.Body)
					response = settlementResponse("completed", 10, 5)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Openai-Organization": {"org"}}, Body: io.NopCloser(strings.NewReader(response)), Request: r}, nil
			})
			err = prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 2500000, false, func() time.Time { return *now }, client)
			if project == "project-B" && (err != nil || calls != 2) {
				t.Fatalf("B: calls=%d error=%v", calls, err)
			}
			if project == "project" && (err == nil || calls != 0) {
				t.Fatalf("A: calls=%d error=%v", calls, err)
			}
		})
	}
}
