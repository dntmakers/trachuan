//go:build integration

package batchapi

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/testwait"
)

func TestRecord_FirstEnablingRefusesAnUncleanScanBeforeAnyWrite(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	for _, initialized := range []bool{false, true} {
		f := newRecordFixture(t)
		if initialized {
			f.initializeStore(t)
		}
		f.findings = []string{"submission 0123456789abcdef0123456789abcdef reason=no_replay_record", "capture_directory reason=not_private"}
		before := f.snapshot(t)
		res, err := f.record(ctx, f.files)
		if contractCode(err) != CodeScanUnclean || res.Recorded || res.Notice != "" || len(res.ScanFindings) != 2 || res.ScanFindings[0] != f.findings[0] || f.scans != 1 {
			t.Fatalf("initialized %v: result %+v after %d scans: %v", initialized, res, f.scans, err)
		}
		if f.snapshot(t) != before {
			t.Fatal("an unclean scan let the record write")
		}
		f.requireLocksFree(t)
	}
}

func TestRecord_ScanFailureRefusesBeforeAnyWrite(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	f.scanHook = func(context.Context) error { return errors.New("synthetic scan failure") }
	before := f.snapshot(t)
	if _, err := f.record(ctx, f.files); err == nil || f.snapshot(t) != before {
		t.Fatalf("a failed scan: %v", err)
	}
}

func TestRecord_ScanRunsOnlyOnFirstEnabling(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	for name, prepare := range map[string]func(*testing.T, *recordFixture){
		"compatible gate row": func(t *testing.T, f *recordFixture) {
			f.gate(t, ctx)
		},
		"OCR marker only": func(t *testing.T, f *recordFixture) {
			must(t, PublishStoreMarker(f.roots.OCR, 101, testPrivateFile))
		},
		"submissions marker only": func(t *testing.T, f *recordFixture) {
			must(t, PublishStoreMarker(f.roots.Submissions, 101, testPrivateFile))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRecordFixture(t)
			prepare(t, f)
			f.findings = []string{"submission 0123456789abcdef0123456789abcdef reason=no_replay_record"}
			res, err := f.record(ctx, f.files)
			if err != nil || f.scans != 0 || len(res.ScanFindings) != 0 {
				t.Fatalf("result %+v after %d scans: %v", res, f.scans, err)
			}
			f.requireSelection(t, "version 2")
		})
	}
}

func TestRecord_LocksHeldFromTheScanToTheCommit(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	f.initializeStore(t)
	excluded := 0
	writersExcluded := func(ctx context.Context, step string) error {
		var shared bool
		if err := f.pool.QueryRow(ctx, `SELECT pg_try_advisory_lock_shared($1)`, invocationLockKey).Scan(&shared); err != nil || shared {
			return errors.Join(errors.New("a guarded writer could take the invocation lock at "+step), err)
		}
		if release, err := testLockStore(f.roots.OCR); err == nil {
			release()
			return errors.New("an OCR check could take check.lock at " + step)
		}
		excluded++
		return nil
	}
	f.scanHook = func(ctx context.Context) error { return writersExcluded(ctx, "scan") }
	r := f.recorder()
	r.fault = func(step string) error {
		if step == "inspected" {
			return nil
		}
		return writersExcluded(ctx, step)
	}
	res, err := r.Record(ctx, f.files)
	if err != nil || !res.Recorded || excluded != 9 {
		t.Fatalf("result %+v, %d exclusion checks: %v", res, excluded, err)
	}
	f.requireLocksFree(t)
}

func TestRecord_CrashesAtEachStepConverge(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	for _, tc := range []struct {
		step                       string
		retained, markers, pending bool
		selection                  string
		scansOnRerun               int
	}{
		{"locked", false, false, false, "old format", 1},
		{"scanned", false, false, false, "old format", 2},
		{"retained", true, false, false, "old format", 2},
		{"staged", true, false, false, "old format", 2},
		{"marker", true, true, true, CodeGateMissing, 1},
		{"markers", true, true, true, CodeGateMissing, 1},
		{"inserted", true, true, true, CodeGateMissing, 1},
	} {
		t.Run(tc.step, func(t *testing.T) {
			f := newRecordFixture(t)
			f.initializeStore(t)
			r := f.recorder()
			crash := errors.New("synthetic crash")
			r.fault = func(step string) error {
				if step == tc.step {
					return crash
				}
				return nil
			}
			res, err := r.Record(ctx, f.files)
			if !errors.Is(err, crash) || res.Recorded || (res.Notice == NoticeMarkersWithoutGate) != tc.pending || f.gateRow(t) != nil {
				t.Fatalf("crash %+v: %v", res, err)
			}
			_, statErr := os.Stat(filepath.Join(retainedDirectory(f.home), f.auth.ManifestSHA256))
			if (statErr == nil) != tc.retained {
				t.Fatalf("retained copy present %v", statErr == nil)
			}
			_, markerErr := os.Stat(filepath.Join(f.roots.OCR, StoreMarkerName))
			if (markerErr == nil) != tc.markers {
				t.Fatalf("OCR marker present %v", markerErr == nil)
			}
			f.requireSelection(t, tc.selection)
			f.requireLocksFree(t)
			if res, err = f.record(ctx, f.files); err != nil || !res.Recorded || f.scans != tc.scansOnRerun {
				t.Fatalf("rerun %+v after %d scans: %v", res, f.scans, err)
			}
			gate := f.requireGate(t, f.auth)
			if res, err = f.record(ctx, f.files); err != nil || res.Recorded || len(res.Published) != 0 || !sameGate(&res.Gate, &gate) {
				t.Fatalf("rerun after commit %+v: %v", res, err)
			}
			f.requireSelection(t, "version 2")
		})
	}
}

func TestRecord_CheckpointRoundTripKeepsTheGateAndTriggers(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	if _, err := f.record(ctx, f.files); err != nil {
		t.Fatal(err)
	}
	gate := f.requireGate(t, f.auth)
	dumpTool := os.Getenv("CORPUS_PG_DUMP")
	if dumpTool == "" {
		dumpTool = "pg_dump"
	}
	dumpTool, err := exec.LookPath(dumpTool)
	if err != nil {
		t.Fatal("locate pg_dump:", err)
	}
	dump := filepath.Join(t.TempDir(), "workshop.dump")
	if output, runErr := exec.CommandContext(ctx, dumpTool, "-Fc", "--file", dump, f.url).CombinedOutput(); runErr != nil {
		t.Fatalf("dump: %v %s", runErr, output)
	}
	restored := testdb.NewEmpty(t)
	if output, runErr := exec.CommandContext(ctx, filepath.Join(filepath.Dir(dumpTool), "pg_restore"), "--exit-on-error", "--dbname", restored, dump).CombinedOutput(); runErr != nil {
		t.Fatalf("restore: %v %s", runErr, output)
	}
	f.reconnect(t, restored)
	if err = checkGuardCatalog(ctx, f.pool); err != nil {
		t.Fatalf("restored guard: %v", err)
	}
	if !sameGate(f.gateRow(t), &gate) {
		t.Fatal("the restored gate differs")
	}
	f.requireSelection(t, "version 2")
	f.requireOldWriterRefused(t)
	res, err := f.record(ctx, f.files)
	if err != nil || res.Recorded || len(res.Published) != 0 || !sameGate(&res.Gate, &gate) {
		t.Fatalf("record after restore %+v: %v", res, err)
	}
}
