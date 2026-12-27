package ocr

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeCheckTransport struct {
	vision, preflight, count, checker int
	fail                              bool
	onVision                          func()
}

func (f *fakeCheckTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	response := `{"input_tokens":123}`
	if r.URL.Host == "vision.googleapis.com" {
		f.vision++
		response = `{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`
		if f.onVision != nil {
			f.onVision()
		}
	} else if r.URL.Path == "/v1/messages" {
		f.checker++
		payload := `{"wrong_document":false,"coverage":[{"page":1,"readable":true,"missing_text":false},{"page":2,"readable":true,"missing_text":false}],"findings":[]}`
		if f.fail {
			payload = `{}`
		}
		response = string(testMessageBytes(payload))
	} else if strings.Contains(string(body), `"type":"image"`) {
		f.count++
	} else {
		f.preflight++
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Anthropic-Organization-Id": {"o"}, "Anthropic-Workspace-Id": {"w"}}, Body: io.NopCloser(strings.NewReader(response)), Request: r}, nil
}

func testMessageBytes(payload string) []byte {
	data, _ := json.Marshal(map[string]any{"stop_reason": "end_turn", "usage": map[string]int{"input_tokens": 123, "output_tokens": 45}, "content": []any{map[string]string{"type": "text", "text": payload}}})
	return data
}

func TestLoadCheckPages_RejectsOversizeBeforeReading(t *testing.T) {
	vision := bundleContents{Pages: make([]bundlePage, 11)}
	vision.Vision.Images = make([]fileReference, 11)
	for i := range vision.Pages {
		vision.Vision.Images[i].Size = maxPageBytes
	}
	_, err := loadCheckPages(t.TempDir(), strings.Repeat("a", 64), vision)
	if err == nil || !strings.Contains(err.Error(), "checker request exceeds limit") {
		t.Fatalf("oversize: %v", err)
	}
}

func TestPrepareCheck_SendsAndResumes(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	f := &fakeCheckTransport{}
	client.http.Transport = f
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err != nil {
		t.Fatalf("first: %v", err)
	}
	checks, err := os.ReadDir(filepath.Join(work, "ocr", "check"))
	if err != nil || len(checks) != 1 {
		t.Fatalf("checks: %v", err)
	}
	manifest, err := os.ReadFile(filepath.Join(work, "ocr", "check", checks[0].Name(), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	queue, err := os.ReadFile(filepath.Join(work, "ocr", "review", hashLine(manifest)+".json"))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := reviewQueue(waiverBinding{Code: cap.Code, Version: cap.Version, PDFSHA256: cap.SourceSHA256, CheckManifestSHA256: hashLine(manifest)}, nil)
	if err != nil || string(queue) != string(expected) {
		t.Fatalf("fresh review queue: %s: %v", queue, err)
	}
	if f.vision != 2 || f.count != 1 || f.checker != 1 || f.preflight != 2 {
		t.Fatalf("calls: %+v", f)
	}
	if err := run(false); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if f.vision != 2 || f.count != 1 || f.checker != 1 || f.preflight != 2 {
		t.Fatalf("resume calls: %+v", f)
	}
}

func TestPrepareCheck_FailureRequiresRetry(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	cap.ClaudeUSD = "10.00"
	reg.OCRCaps[0] = cap
	f := &fakeCheckTransport{fail: true}
	client.http.Transport = f
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 10000000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err == nil || f.checker != 1 {
		t.Fatalf("failure: %+v %v", f, err)
	}
	l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
	if err != nil {
		t.Fatal(err)
	}
	if err = verifyVisionBundle(l, filepath.Base(onlyVisionBundle(t, work)), reg.OCRProviderTerms); err != nil {
		t.Fatal(err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	before := f.preflight + f.count + f.checker + f.vision
	if err := os.WriteFile(filepath.Join(onlyVisionBundle(t, work), "pages.jsonl"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(false); err == nil || f.preflight+f.count+f.checker+f.vision != before {
		t.Fatalf("unapproved retry after Vision repair: %+v %v", f, err)
	}
	if err := run(false); err == nil || f.preflight+f.count+f.checker+f.vision != before {
		t.Fatalf("unapproved retry: %+v %v", f, err)
	}
	if err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, true, func() time.Time { return *now }, client); err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") || f.preflight+f.count+f.checker+f.vision != before {
		t.Fatalf("remaining cap: %+v %v", f, err)
	}
	f.fail = false
	if err := run(true); err != nil || f.count != 2 || f.checker != 2 {
		t.Fatalf("retry: %+v %v", f, err)
	}
}

func TestPrepareCheck_ReservationStopsCalls(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	f := &fakeCheckTransport{}
	client.http.Transport = f
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4639999, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") || f.vision != 2 || f.count != 0 || f.preflight != 0 || f.checker != 0 {
		t.Fatalf("cap: %+v %v", f, err)
	}
}

func TestPrepareCheck_ExpiredTermsStopCalls(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	*now = time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	f := &fakeCheckTransport{}
	f.onVision = func() {
		if f.vision == 2 {
			*now = now.Add(2 * time.Second)
		}
	}
	client.http.Transport = f
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "OCR terms outside approval period") || f.vision != 2 || f.count != 0 || f.preflight != 0 || f.checker != 0 {
		t.Fatalf("terms: %+v %v", f, err)
	}
}
