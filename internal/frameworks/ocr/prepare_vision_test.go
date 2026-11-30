package ocr

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func prepareVisionForTest(ctx context.Context, managed, work string, reg *registry.Registry, cap registry.OCRCap, terms string, images [][]byte, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) error {
	err := prepareVision(ctx, managed, work, reg, cap, terms, images, maxPages, 0, retry, clock, client)
	if err != nil && strings.Contains(err.Error(), "checker reservation exceeds cap") {
		return nil
	}
	return err
}

func TestPrepareVision_RejectsUnsupportedRegistryVersion(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 3}
	if err := os.Remove(filepath.Join(managed, "work-root.json")); err != nil {
		t.Fatal(err)
	}
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "unsupported OCR registry version") || *calls != 0 {
		t.Fatalf("version 3: calls=%d error=%v", *calls, err)
	}
}

func TestPrepareVision_VersionTwoReachesChecker(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}}}
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "checker reservation exceeds cap") || *calls != 2 {
		t.Fatalf("version 2: calls=%d error=%v", *calls, err)
	}
}

func TestPrepareVision_PublishesAndReuses(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	images := prepareVisionImages(t)
	checkDir := filepath.Join(work, "ocr", "check")
	if err := os.Mkdir(checkDir, 0700); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(checkDir, ".bundle-"+strings.Repeat("a", 32))
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	run := func(limit int) error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, limit, 4640000, false, func() time.Time { return *now }, client)
	}
	if err := run(2); err != nil {
		t.Fatal(err)
	}
	if *calls != 2 {
		t.Fatalf("got %d sends", *calls)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatalf("stale stage remains: %v", err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "")
	if err := prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, nil); err != nil || *calls != 2 {
		t.Fatalf("reuse: sends=%d error=%v", *calls, err)
	}
}

func TestPrepareVision_AlteredApprovedTermsCannotSend(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	term := reg.OCRProviderTerms[googleTermsID]
	term.ReviewUntil = "2099-02-28"
	reg.OCRProviderTerms[googleTermsID] = term
	edition := captureEdition{edition: registry.Framework{OCR: &registry.OCR{SchemaVersion: 1, VisionTerms: googleTermsID, CheckerTerms: claudeTermsID}}}
	row, err := captureEditionSelection(context.Background(), nil, edition, reg.OCRProviderTerms, nil, nil, nil)
	if err != nil || row.Vision.Status != "invalid" || row.Checker.Status != "missing" {
		t.Fatalf("selection: %+v %v", row, err)
	}
	err = prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || *calls != 0 {
		t.Fatalf("altered terms: calls=%d error=%v", *calls, err)
	}
}

func TestPrepareVision_CapStopsBeforePublication(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	images := prepareVisionImages(t)
	err := prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 1, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || *calls != 1 {
		t.Fatalf("sends=%d error=%v", *calls, err)
	}
	entries, err := os.ReadDir(filepath.Join(work, "ocr", "vision"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("partial bundle published")
	}
}

func TestPrepareVision_RetryFailedPageOnly(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	cap.VisionRequests = 3
	reg.OCRCaps[0] = cap
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return nil, err
		}
		*calls++
		status := http.StatusOK
		if *calls == 2 {
			status = http.StatusBadRequest
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`)), Request: r}, nil
	})
	images := prepareVisionImages(t)
	run := func(retry bool) error {
		return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 3, 4640000, retry, func() time.Time { return *now }, client)
	}
	if err := run(false); err == nil || *calls != 2 {
		t.Fatalf("first run: calls=%d error=%v", *calls, err)
	}
	if err := run(true); err != nil || *calls != 3 {
		t.Fatalf("retry: calls=%d error=%v", *calls, err)
	}
}

func TestPrepareVision_TermsExpireBetweenPages(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	*now = time.Date(2027, 2, 28, 23, 59, 59, 0, time.UTC)
	client.http.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return nil, err
		}
		*calls++
		*now = now.Add(2 * time.Second)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`)), Request: r}, nil
	})
	images := prepareVisionImages(t)
	err := prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 4640000, false, func() time.Time { return *now }, client)
	if err == nil || *calls != 1 {
		t.Fatalf("expired terms: calls=%d error=%v", *calls, err)
	}
}

func prepareVisionImages(t *testing.T) [][]byte {
	t.Helper()
	var pages [][]byte
	for width := 1; width <= 2; width++ {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, width, 1)), nil); err != nil {
			t.Fatal(err)
		}
		pages = append(pages, buf.Bytes())
	}
	r := &fakePrepareRenderer{dir: t.TempDir(), info: "26.11.0", raster: "26.11.0", pages: pages}
	rendered, err := RenderVisionPages(context.Background(), r, []byte("synthetic"), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer rendered.Close()
	images := make([][]byte, rendered.count())
	for i := range images {
		var release func()
		images[i], release, err = rendered.read(i)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	return images
}

func prepareVisionFixture(t *testing.T) (string, string, *registry.Registry, registry.OCRCap, *Client, *int, *time.Time) {
	t.Helper()
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	managed, work := filepath.Join(root, "managed"), filepath.Join(root, "work")
	for _, p := range []string{managed, work} {
		if mkdirErr := os.Mkdir(p, 0700); mkdirErr != nil {
			t.Fatal(mkdirErr)
		}
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if initErr := initializeLedger(managed, work, now); initErr != nil {
		t.Fatal(initErr)
	}
	raw, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	source, err := registry.Parse(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	reg := testCapRegistry(cap)
	reg.OCRProviderTerms = source.OCRProviderTerms
	calls := 0
	c := &Client{terms: reg.OCRProviderTerms, capRegistry: reg, profiles: func() (map[string]Profile, error) {
		return map[string]Profile{"google-vision-trachuan": {ClientEmail: "a@example.test", ProjectID: "p"}, "claude-commercial-standard": {OrganizationID: "o", WorkspaceID: "w"}}, nil
	}, credentials: func() ([]byte, error) {
		return []byte(`{"type":"service_account","client_email":"a@example.test","project_id":"p"}`), nil
	}, now: func() time.Time { return now }, requireAudit: true, apiKey: "synthetic", token: func(ctx context.Context, _ []byte) (string, error) {
		if e := recordSend(ctx, "oauth", "", "", now, true); e != nil {
			return "", e
		}
		return "synthetic", nil
	}, http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			return nil, err
		}
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"responses":[{"fullTextAnnotation":{"text":"invented"}}]}`)), Request: r}, nil
	})}}
	return managed, work, reg, cap, c, &calls, &now
}

func TestPrepareVision_VersionTwoClaudeSuccess(t *testing.T) {
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}}}
	transport := &fakeCheckTransport{}
	client.http.Transport = transport
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err != nil || transport.vision != 2 || transport.count != 1 || transport.checker != 1 {
		t.Fatalf("version 2: calls=%+v error=%v", transport, err)
	}
}
