package ocr

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCorrectionImport_MissingReceiptsIdentifyAllBatches(t *testing.T) {
	t.Parallel()
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "empty", true: "missing"}[missing], func(t *testing.T) {
			f := newCorrectionFixture(t, correctionTexts(1), []int{1})
			run, _ := f.validRun(t)
			path := filepath.Join(f.work, "ocr", "correction", run, "receipts.jsonl")
			var err error
			if missing {
				err = os.Remove(path)
			} else {
				err = os.WriteFile(path, nil, 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			before := len(f.l.records)
			if _, err = f.importAt(run, f.sourceAt.Add(time.Hour)); err == nil {
				t.Fatal("accepted missing receipts")
			}
			assertNoCorrectionPublication(t, f, run, before)
			if got := f.outcome(t, run).FailedBatches; !slices.Equal(got, []int{1}) {
				t.Fatalf("failed batches %v, want [1]", got)
			}
		})
	}
}
