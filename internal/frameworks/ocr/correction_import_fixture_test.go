package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
	"gopkg.in/yaml.v3"
)

type correctionFixture struct {
	l          *ledger
	work       string
	reg        *registry.Registry
	opts       AgentExportOptions
	vision     bundleContents
	visionKey  string
	source     string
	pdf        []byte
	jpegs      [][]byte
	code       string
	version    string
	t0         time.Time
	sourceAt   time.Time
	agentTerms registry.OCRTerms
}

func correctionJPEG(t *testing.T, width int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, width, 1)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func newCorrectionFixture(t *testing.T, texts []string, findingPages []int) *correctionFixture {
	t.Helper()
	return newCorrectionFixtureKind(t, texts, findingPages, "date")
}

func fixtureVisionTerms() registry.OCRTerms {
	return registry.OCRTerms{Provider: "google-vision", AccountProfile: "google-vision-trachuan", Operations: []registry.OCROperation{{Origin: "https://vision.googleapis.com", Method: "POST", Path: "/v1/images:annotate"}}, Payload: "synthetic", TrainingUse: "none", Retention: "synthetic", Exceptions: "synthetic", TermsURLs: []string{"https://cloud.google.com/vision"}, ReadOn: "2026-11-27", ApprovedOn: "2026-11-28", ReviewUntil: "2026-12-01"}
}

type fixtureEdition struct {
	vision    bundleContents
	visionKey string
	source    string
}

func newCorrectionFixtureKind(t *testing.T, texts []string, findingPages []int, kind string) *correctionFixture {
	t.Helper()
	s, work, v, files := testBundleStore(t)
	f := &correctionFixture{l: s.ledger, work: work, code: v.Code, version: v.Version, t0: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), pdf: agentSyntheticPDF()}
	f.sourceAt = f.t0.Add(time.Hour)
	for i := range texts {
		f.jpegs = append(f.jpegs, correctionJPEG(t, i+1))
	}
	rawRegistry, err := os.ReadFile("../../../sources/frameworks.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sourceRegistry, err := registry.ParseWithTable(bytes.NewReader(rawRegistry), parse.Default())
	if err != nil {
		t.Fatal(err)
	}
	f.agentTerms = sourceRegistry.OCRProviderTerms[agentTermsID]
	delete(files, "images/1.jpg")
	e := f.publishEdition(t, s, v, files, texts, strings.Repeat("5", 32), kind, findingPages)
	f.vision, f.visionKey, f.source = e.vision, e.visionKey, e.source
	visionTerms := fixtureVisionTerms()
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: v.Code, Version: v.Version, Name: "Synthetic", Publisher: "Example", Language: "en", Access: "licensed", Ordinal: 1, CitationScheme: "shared", Aliases: []string{"Synthetic Standard"}, OCR: &registry.OCR{SchemaVersion: 3, Source: "source.pdf", VisionRecipe: "vision-ocr/builtin-latest/framework-ocr-vision-1", VisionTerms: f.vision.Vision.TermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: agentRecipeID, CheckerTerms: agentTermsID}}, Correction: &registry.OCRCorrection{Recipe: correctionRecipeID, Terms: correctionTermsID, Checkers: []registry.OCRChecker{{CheckerRecipe: "agent-sol/framework-ocr-check-corrected-1", CheckerTerms: correctionTermsID}}}}, Files: []registry.File{{Path: "source.pdf", Format: "pdf", Role: "guide", SHA256: f.vision.Vision.PDFSHA256, Size: int64(len(f.pdf))}}}}, OCRProviderTerms: map[string]registry.OCRTerms{f.vision.Vision.TermsID: visionTerms, agentTermsID: f.agentTerms, correctionTermsID: sourceRegistry.OCRProviderTerms[correctionTermsID]}}
	encoded, err := yaml.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if f.reg, err = registry.ParseWithTable(bytes.NewReader(encoded), parse.Default()); err != nil {
		t.Fatalf("synthetic registry: %v", err)
	}
	layout := make([]string, len(texts))
	f.opts = AgentExportOptions{ReadPDF: func(registry.File) ([]byte, error) { return f.pdf, nil }, Count: func(context.Context, []byte) (int, error) { return len(texts), nil }, Layout: func(context.Context, []byte) ([]string, error) { return layout, nil }, Renderer: &fakePrepareRenderer{dir: t.TempDir(), info: "26.12.0", raster: "26.12.0", pages: f.jpegs}}
	if err = os.Mkdir(filepath.Join(work, "ocr", "handoff"), 0700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *correctionFixture) publishEdition(t *testing.T, s *ledgerSequence, v visionManifest, files map[string][]byte, texts []string, run, kind string, findingPages []int) fixtureEdition {
	t.Helper()
	l := s.ledger
	rows := make([]bundlePage, len(texts))
	v.Images = make([]fileReference, len(texts))
	for i, text := range texts {
		files["images/"+strconv.Itoa(i+1)+".jpg"] = f.jpegs[i]
		v.Images[i] = fileReference{SHA256: hashLine(f.jpegs[i]), Size: int64(len(f.jpegs[i]))}
		rows[i] = bundlePage{Page: i + 1, Text: text, ImageSHA256: v.Images[i].SHA256}
	}
	pageData, _, err := encodeBundlePages(rows)
	if err != nil {
		t.Fatal(err)
	}
	files["pages.jsonl"] = pageData
	v.Pages = fileReference{SHA256: hashLine(pageData), Size: int64(len(pageData))}
	v.PDFSHA256 = hashLine(f.pdf)
	visionRecipe, visionDigest, err := encodeVisionRecipe()
	if err != nil {
		t.Fatal(err)
	}
	v.Recipe = fileReference{SHA256: visionDigest, Size: int64(len(visionRecipe))}
	files["recipe.json"] = visionRecipe
	visionTermsBytes, err := json.Marshal(fixtureVisionTerms())
	if err != nil {
		t.Fatal(err)
	}
	v.TermsID, v.TermsSHA256 = "vision-terms", hashLine(visionTermsBytes)
	var e fixtureEdition
	e.visionKey, err = (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest()
	if err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: v.Code, Version: v.Version, SourceSHA256: v.PDFSHA256, ApprovedOn: "2026-11-28", VisionRequests: len(texts), ClaudeUSD: "4.64"}
	for i, text := range texts {
		id, beginErr := testBegin(l, "vision", cap, v.TermsID, v.TermsSHA256, f.t0, 4_640_000, pageIdentity{Bundle: e.visionKey, Page: i + 1, Image: v.Images[i].SHA256})
		if beginErr != nil {
			t.Fatal(beginErr)
		}
		if err = testPaidSend(withLedgerScope(context.Background(), l, cap, id), "vision", v.TermsID, v.TermsSHA256, f.t0); err != nil {
			t.Fatal(err)
		}
		attempts, attemptsErr := l.attempts()
		if attemptsErr != nil {
			t.Fatal(attemptsErr)
		}
		if err = savePage(l, attempts[id].record, text, f.t0); err != nil {
			t.Fatal(err)
		}
	}
	head, err := json.Marshal(l.records[len(l.records)-1])
	if err != nil {
		t.Fatal(err)
	}
	v.Ledger = ledgerPrefix{LedgerID: l.id, Sequence: int64(len(l.records) - 1), SHA256: hashLine(head)}
	if files["manifest.json"], _, err = encodeVisionManifest(v); err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("vision", e.visionKey, files); err != nil {
		t.Fatal(err)
	}
	if e.vision, err = readBundle(f.work, "vision", e.visionKey); err != nil {
		t.Fatal(err)
	}
	e.source = f.sourceCheck(t, s, e, run, kind, findingPages)
	return e
}

