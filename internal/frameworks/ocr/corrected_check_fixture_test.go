package ocr

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type correctedFixture struct {
	*correctionFixture
	correction ledgerRecord
	manifest   string
	at         time.Time
}

func newCorrectedFixture(t *testing.T, multipleBatches bool) *correctedFixture {
	t.Helper()
	f, record := committedCorrection(t, multipleBatches)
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
	return &correctedFixture{correctionFixture: f, correction: record, manifest: hashLine(bundle.manifestBytes), at: at}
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
