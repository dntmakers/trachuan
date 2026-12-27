package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/pdftext"
)

type memoryVisionPages [][]byte

func (p memoryVisionPages) count() int                         { return len(p) }
func (p memoryVisionPages) read(i int) ([]byte, func(), error) { return p[i], func() {}, nil }
func (p memoryVisionPages) reference(i int) (fileReference, error) {
	return fileReference{SHA256: hashLine(p[i]), Size: int64(len(p[i]))}, nil
}
func (p memoryVisionPages) sourceSHA256() string { return strings.Repeat("a", 64) }

func prepareVision(ctx context.Context, managed, work string, reg *registry.Registry, cap registry.OCRCap, termsID string, images [][]byte, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) error {
	return prepareVisionSource(ctx, managed, work, reg, cap, termsID, memoryVisionPages(images), maxPages, maxUSD, retry, clock, client)
}

func prepareVisionForTest(ctx context.Context, managed, work string, reg *registry.Registry, cap registry.OCRCap, terms string, images [][]byte, maxPages int, maxUSD int64, retry bool, clock func() time.Time, client *Client) error {
	err := prepareVision(ctx, managed, work, reg, cap, terms, images, maxPages, 0, retry, clock, client)
	if err != nil && strings.Contains(err.Error(), "checker reservation exceeds cap") {
		return nil
	}
	return err
}

func TestPrepareVision_HistoricalRecipeCannotSend(t *testing.T) {
	for _, retry := range []bool{false, true} {
		t.Run(fmt.Sprintf("retry=%t", retry), func(t *testing.T) {
			managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
			reg.Frameworks[0].OCR.VisionRecipe = registry.VisionRecipeV1
			err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, retry, func() time.Time { return *now }, client)
			if err == nil || *calls != 0 {
				t.Fatalf("historical recipe: calls=%d error=%v", *calls, err)
			}
			l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			for _, record := range l.records {
				if record.Kind == "vision" {
					t.Fatal("historical recipe debited")
				}
			}
		})
	}
}

func TestPrepareVision_RejectsRegistryIdentityMismatch(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*registry.Registry){
		"unknown recipe":    func(r *registry.Registry) { r.Frameworks[0].OCR.VisionRecipe = "unknown" },
		"missing OCR":       func(r *registry.Registry) { r.Frameworks[0].OCR = nil },
		"wrong source":      func(r *registry.Registry) { r.Frameworks[0].Files[0].SHA256 = strings.Repeat("b", 64) },
		"wrong terms":       func(r *registry.Registry) { r.Frameworks[0].OCR.VisionTerms = "other" },
		"wrong cap":         func(r *registry.Registry) { r.OCRCaps[0].VisionRequests++ },
		"duplicate edition": func(r *registry.Registry) { r.Frameworks = append(r.Frameworks, r.Frameworks[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
			mutate(reg)
			err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
			if err == nil || *calls != 0 {
				t.Fatalf("identity: calls=%d error=%v", *calls, err)
			}
		})
	}
}

