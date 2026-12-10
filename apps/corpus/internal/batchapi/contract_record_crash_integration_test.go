//go:build integration

package batchapi

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
)

func stagingEntries(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".batch-response-contract-") {
			names = append(names, e.Name())
		}
	}
	return names
}

func (f *recordFixture) requireNoStaging(t *testing.T) {
	t.Helper()
	for _, root := range []string{f.roots.OCR, f.roots.Submissions} {
		if names := stagingEntries(t, root); len(names) != 0 {
			t.Fatalf("staging entries left in a store root: %v", names)
		}
	}
}

func invocationHolder(t *testing.T, ctx context.Context, f *recordFixture) int32 {
	t.Helper()
	var key [8]byte
	signed := invocationLockKey
	binary.BigEndian.PutUint64(key[:], uint64(signed))
	var pid int32
	err := f.pool.QueryRow(ctx, `SELECT pid FROM pg_catalog.pg_locks WHERE locktype = 'advisory' AND granted AND mode = 'ExclusiveLock' AND database = (SELECT oid FROM pg_catalog.pg_database WHERE datname = current_database()) AND classid::bigint = $1 AND objid::bigint = $2 AND objsubid = 1`, int64(binary.BigEndian.Uint32(key[:4])), int64(binary.BigEndian.Uint32(key[4:]))).Scan(&pid)
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func (f *recordFixture) terminateRecordSession(t *testing.T, ctx context.Context) error {
	t.Helper()
	pid := invocationHolder(t, ctx, f)
	var done bool
	if err := f.pool.QueryRow(ctx, `SELECT pg_terminate_backend($1, 10000)`, pid).Scan(&done); err != nil || !done {
		return errors.Join(errors.New("terminate the record session"), err)
	}
	return nil
}

func TestRecord_MarkerPublicationConvergesAfterEveryCrash(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	for _, tc := range []struct {
		step               string
		ocrMarker, pending bool
		selection          string
	}{
		{"staged", false, false, "old format"},
		{"marker", true, true, CodeGateMissing},
		{"markers", true, true, CodeGateMissing},
	} {
		t.Run(tc.step, func(t *testing.T) {
			f := newRecordFixture(t)
			r := f.recorder()
			crash := errors.New("synthetic crash")
			r.fault = func(step string) error {
				if step == tc.step {
					return crash
				}
				return nil
			}
			res, err := r.Record(ctx, f.files)
			if !errors.Is(err, crash) || (res.Notice == NoticeMarkersWithoutGate) != tc.pending {
				t.Fatalf("crash %+v: %v", res, err)
			}
			f.requireNoStaging(t)
			if marker, readErr := ReadStoreMarker(f.roots.OCR, testPrivateFile); readErr != nil || marker.Exists != tc.ocrMarker {
				t.Fatalf("OCR marker %+v: %v", marker, readErr)
			}
			f.requireSelection(t, tc.selection)
			if res, err = f.record(ctx, f.files); err != nil || !res.Recorded {
				t.Fatalf("rerun %+v: %v", res, err)
			}
			f.requireNoStaging(t)
			f.requireSelection(t, "version 2")
		})
	}
	t.Run("killed after staging", func(t *testing.T) {
		f := newRecordFixture(t)
		for _, root := range []string{f.roots.OCR, f.roots.Submissions} {
			must(t, os.WriteFile(filepath.Join(root, ".batch-response-contract-0123456789abcdef"), markerBytes(101), 0600))
		}
		f.requireSelection(t, "old format")
		res, err := f.record(ctx, f.files)
		if err != nil || !res.Recorded || f.scans != 1 {
			t.Fatalf("record over stale staging %+v after %d scans: %v", res, f.scans, err)
		}
		f.requireNoStaging(t)
		f.requireSelection(t, "version 2")
	})
	t.Run("staging-named directory", func(t *testing.T) {
		f := newRecordFixture(t)
		must(t, os.Mkdir(filepath.Join(f.roots.Submissions, ".batch-response-contract-0123456789abcdef"), 0700))
		before := f.snapshot(t)
		if _, err := f.record(ctx, f.files); contractCode(err) != CodeMarkerInvalid {
			t.Fatalf("a staging-named directory: %v", err)
		}
		if f.snapshot(t) != before {
			t.Fatal("the record wrote before refusing a staging-named directory")
		}
	})
}

func TestRecord_BothRootsAreReadyBeforeTheFirstMarker(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	must(t, os.Remove(f.roots.Submissions))
	parent := filepath.Dir(f.roots.Submissions)
	must(t, os.Chmod(parent, 0500))
	t.Cleanup(func() { _ = os.Chmod(parent, 0700) })
	res, err := f.record(ctx, f.files)
	if err == nil || res.Recorded || res.Notice != "" || strings.Contains(err.Error(), parent) {
		t.Fatalf("an unwritable submissions root %+v: %v", res, err)
	}
	if marker, readErr := ReadStoreMarker(f.roots.OCR, testPrivateFile); readErr != nil || marker.Exists {
		t.Fatalf("the OCR marker was published before the submissions root was ready: %+v %v", marker, readErr)
	}
	f.requireNoStaging(t)
	f.requireSelection(t, "old format")
	must(t, os.Chmod(parent, 0700))
	if res, err = f.record(ctx, f.files); err != nil || !res.Recorded {
		t.Fatalf("rerun %+v: %v", res, err)
	}
}

func TestRecord_LostLockSessionRefusesBeforeAnyMarker(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	t.Run("during the scan", func(t *testing.T) {
		f := newRecordFixture(t)
		f.scanHook = func(ctx context.Context) error { return f.terminateRecordSession(t, ctx) }
		before := f.snapshot(t)
		res, err := f.record(ctx, f.files)
		if contractCode(err) != CodeLockLost || res.Recorded || res.Notice != "" {
			t.Fatalf("lost session during the scan %+v: %v", res, err)
		}
		if f.snapshot(t) != before {
			t.Fatal("the record wrote after losing its lock session")
		}
	})
	t.Run("before the first marker", func(t *testing.T) {
		f := newRecordFixture(t)
		r := f.recorder()
		r.fault = func(step string) error {
			if step == "staged" {
				return f.terminateRecordSession(t, ctx)
			}
			return nil
		}
		res, err := r.Record(ctx, f.files)
		if contractCode(err) != CodeLockLost || res.Recorded || res.Notice != "" {
			t.Fatalf("lost session before the first marker %+v: %v", res, err)
		}
		for _, root := range []string{f.roots.OCR, f.roots.Submissions} {
			if marker, readErr := ReadStoreMarker(root, testPrivateFile); readErr != nil || marker.Exists {
				t.Fatalf("a marker after a lost session: %+v %v", marker, readErr)
			}
		}
		f.requireNoStaging(t)
		if res, err = f.record(ctx, f.files); err != nil || !res.Recorded {
			t.Fatalf("rerun %+v: %v", res, err)
		}
	})
}

func TestRecord_TheReadUnderTheLocksDecides(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	for _, tc := range []struct {
		name, code string
		recorded   bool
		change     func(*testing.T, *recordFixture)
	}{
		{"a marker published before the lock skips the scan", "", true, func(t *testing.T, f *recordFixture) {
			must(t, PublishStoreMarker(f.roots.Submissions, 101, testPrivateFile))
		}},
		{"a gate recorded before the lock skips the scan", "", false, func(t *testing.T, f *recordFixture) { f.gate(t, ctx) }},
		{"a marker naming another baseline", CodeGateConflict, false, func(t *testing.T, f *recordFixture) {
			must(t, PublishStoreMarker(f.roots.OCR, 100, testPrivateFile))
		}},
		{"a sibling naming another baseline", CodeAuthorizationConflict, false, func(t *testing.T, f *recordFixture) {
			_, other := f.releaseAt(130, 102)
			must(t, publishOrFail(f, other))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRecordFixture(t)
			f.findings = []string{"submission 0123456789abcdef0123456789abcdef reason=no_replay_record"}
			r := f.recorder()
			r.fault = func(step string) error {
				if step == "inspected" {
					tc.change(t, f)
				}
				return nil
			}
			res, err := r.Record(ctx, f.files)
			if contractCode(err) != tc.code || (tc.code == "" && err != nil) || f.scans != 0 || res.Recorded != tc.recorded {
				t.Fatalf("result %+v after %d scans: %v", res, f.scans, err)
			}
		})
	}
}

func TestRecord_CommitThenCrashReportsUnchangedOnRerun(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	r := f.recorder()
	crash := errors.New("synthetic crash after commit")
	r.fault = func(step string) error {
		if step == "committed" {
			return crash
		}
		return nil
	}
	res, err := r.Record(ctx, f.files)
	if !errors.Is(err, crash) || res.Notice != "" {
		t.Fatalf("crash after commit %+v: %v", res, err)
	}
	gate := f.requireGate(t, f.auth)
	f.requireLocksFree(t)
	if res, err = f.record(ctx, f.files); err != nil || res.Recorded || len(res.Published) != 0 || !sameGate(&res.Gate, &gate) {
		t.Fatalf("rerun %+v: %v", res, err)
	}
}

func TestRecord_NoticeFollowsTheMarkersAndTheGate(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	refused := &releaseverify.AuthorizationError{Code: releaseverify.AuthorizationUnverified, Err: errors.New("synthetic refusal")}
	for _, tc := range []struct {
		name, notice string
		markers      bool
		change       func(*testing.T, *recordFixture, *Recorder)
	}{
		{"verifier refusal", NoticeMarkersWithoutGate, true, func(_ *testing.T, f *recordFixture, _ *Recorder) {
			f.refuse[f.auth.ManifestSHA256] = refused
		}},
		{"verifier refusal without markers", "", false, func(_ *testing.T, f *recordFixture, _ *Recorder) {
			f.refuse[f.auth.ManifestSHA256] = refused
		}},
		{"binary identity", NoticeMarkersWithoutGate, true, func(_ *testing.T, _ *recordFixture, r *Recorder) {
			r.BuildInfo = func() (*debug.BuildInfo, bool) { return nil, false }
		}},
		{"guard catalog", NoticeMarkersWithoutGate, true, func(t *testing.T, f *recordFixture, _ *Recorder) {
			if _, err := f.pool.Exec(context.Background(), `ALTER TABLE submission DISABLE TRIGGER submission_batch_response_guard`); err != nil {
				t.Fatal(err)
			}
		}},
		{"database unreachable", NoticeGateUnknown, true, func(_ *testing.T, _ *recordFixture, r *Recorder) {
			r.Connect = func(context.Context) (*pgx.Conn, error) { return nil, errors.New("synthetic connection failure") }
		}},
		{"database unreachable without markers", "", false, func(_ *testing.T, _ *recordFixture, r *Recorder) {
			r.Connect = func(context.Context) (*pgx.Conn, error) { return nil, errors.New("synthetic connection failure") }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRecordFixture(t)
			if tc.markers {
				for _, root := range []string{f.roots.OCR, f.roots.Submissions} {
					must(t, PublishStoreMarker(root, 101, testPrivateFile))
				}
			}
			r := f.recorder()
			tc.change(t, f, &r)
			res, err := r.Record(ctx, f.files)
			if err == nil || res.Notice != tc.notice {
				t.Fatalf("notice %q, want %q: %v", res.Notice, tc.notice, err)
			}
		})
	}
}

func TestRecord_IOFailuresNameNoPath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	f.initializeStore(t)
	lock := filepath.Join(f.roots.OCR, "check.lock")
	must(t, os.Chmod(lock, 0))
	t.Cleanup(func() { _ = os.Chmod(lock, 0600) })
	_, err := f.record(ctx, f.files)
	if err == nil || strings.Contains(err.Error(), f.roots.OCR) || strings.Contains(err.Error(), "/") {
		t.Fatalf("an unreadable check.lock: %v", err)
	}
}

