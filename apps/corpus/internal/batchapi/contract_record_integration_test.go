//go:build integration

package batchapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/testwait"
)

const (
	publishedRetained    = "retained authorization"
	publishedOCRMarker   = "OCR store marker"
	publishedSubmissions = "submissions store marker"
)

func TestRecord_DatabaseLossRestoresTheGateOnlyWithAnAuthenticatedAuthorization(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	res, err := f.record(ctx, f.files)
	if err != nil || !res.Recorded || res.Notice != "" {
		t.Fatalf("first enabling %+v: %v", res, err)
	}
	requirePublished(t, res, publishedRetained, publishedOCRMarker, publishedSubmissions)
	f.requireGate(t, f.auth)
	f.requireSelection(t, "version 2")
	f.requireOldWriterRefused(t)

	f.reconnect(t, testdb.New(t))
	f.requireSelection(t, CodeGateMissing)
	f.refuse[f.auth.ManifestSHA256] = &releaseverify.AuthorizationError{Code: releaseverify.AuthorizationUnverified, Err: errors.New("the signature does not verify")}
	before := f.snapshot(t)
	if _, err = f.record(ctx, f.files); contractCode(err) != releaseverify.AuthorizationUnverified {
		t.Fatalf("restore with an unauthenticated authorization: %v", err)
	}
	if f.snapshot(t) != before {
		t.Fatal("a refused restore changed the workshop")
	}
	f.requireSelection(t, CodeGateMissing)

	delete(f.refuse, f.auth.ManifestSHA256)
	res, err = f.record(ctx, f.files)
	if err != nil || !res.Recorded || len(res.Published) != 0 || f.scans != 1 {
		t.Fatalf("restore %+v after %d scans: %v", res, f.scans, err)
	}
	f.requireGate(t, f.auth)
	f.requireSelection(t, "version 2")
	f.requireLocksFree(t)
}

func TestRecord_RefusesAnUnverifiedAuthorizationOrBinaryBeforeAnyWrite(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	refusal := func(code string) error {
		return &releaseverify.AuthorizationError{Code: code, Err: errors.New("synthetic refusal")}
	}
	for _, tc := range []struct {
		name, code string
		change     func(*recordFixture)
	}{
		{"unverified", releaseverify.AuthorizationUnverified, func(f *recordFixture) {
			f.refuse[f.auth.ManifestSHA256] = refusal(releaseverify.AuthorizationUnverified)
		}},
		{"not enabling", releaseverify.AuthorizationNotEnabling, func(f *recordFixture) {
			f.refuse[f.auth.ManifestSHA256] = refusal(releaseverify.AuthorizationNotEnabling)
		}},
		{"floors out of order", releaseverify.AuthorizationOrder, func(f *recordFixture) { f.refuse[f.auth.ManifestSHA256] = refusal(releaseverify.AuthorizationOrder) }},
		{"another commit", CodeBinaryIdentity, func(f *recordFixture) { f.commit = otherCommit }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRecordFixture(t)
			tc.change(f)
			before := f.snapshot(t)
			res, err := f.record(ctx, f.files)
			if contractCode(err) != tc.code || res.Recorded || res.Notice != "" || f.scans != 0 {
				t.Fatalf("result %+v after %d scans: %v", res, f.scans, err)
			}
			if f.snapshot(t) != before {
				t.Fatal("a refused record changed the workshop")
			}
		})
	}
	for name, build := range map[string]func() (*debug.BuildInfo, bool){
		"go run": func() (*debug.BuildInfo, bool) { return corpusBuild("-buildmode=exe"), true },
		"dirty": func() (*debug.BuildInfo, bool) {
			return corpusBuild("vcs=git", "vcs.revision="+buildCommit, "vcs.modified=true"), true
		},
		"foreign module": func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{Path: "example.com/corpus"}, true },
		"no build info":  func() (*debug.BuildInfo, bool) { return nil, false },
	} {
		t.Run(name, func(t *testing.T) {
			f := newRecordFixture(t)
			r := f.recorder()
			r.BuildInfo = build
			before := f.snapshot(t)
			if _, err := r.Record(ctx, f.files); contractCode(err) != CodeBinaryIdentity {
				t.Fatalf("binary %s: %v", name, err)
			}
			if f.snapshot(t) != before || f.scans != 0 {
				t.Fatal("a refused binary changed the workshop")
			}
		})
	}
}

func TestRecord_GuardCatalogGapsRefuse(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	for name, change := range map[string]string{
		"disabled trigger": `ALTER TABLE ocr_check_attempt DISABLE TRIGGER ocr_check_attempt_batch_response_guard`,
		"role default":     `DO $$ BEGIN EXECUTE format('ALTER ROLE %I IN DATABASE %I SET trachuan.batch_response_contract = %L', current_user, current_database(), '2'); END $$`,
		"session default":  "-c trachuan.batch_response_contract=2",
		"replica role":     "-c session_replication_role=replica",
	} {
		t.Run(name, func(t *testing.T) {
			f := newRecordFixture(t)
			if strings.HasPrefix(change, "-c ") {
				f.connOptions = change
			} else if _, err := f.pool.Exec(ctx, change); err != nil {
				t.Fatal(err)
			}
			before := f.snapshot(t)
			if _, err := f.record(ctx, f.files); contractCode(err) != CodeGuardMissing {
				t.Fatalf("catalog gap: %v", err)
			}
			if f.snapshot(t) != before || f.scans != 0 {
				t.Fatal("a refused record changed the workshop")
			}
		})
	}
}