func (f *correctionFixture) sourceCheck(t *testing.T, s *ledgerSequence, e fixtureEdition, run, kind string, findingPages []int) string {
	t.Helper()
	digest, ok := captureTerm(map[string]registry.OCRTerms{agentTermsID: f.agentTerms}, agentTermsID, "coding-agents")
	if !ok {
		t.Fatal("invalid agent terms")
	}
	_, recipe, err := encodeAgentCheckerRecipe()
	if err != nil {
		t.Fatal(err)
	}
	batches, _, err := encodeAgentBatches(run, e.vision, recipe, agentTermsID, digest)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(run, e.visionKey, e.vision, batches); err != nil {
		t.Fatal(err)
	}
	var parsed agentBatches
	if err = json.Unmarshal(batches, &parsed); err != nil {
		t.Fatal(err)
	}
	marked := map[int]bool{}
	for _, page := range findingPages {
		marked[page] = true
	}
	root := filepath.Join(f.work, "ocr", "agent", run)
	var receipts []byte
	for i, batch := range parsed.Batches {
		var coverage, findings []string
		for j, page := range batch.Pages {
			coverage = append(coverage, `{"page":`+strconv.Itoa(j+1)+`,"readable":true,"missing_text":false}`)
			if marked[page.PhysicalPage] {
				findings = append(findings, `{"page":`+strconv.Itoa(j+1)+`,"kind":"`+kind+`","ocr":"7","pdf":"8","note":"synthetic","affects_structure":"not_applicable"}`)
			}
		}
		reply := []byte(`{"wrong_document":false,"coverage":[` + strings.Join(coverage, ",") + `],"findings":[` + strings.Join(findings, ",") + `]}`)
		if err = os.WriteFile(filepath.Join(root, "batches", strconv.Itoa(i+1), "reply.json"), reply, 0600); err != nil {
			t.Fatal(err)
		}
		line, e := json.Marshal(agentReceipt{Batch: i + 1, ModelID: "source-model", SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: f.t0.Format(time.RFC3339Nano)})
		if e != nil {
			t.Fatal(e)
		}
		receipts = append(append(receipts, line...), '\n')
	}
	if err = os.WriteFile(filepath.Join(root, "receipts.jsonl"), receipts, 0600); err != nil {
		t.Fatal(err)
	}
	output, err := importAgentVerified(f.l, run, e.visionKey, e.vision, digest, f.t0.AddDate(0, 0, -1), f.t0.AddDate(0, 0, 1), func() time.Time { return f.sourceAt })
	if err != nil {
		t.Fatal(err)
	}
	path, err := agentBundlePath(f.l, *agentCompletion(f.l, output.Key))
	if err != nil {
		t.Fatal(err)
	}
	check, err := readBundleDirectory(path, "check")
	if err != nil {
		t.Fatal(err)
	}
	return hashLine(check.Manifest)
}

