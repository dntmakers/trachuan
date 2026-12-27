package ocr

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCorrectionPublisher_RejectsEvidenceChangedDuringDependencyProof(t *testing.T) {
	t.Parallel()
	f := newCorrectionFixture(t, correctionTexts(1), []int{1})
	run, _ := f.validRun(t)
	in, err := importCorrectionInputs(context.Background(), f.l, f.reg, f.code, f.version, f.source, f.opts)
	if err != nil {
		t.Fatal(err)
	}
	batches, replies, receipts, err := readCorrectionRun(f.work, run, in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := computeCorrection(in, run, batches, replies, receipts, f.sourceAt.Add(time.Hour), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	record := correctionRecordFor(in, out, f.sourceAt.Add(time.Hour))
	record.RunID, record.Previous, record.Sequence = f.l.runID, f.l.head, uint64(len(f.l.records))
	evidence, bundle, err := correctionBundleFiles(f.l, in, out, record)
	if err != nil {
		t.Fatal(err)
	}
	seq, err := f.l.beginWriteSequence()
	if err != nil {
		t.Fatal(err)
	}
	before := len(f.l.records)
	called := false
	err = seq.publishAgentResult("correction", run, out.key, evidence, bundle, record, func() error {
		called = true
		return os.WriteFile(filepath.Join(f.work, "ocr", "correction-results", run, "correction.json"), []byte("damaged"), 0600)
	})
	if !called || err == nil || len(f.l.records) != before {
		t.Fatalf("called=%t err=%v records=%d want=%d", called, err, len(f.l.records), before)
	}
}