func TestRecord_RefusesABusyWorkshop(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	t.Run("invocation lock", func(t *testing.T) {
		f := newRecordFixture(t)
		if _, err := f.open(t, ctx, InvocationWrite); err != nil {
			t.Fatal(err)
		}
		before := f.snapshot(t)
		if _, err := f.record(ctx, f.files); contractCode(err) != CodeWorkshopBusy {
			t.Fatalf("held invocation lock: %v", err)
		}
		if f.snapshot(t) != before || f.scans != 0 {
			t.Fatal("a busy workshop changed")
		}
	})
	t.Run("check.lock", func(t *testing.T) {
		f := newRecordFixture(t)
		f.initializeStore(t)
		release, err := testLockStore(f.roots.OCR)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		before := f.snapshot(t)
		if _, err = f.record(ctx, f.files); contractCode(err) != CodeWorkshopBusy {
			t.Fatalf("held check.lock: %v", err)
		}
		if f.snapshot(t) != before || f.scans != 0 || !exclusiveInvocationLock(t, ctx, f.pool) {
			t.Fatal("a busy store changed the workshop or kept the invocation lock")
		}
	})
	t.Run("gate lock timeout", func(t *testing.T) {
		f := newRecordFixture(t)
		f.lockTimeout = 1
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, `LOCK TABLE batch_response_contract IN SHARE MODE`); err != nil {
			t.Fatal(err)
		}
		res, err := f.record(ctx, f.files)
		if contractCode(err) != CodeWorkshopBusy || res.Notice != NoticeMarkersWithoutGate || f.gateRow(t) != nil {
			t.Fatalf("writer holding the gate lock %+v: %v", res, err)
		}
		f.requireSelection(t, CodeGateMissing)
		if err = tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		f.lockTimeout = 0
		if res, err = f.record(ctx, f.files); err != nil || !res.Recorded || len(res.Published) != 0 || f.scans != 1 {
			t.Fatalf("rerun %+v after %d scans: %v", res, f.scans, err)
		}
		f.requireGate(t, f.auth)
		if _, err = os.Lstat(filepath.Join(f.roots.OCR, "check.lock")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the record created check.lock: %v", err)
		}
	})
}