func (f *correctionFixture) export(t *testing.T) string {
	t.Helper()
	handoff := strings.Repeat("6", 32)
	request, err := json.Marshal(correctionRequest{1, f.code, f.version, "correction", f.source})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.work, "ocr", "handoff", handoff+".json"), request, 0600); err != nil {
		t.Fatal(err)
	}
	run, _, err := exportCorrectionLocked(context.Background(), f.l, f.reg, f.code, f.version, handoff, f.opts, f.sourceAt)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (f *correctionFixture) batches(t *testing.T, run string) (correctionBatches, []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.work, "ocr", "correction", run, "batches.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed correctionBatches
	if err = json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed, raw
}

func (f *correctionFixture) findings(t *testing.T, run string, batch int) []correctionFinding {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.work, "ocr", "correction", run, "batches", strconv.Itoa(batch), "findings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var findings []correctionFinding
	if err = json.Unmarshal(raw, &findings); err != nil {
		t.Fatal(err)
	}
	return findings
}

func (f *correctionFixture) edits(t *testing.T, run string, batch int, before, after string) string {
	t.Helper()
	var edits []string
	for _, finding := range f.findings(t, run, batch) {
		edits = append(edits, `{"page":`+strconv.Itoa(finding.Page)+`,"finding_sha256":"`+finding.FindingSHA256+`","before":"`+before+`","after":"`+after+`","anchor_side":"none","anchor":""}`)
	}
	return strings.Join(edits, ",")
}

func (f *correctionFixture) reply(t *testing.T, run, bindingRun, operation string, batch int, edits string) []byte {
	t.Helper()
	_, raw := f.batches(t, run)
	binding, err := encodeCorrectionBinding(bindingRun, raw, batch)
	if err != nil {
		t.Fatal(err)
	}
	if operation != "correction" {
		binding = bytes.Replace(binding, []byte(`"correction"`), []byte(`"`+operation+`"`), 1)
	}
	return []byte(`{"binding":` + string(binding) + `,"edits":[` + edits + `]}`)
}

type correctionReceipt struct {
	model string
	at    time.Time
}

func (f *correctionFixture) write(t *testing.T, run string, replies [][]byte, receipts []correctionReceipt) {
	t.Helper()
	root := filepath.Join(f.work, "ocr", "correction", run)
	var lines []byte
	for i, reply := range replies {
		if err := os.WriteFile(filepath.Join(root, "batches", strconv.Itoa(i+1), "reply.json"), reply, 0600); err != nil {
			t.Fatal(err)
		}
		line, err := json.Marshal(agentReceipt{Batch: i + 1, ModelID: receipts[i].model, SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: receipts[i].at.Format(time.RFC3339Nano)})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(append(lines, line...), '\n')
	}
	if err := os.WriteFile(filepath.Join(root, "receipts.jsonl"), lines, 0600); err != nil {
		t.Fatal(err)
	}
}

func (f *correctionFixture) validRun(t *testing.T) (string, [][]byte) {
	t.Helper()
	run := f.export(t)
	parsed, _ := f.batches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	receipts := make([]correctionReceipt, len(parsed.Batches))
	for i := range parsed.Batches {
		replies[i] = f.reply(t, run, run, "correction", i+1, f.edits(t, run, i+1, "7", "8"))
		receipts[i] = correctionReceipt{"sol-model", f.sourceAt.Add(30 * time.Minute)}
	}
	f.write(t, run, replies, receipts)
	return run, replies
}

func (f *correctionFixture) importAt(run string, at time.Time) (CorrectionImportResult, error) {
	return importCorrectionWithLedger(context.Background(), f.l, f.reg, f.code, f.version, run, f.opts, func() time.Time { return at })
}

func (f *correctionFixture) outcome(t *testing.T, run string) agentHandoff {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.work, "ocr", "handoff-results", run+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var h agentHandoff
	if err = json.Unmarshal(raw, &h); err != nil {
		t.Fatal(err)
	}
	return h
}

func (f *correctionFixture) correctionRecords() []ledgerRecord {
	var records []ledgerRecord
	for _, r := range f.l.records {
		if r.Kind == "ocr_correction" {
			records = append(records, r)
		}
	}
	return records
}

func correctionTexts(count int) []string {
	texts := make([]string, count)
	for i := range texts {
		texts[i] = "Article 7 section " + strings.Repeat("x", i+1)
	}
	return texts
}