func TestPrepareVision_HistoricalPaidEvidenceRestoration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		paid    int
		changed bool
		want    bool
	}{
		{"complete", 2, false, true},
		{"incomplete", 1, false, false},
		{"changed image", 2, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
			reg.Frameworks[0].OCR.VisionRecipe = registry.VisionRecipeV1
			images := prepareVisionImages(t)
			termBytes, err := json.Marshal(reg.OCRProviderTerms[googleTermsID])
			if err != nil {
				t.Fatal(err)
			}
			_, recipeHash, err := encodeVisionRecipeID(registry.VisionRecipeV1)
			if err != nil {
				t.Fatal(err)
			}
			key, err := (visionBundleKey{Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, Recipe: recipeHash, Terms: hashLine(termBytes)}).digest()
			if err != nil {
				t.Fatal(err)
			}
			l, err := openLedgerWithContext(context.Background(), managed, work, func() time.Time { return *now })
			if err != nil {
				t.Fatal(err)
			}
			l.registry = reg
			_, err = runVisionSource(withDebitLimits(context.Background(), 2, 4640000), l, cap, 2, googleTermsID, hashLine(termBytes), key, memoryVisionPages(images[:tc.paid]), func() time.Time { return *now }, client.Recognize, false)
			if err != nil {
				t.Fatal(err)
			}
			if err = l.Close(); err != nil {
				t.Fatal(err)
			}
			if tc.changed {
				images[0] = images[1]
			}
			err = prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, images, 2, 0, false, func() time.Time { return *now }, nil)
			if (err == nil) != tc.want || *calls != tc.paid {
				t.Fatalf("restore: sends=%d error=%v", *calls, err)
			}
			bundlePath := filepath.Join(work, "ocr", "vision", key)
			_, statErr := os.Stat(bundlePath)
			if (statErr == nil) != tc.want {
				t.Fatalf("publication: %v", statErr)
			}
			if !tc.want {
				return
			}
			run := func(pages [][]byte, retry bool) error {
				return prepareVisionForTest(context.Background(), managed, work, reg, cap, googleTermsID, pages, 2, 0, retry, func() time.Time { return *now }, nil)
			}
			if err = run(images, false); err != nil || *calls != tc.paid {
				t.Fatalf("reuse: sends=%d error=%v", *calls, err)
			}
			if err = run(images[:1], true); err == nil || *calls != tc.paid {
				t.Fatalf("changed count: sends=%d error=%v", *calls, err)
			}
			if err = os.WriteFile(filepath.Join(bundlePath, "pages.jsonl"), []byte("broken"), 0600); err != nil {
				t.Fatal(err)
			}
			if err = run(images, true); err != nil || *calls != tc.paid {
				t.Fatalf("repair: sends=%d error=%v", *calls, err)
			}
		})
	}
}

func TestPrepareVision_RejectsUnsupportedRegistryVersion(t *testing.T) {
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 4}
	if err := os.Remove(filepath.Join(managed, "work-root.json")); err != nil {
		t.Fatal(err)
	}
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 0, false, func() time.Time { return *now }, client)
	if err == nil || !strings.Contains(err.Error(), "unsupported OCR registry version") || *calls != 0 {
		t.Fatalf("version 4: calls=%d error=%v", *calls, err)
	}
}

func TestPrepareVision_VersionTwoReachesChecker(t *testing.T) {
	t.Parallel()
	managed, work, reg, cap, client, calls, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}}}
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
	termBytes, err := json.Marshal(reg.OCRProviderTerms[googleTermsID])
	if err != nil {
		t.Fatal(err)
	}
	_, recipeHash, err := encodeVisionRecipeID(registry.CurrentVisionRecipe)
	if err != nil {
		t.Fatal(err)
	}
	key, err := (visionBundleKey{Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, Recipe: recipeHash, Terms: hashLine(termBytes)}).digest()
	if err != nil || filepath.Base(onlyVisionBundle(t, work)) != key {
		t.Fatalf("current recipe key: %v", err)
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
	edition := captureEdition{edition: registry.Framework{OCR: &registry.OCR{SchemaVersion: 1, VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, CheckerTerms: claudeTermsID}}}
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
	t.Parallel()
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
	r := &fakePrepareRenderer{dir: t.TempDir(), info: pdftext.Version, raster: pdftext.Version, pages: pages}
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
	source, err := registry.ParseWithTable(strings.NewReader(string(raw)), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "example", Version: "2025", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 2, ClaudeUSD: "4.64"}
	reg := testCapRegistry(cap)
	reg.Frameworks[0].Files[0].Path = "source.pdf"
	reg.Frameworks[0].Files[0].Role = "guide"
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 1, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}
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
	t.Parallel()
	managed, work, reg, cap, client, _, now := prepareVisionFixture(t)
	reg.Frameworks[0].OCR = &registry.OCR{SchemaVersion: 2, Source: "source.pdf", VisionRecipe: registry.CurrentVisionRecipe, VisionTerms: googleTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1", CheckerTerms: claudeTermsID}}}
	transport := &fakeCheckTransport{}
	client.http.Transport = transport
	err := prepareVision(context.Background(), managed, work, reg, cap, googleTermsID, prepareVisionImages(t), 2, 4640000, false, func() time.Time { return *now }, client)
	if err != nil || transport.vision != 2 || transport.count != 1 || transport.checker != 1 {
		t.Fatalf("version 2: calls=%+v error=%v", transport, err)
	}
}