func TestRecord_ConflictsRefuseBeforeAnyWrite(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	insertGate := func(baseline, sequence int64, commit, hash string) func(*testing.T, *recordFixture) {
		return func(t *testing.T, f *recordFixture) {
			tx, err := f.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err = tx.Exec(ctx, `SELECT set_config('trachuan.batch_response_contract', '2', true)`); err != nil {
				t.Fatal(err)
			}
			if _, err = tx.Exec(ctx, `INSERT INTO batch_response_contract (format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at) VALUES (2, $1, $2, $3, $4, now())`, baseline, sequence, commit, hash); err != nil {
				t.Fatal(err)
			}
			if err = tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	marker := func(pick func(StoreRoots) string, write func(*testing.T, string)) func(*testing.T, *recordFixture) {
		return func(t *testing.T, f *recordFixture) { write(t, pick(f.roots)) }
	}
	ocr := func(r StoreRoots) string { return r.OCR }
	submissions := func(r StoreRoots) string { return r.Submissions }
	for _, tc := range []struct {
		name, code string
		prepare    func(*testing.T, *recordFixture)
	}{
		{"gate with another baseline", CodeGateConflict, func(t *testing.T, f *recordFixture) {
			insertGate(100, 120, buildCommit, strings.Repeat("c", 64))(t, f)
		}},
		{"gate naming this authorization with another sequence", CodeGateConflict, func(t *testing.T, f *recordFixture) {
			insertGate(101, 121, buildCommit, f.auth.ManifestSHA256)(t, f)
		}},
		{"gate naming this authorization with another commit", CodeGateConflict, func(t *testing.T, f *recordFixture) {
			insertGate(101, 120, otherCommit, f.auth.ManifestSHA256)(t, f)
		}},
		{"OCR marker with another baseline", CodeGateConflict, marker(ocr, func(t *testing.T, root string) { must(t, PublishStoreMarker(root, 100, testPrivateFile)) })},
		{"submissions marker with another baseline", CodeGateConflict, marker(submissions, func(t *testing.T, root string) { must(t, PublishStoreMarker(root, 102, testPrivateFile)) })},
		{"marker with other bytes", CodeMarkerInvalid, marker(ocr, func(t *testing.T, root string) {
			must(t, os.WriteFile(filepath.Join(root, StoreMarkerName), []byte(`{"baseline_sequence":101,"contract":"batch_response_v2"}`), 0600))
		})},
		{"marker readable by others", CodeMarkerInvalid, marker(submissions, func(t *testing.T, root string) {
			must(t, os.WriteFile(filepath.Join(root, StoreMarkerName), markerBytes(101), 0644))
			must(t, os.Chmod(filepath.Join(root, StoreMarkerName), 0644))
		})},
		{"unreadable marker", CodeMarkerInvalid, marker(ocr, func(t *testing.T, root string) {
			must(t, os.WriteFile(filepath.Join(root, StoreMarkerName), markerBytes(101), 0600))
			must(t, os.Chmod(filepath.Join(root, StoreMarkerName), 0))
		})},
		{"symlinked marker", CodeMarkerInvalid, marker(submissions, func(t *testing.T, root string) {
			target := filepath.Join(t.TempDir(), "marker")
			must(t, os.WriteFile(target, markerBytes(101), 0600))
			must(t, os.Symlink(target, filepath.Join(root, StoreMarkerName)))
		})},
		{"retained authorization with another baseline", CodeAuthorizationConflict, func(t *testing.T, f *recordFixture) {
			_, other := f.releaseAt(130, 102)
			must(t, publishOrFail(f, other))
		}},
		{"tampered retained authorization", releaseverify.AuthorizationUnverified, func(t *testing.T, f *recordFixture) {
			_, other := f.releaseAt(130, 101)
			must(t, publishOrFail(f, other))
			must(t, os.WriteFile(filepath.Join(retainedDirectory(f.home), other.ManifestSHA256, "manifest.sigstore.json"), []byte(`{"tampered":true}`), 0600))
		}},
		{"retained authorization under another name", releaseverify.AuthorizationUnverified, func(t *testing.T, f *recordFixture) {
			_, other := f.releaseAt(130, 101)
			renamed := *other
			renamed.ManifestSHA256 = strings.Repeat("e", 64)
			must(t, publishOrFail(f, &renamed))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRecordFixture(t)
			tc.prepare(t, f)
			before := f.snapshot(t)
			res, err := f.record(ctx, f.files)
			if contractCode(err) != tc.code || res.Recorded || f.scans != 0 {
				t.Fatalf("result %+v after %d scans: %v", res, f.scans, err)
			}
			if f.snapshot(t) != before {
				t.Fatal("a refused record changed the workshop")
			}
			f.requireLocksFree(t)
		})
	}
}

func TestRecord_IdenticalAndCompatibleGatesSucceedUnchangedAfterRepair(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	if _, err := f.record(ctx, f.files); err != nil {
		t.Fatal(err)
	}
	gate := f.requireGate(t, f.auth)
	must(t, os.Remove(filepath.Join(f.roots.OCR, StoreMarkerName)))
	f.requireSelection(t, CodeMarkerMissing)
	res, err := f.record(ctx, f.files)
	if err != nil || res.Recorded || !sameGate(&res.Gate, &gate) {
		t.Fatalf("marker repair %+v: %v", res, err)
	}
	requirePublished(t, res, publishedOCRMarker)
	newerFiles, newer := f.releaseAt(130, 101)
	if _, err = f.record(ctx, newerFiles); contractCode(err) != CodeBinaryIdentity {
		t.Fatalf("a binary at the first release with the newer authorization: %v", err)
	}
	f.commit = newer.Commit
	if res, err = f.record(ctx, newerFiles); err != nil || res.Recorded || !sameGate(&res.Gate, &gate) {
		t.Fatalf("newer compatible release %+v: %v", res, err)
	}
	requirePublished(t, res, publishedRetained)
	before := f.snapshot(t)
	if res, err = f.record(ctx, newerFiles); err != nil || res.Recorded || len(res.Published) != 0 || f.snapshot(t) != before {
		t.Fatalf("idempotent rerun %+v: %v", res, err)
	}
	if !sameGate(f.gateRow(t), &gate) || f.scans != 1 {
		t.Fatalf("the gate changed or the scan ran again (%d scans)", f.scans)
	}
	f.requireSelection(t, "version 2")
}

func TestRecord_SessionLockSerializesConcurrentRecords(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	f := newRecordFixture(t)
	f.scanHook = func(ctx context.Context) error {
		f.scanHook = nil
		if _, err := f.record(ctx, f.files); contractCode(err) != CodeWorkshopBusy {
			return errors.New("a second record ran while the first held its locks")
		}
		return nil
	}
	res, err := f.record(ctx, f.files)
	if err != nil || !res.Recorded || f.scans != 1 {
		t.Fatalf("record %+v after %d scans: %v", res, f.scans, err)
	}
	f.requireLocksFree(t)
}

func publishOrFail(f *recordFixture, auth *releaseverify.WorkshopAuthorization) error {
	_, err := f.retained().publish(auth)
	return err
}
