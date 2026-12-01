package ocr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type correctedFixture struct {
	*correctionFixture
	correction ledgerRecord
	manifest   string
	at         time.Time
}

func newCorrectedFixture(t *testing.T, multipleBatches bool) *correctedFixture {
	t.Helper()
	if multipleBatches {
		return newCorrectedFixtureFor(t, correctionTexts(10), correctionFindingPages())
	}
	return newCorrectedFixtureFor(t, correctionTexts(1), []int{1})
}

func newCorrectedFixtureFor(t *testing.T, texts []string, findingPages []int) *correctedFixture {
	t.Helper()
	f := newCorrectionFixture(t, texts, findingPages)
	run, _ := f.validRun(t)
	if _, err := f.importAt(run, f.sourceAt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	records := f.correctionRecords()
	if len(records) != 1 {
		t.Fatal("missing correction record")
	}
	c := &correctedFixture{correctionFixture: f}
	c.correction, c.manifest, c.at = c.correctionReading(t, records[0])
	return c
}

func (f *correctedFixture) correctionReading(t *testing.T, record ledgerRecord) (ledgerRecord, string, time.Time) {
	t.Helper()
	path, err := agentBundlePath(f.l, record)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := readCorrectedBundleDirectory(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	at, err := utcTime(record.At)
	if err != nil {
		t.Fatal(err)
	}
	return record, hashLine(bundle.manifestBytes), at
}

func (f *correctedFixture) correctionRun(t *testing.T, model string, at time.Time) string {
	t.Helper()
	run := f.export(t)
	parsed, _ := f.batches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	receipts := make([]correctionReceipt, len(parsed.Batches))
	for i := range parsed.Batches {
		replies[i] = f.reply(t, run, run, "correction", i+1, f.edits(t, run, i+1, "7", "8"))
		receipts[i] = correctionReceipt{model, at}
	}
	f.write(t, run, replies, receipts)
	return run
}

func (f *correctedFixture) visionRun(t *testing.T, model string, at time.Time) string {
	t.Helper()
	run, _, err := exportAgentLocked(context.Background(), f.l, f.reg, f.code, f.version, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, at)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := f.checkBatches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	for i, batch := range parsed.Batches {
		replies[i] = []byte(cleanCheckResult(len(batch.Pages)))
	}
	f.writeCheck(t, run, model, replies, at)
	return run
}

func (f *correctedFixture) reopen(t *testing.T, at time.Time) {
	t.Helper()
	managed, work := f.l.lock.path, f.work
	if err := f.l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err := openLedgerAt(managed, work, at)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	f.l = l
}

type failingRenderer struct{ t *testing.T }

func (r failingRenderer) Preflight(context.Context) error {
	r.t.Error("recovery used the renderer")
	return errors.New("renderer used")
}

func (r failingRenderer) Versions(context.Context) (string, string, error) {
	r.t.Error("recovery used the renderer")
	return "", "", errors.New("renderer used")
}

func (r failingRenderer) RenderJPEG(context.Context, []byte, int) ([]string, func(), error) {
	r.t.Error("recovery used the renderer")
	return nil, nil, errors.New("renderer used")
}

func failingOptions(t *testing.T) AgentExportOptions {
	t.Helper()
	return AgentExportOptions{
		ReadPDF: func(registry.File) ([]byte, error) {
			t.Error("recovery read the PDF")
			return nil, errors.New("PDF used")
		},
		Count: func(context.Context, []byte) (int, error) {
			t.Error("recovery counted pages")
			return 0, errors.New("count used")
		},
		Layout: func(context.Context, []byte) ([]string, error) {
			t.Error("recovery read the layout")
			return nil, errors.New("layout used")
		},
		Renderer: failingRenderer{t},
	}
}

func (f *correctedFixture) request(t *testing.T, operation, input string) string {
	t.Helper()
	handoff := hashLine([]byte(operation + input))[:32]
	request, err := json.Marshal(correctionRequest{1, f.code, f.version, operation, input})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(f.work, "ocr", "handoff", handoff+".json"), request, 0600); err != nil {
		t.Fatal(err)
	}
	return handoff
}

func (f *correctedFixture) exportCheck(t *testing.T) string {
	t.Helper()
	run, _, err := exportCorrectedCheckLocked(context.Background(), f.l, f.reg, f.code, f.version, f.request(t, "corrected_check", f.manifest), f.opts, f.at)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (f *correctedFixture) checkBatches(t *testing.T, run string) (agentBatches, []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.work, "ocr", "agent", run, "batches.json"))
	if err != nil {
		t.Fatal(err)
	}
	var parsed agentBatches
	if err = json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed, raw
}

func cleanCheckResult(pages int) string {
	coverage := make([]string, pages)
	for i := range coverage {
		coverage[i] = `{"page":` + strconv.Itoa(i+1) + `,"readable":true,"missing_text":false}`
	}
	return `{"wrong_document":false,"coverage":[` + strings.Join(coverage, ",") + `],"findings":[]}`
}

func (f *correctedFixture) envelope(t *testing.T, run, bindingRun, operation string, batch int, result string) []byte {
	t.Helper()
	_, raw := f.checkBatches(t, run)
	binding, err := encodeReplyBinding(bindingRun, operation, raw, batch)
	if err != nil {
		t.Fatal(err)
	}
	return []byte(`{"binding":` + string(binding) + `,"result":` + result + `}`)
}

func (f *correctedFixture) writeCheck(t *testing.T, run, model string, replies [][]byte, at time.Time) {
	t.Helper()
	root := filepath.Join(f.work, "ocr", "agent", run)
	var lines []byte
	for i, reply := range replies {
		if err := os.WriteFile(filepath.Join(root, "batches", strconv.Itoa(i+1), "reply.json"), reply, 0600); err != nil {
			t.Fatal(err)
		}
		line, err := json.Marshal(agentReceipt{Batch: i + 1, ModelID: model, SHA256: hashLine(reply), Size: int64(len(reply)), DispatchedAt: at.Format(time.RFC3339Nano)})
		if err != nil {
			t.Fatal(err)
		}
		lines = append(append(lines, line...), '\n')
	}
	if err := os.WriteFile(filepath.Join(root, "receipts.jsonl"), lines, 0600); err != nil {
		t.Fatal(err)
	}
}

func (f *correctedFixture) cleanRun(t *testing.T) (string, [][]byte) {
	t.Helper()
	run := f.exportCheck(t)
	parsed, _ := f.checkBatches(t, run)
	replies := make([][]byte, len(parsed.Batches))
	for i, batch := range parsed.Batches {
		replies[i] = f.envelope(t, run, run, "corrected_check", i+1, cleanCheckResult(len(batch.Pages)))
	}
	f.writeCheck(t, run, "sol-model", replies, f.at.Add(time.Minute))
	return run, replies
}

func (f *correctedFixture) importCheck(run string, at time.Time) (AgentImportResult, error) {
	return importAgentWithLedger(context.Background(), f.l, f.reg, f.code, f.version, run, f.opts, func() time.Time { return at })
}

func (f *correctedFixture) checkRecords() []ledgerRecord {
	var records []ledgerRecord
	for _, r := range f.l.records {
		if r.Kind == "agent_check" && r.CorrectedManifestSHA256 != "" {
			records = append(records, r)
		}
	}
	return records
}

func (f *correctedFixture) proveCheck(record ledgerRecord) (*boundCheck, error) {
	return proofCorrectedCheck(f.l, record, f.visionKey, f.reg.Frameworks[0].OCR.Checkers, f.reg.OCRProviderTerms)
}

func readTree(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)], err = os.ReadFile(path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}