func TestRecord_WithoutTheRetentionSeamRefusesOffMacOS(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS passes the production retention checks")
	}
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	r := f.recorder()
	r.retention = retentionChecks{}
	if _, err := r.Record(ctx, f.files); contractCode(err) != CodeRetentionFailed {
		t.Fatalf("production retention off macOS: %v", err)
	}
	for _, root := range []string{f.roots.OCR, f.roots.Submissions} {
		if marker, err := ReadStoreMarker(root, testPrivateFile); err != nil || marker.Exists {
			t.Fatalf("a marker without retention: %+v %v", marker, err)
		}
	}
	if f.gateRow(t) != nil {
		t.Fatal("a gate without retention")
	}
}

func TestRecord_InjectedSyncFailureNamesNoPath(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	r := f.recorder()
	r.syncDirectory = func(d *os.File) error {
		if filepath.IsAbs(d.Name()) {
			return &os.PathError{Op: "sync", Path: d.Name(), Err: syscall.EIO}
		}
		return d.Sync()
	}
	res, err := r.Record(ctx, f.files)
	if err == nil || res.Recorded || !errors.Is(err, syscall.EIO) {
		t.Fatalf("an injected sync failure %+v: %v", res, err)
	}
	for _, path := range []string{f.roots.OCR, f.roots.Submissions, f.home, filepath.Dir(f.roots.OCR)} {
		if strings.Contains(err.Error(), path) {
			t.Fatalf("the error names %s: %v", path, err)
		}
	}
	if marker, readErr := ReadStoreMarker(f.roots.OCR, testPrivateFile); readErr != nil || marker.Exists {
		t.Fatalf("a marker after a failed staging sync: %+v %v", marker, readErr)
	}
}
