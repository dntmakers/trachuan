package ocr

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func (f *correctedFixture) captureRegistry() *registry.Registry {
	reg := *f.reg
	reg.Frameworks = slices.Clone(f.reg.Frameworks)
	reg.Frameworks[0].Parser = "parser"
	reg.Frameworks[0].ParseSource = reg.Frameworks[0].OCR.Source
	reg.Frameworks[0].Files = slices.Clone(reg.Frameworks[0].Files)
	reg.Frameworks[0].Files[0].Role = "text"
	return &reg
}

func (f *correctedFixture) captureRows(t *testing.T, reg *registry.Registry, version int, waivers *waiverFile) []captureRow {
	t.Helper()
	rows, err := captureSelectionWith(context.Background(), nil, f.l, true, reg, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, selectionPolicy{version: version, waivers: waivers})
	if err != nil || len(rows) != 1 {
		t.Fatalf("capture selection: %+v %v", rows, err)
	}
	return rows
}

func (f *correctedFixture) checkedCorrection(t *testing.T) ledgerRecord {
	t.Helper()
	run, _ := f.cleanRun(t)
	if _, err := f.importCheck(run, f.at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	records := f.checkRecords()
	if len(records) != 1 {
		t.Fatal("missing corrected check record")
	}
	return records[0]
}

func TestCaptureCorrection_LiveSelection(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	reg := f.captureRegistry()
	row := f.captureRows(t, reg, 2, nil)[0]
	if row.correction != nil || row.Vision.Status != "verified" || row.Checker.Status != "verified" || *row.Checker.ManifestSHA256 != f.source {
		t.Fatalf("unchecked correction selected: %+v", row)
	}
	checkRecord := f.checkedCorrection(t)
	row = f.captureRows(t, reg, 2, nil)[0]
	c := row.correction
	if c == nil || c.choice.manifestSHA256 != f.manifest || c.choice.sourceCheckManifestSHA256 != f.source || c.record != f.correction || c.checkRecord != checkRecord {
		t.Fatalf("correction not selected: %+v", c)
	}
	if !c.choice.decision.Admitted || c.choice.decision.Flagged || !slices.Equal(c.choice.decision.Pages, []string{"Article 8 section x"}) {
		t.Fatalf("decision: %+v", c.choice.decision)
	}
	if row.Checker.Status != "verified" || *row.Checker.ManifestSHA256 != f.source {
		t.Fatalf("Vision check not recorded independently: %+v", row.Checker)
	}
	if legacy := f.captureRows(t, reg, 1, nil)[0]; legacy.correction != nil {
		t.Fatal("selection 1 used the correction selector")
	}
	optOut := f.captureRegistry()
	ocr := *optOut.Frameworks[0].OCR
	ocr.SchemaVersion, ocr.Correction = 2, nil
	optOut.Frameworks[0].OCR = &ocr
	if other := f.captureRows(t, optOut, 2, nil)[0]; other.correction != nil {
		t.Fatal("edition without opt-in used the correction selector")
	}
	evidence := filepath.Join(f.work, "ocr", "agent-results", checkRecord.AgentRunID, "check.json")
	original, err := os.ReadFile(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(evidence, append(bytes.Clone(original), 'x'), 0600); err != nil {
		t.Fatal(err)
	}
	if damaged := f.captureRows(t, reg, 2, nil)[0]; damaged.correction != nil || damaged.Checker.Status != "verified" {
		t.Fatalf("invalid corrected check selected: %+v", damaged)
	}
	if err = os.WriteFile(evidence, original, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLocalGate_UsesCorrection(t *testing.T) {
	t.Parallel()
	f := newCorrectedFixture(t, false)
	f.checkedCorrection(t)
	reg := f.captureRegistry()
	managed := f.l.lock.path
	if err := f.l.Close(); err != nil {
		t.Fatal(err)
	}
	decisions, err := localGateParsed(context.Background(), managed, f.work, reg, nil, f.opts.ReadPDF, f.opts.Count, f.opts.Layout, f.opts.Renderer, func() time.Time { return f.at.Add(time.Hour) })
	if err != nil {
		t.Fatal(err)
	}
	decision := decisions[EditionKey{Code: f.code, Version: f.version}]
	if !decision.Admitted || !decision.Corrected || decision.Flagged || !slices.Equal(decision.Pages, []string{"Article 8 section x"}) {
		t.Fatalf("local gate decision: %+v", decision)
	}
}
