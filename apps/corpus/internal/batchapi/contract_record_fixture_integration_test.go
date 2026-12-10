//go:build integration

package batchapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sys/unix"
)

const otherCommit = "fedcba9876543210fedcba9876543210fedcba98"

type recordFixture struct {
	guardFixture
	home        string
	files       AuthorizationFiles
	auth        *releaseverify.WorkshopAuthorization
	known       map[string]*releaseverify.WorkshopAuthorization
	refuse      map[string]error
	commit      string
	connOptions string
	findings    []string
	scanHook    func(context.Context) error
	scans       int
	lockTimeout time.Duration
}

func newRecordFixture(t *testing.T) *recordFixture {
	t.Helper()
	f := &recordFixture{guardFixture: newGuardFixture(t), home: testHome(t), refuse: map[string]error{}}
	f.files, f.auth = fixtureAuthorization(t)
	f.known = map[string]*releaseverify.WorkshopAuthorization{f.auth.ManifestSHA256: f.auth}
	f.commit = f.auth.Commit
	return f
}

func (f *recordFixture) release(files AuthorizationFiles, commit, tag string, sequence, baseline int64) (AuthorizationFiles, *releaseverify.WorkshopAuthorization) {
	auth := authorizationFor(files, commit, tag, sequence, baseline)
	f.known[auth.ManifestSHA256] = auth
	return files, auth
}

func (f *recordFixture) releaseAt(sequence, baseline int64) (AuthorizationFiles, *releaseverify.WorkshopAuthorization) {
	files := f.files
	files.Manifest = bytes.Replace(bytes.Replace(f.files.Manifest, []byte(`"sequence":120`), []byte(fmt.Sprintf(`"sequence":%d`, sequence)), 1), []byte(buildCommit), []byte(otherCommit), 1)
	return f.release(files, otherCommit, "v0.1.2", sequence, baseline)
}

func (f *recordFixture) verify(_ context.Context, manifest, bundle, hostBundle []byte) (*releaseverify.WorkshopAuthorization, error) {
	sum := sha256.Sum256(manifest)
	key := hex.EncodeToString(sum[:])
	if err := f.refuse[key]; err != nil {
		return nil, err
	}
	auth := f.known[key]
	if auth == nil || !bytes.Equal(bundle, auth.BundleBytes) || !bytes.Equal(hostBundle, auth.HostBundle) {
		return nil, &releaseverify.AuthorizationError{Code: releaseverify.AuthorizationUnverified, Err: errors.New("the signature does not verify")}
	}
	copied := *auth
	return &copied, nil
}

func (f *recordFixture) recorder() Recorder {
	return Recorder{
		Roots:  f.roots,
		Home:   f.home,
		Verify: f.verify,
		BuildInfo: func() (*debug.BuildInfo, bool) {
			return corpusBuild("vcs=git", "vcs.revision="+f.commit, "vcs.modified=false"), true
		},
		Connect: func(ctx context.Context) (*pgx.Conn, error) {
			cfg, err := pgx.ParseConfig(f.url)
			if err != nil {
				return nil, err
			}
			if f.connOptions != "" {
				cfg.RuntimeParams["options"] = f.connOptions
			}
			return pgx.ConnectConfig(ctx, cfg)
		},
		LockOCRStore: func() (func(), error) { return testLockStore(f.roots.OCR) },
		Scan: func(ctx context.Context) ([]string, error) {
			f.scans++
			if f.scanHook != nil {
				if err := f.scanHook(ctx); err != nil {
					return nil, err
				}
			}
			return f.findings, nil
		},
		LockTimeout: f.lockTimeout,
		retention:   testRetention(),
	}
}

func (f *recordFixture) retained() retainedStore { return testStore(f.home) }

func (f *recordFixture) record(ctx context.Context, files AuthorizationFiles) (RecordResult, error) {
	return f.recorder().Record(ctx, files)
}

func (f *recordFixture) reconnect(t *testing.T, url string) {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f.url, f.pool = url, pool
}

func testLockStore(root string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(root, "check.lock"), os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open OCR check lock: %w", err)
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("another OCR check command holds this store: %w", err)
	}
	return func() { _ = f.Close() }, nil
}

func (f *recordFixture) initializeStore(t *testing.T) {
	t.Helper()
	lock, err := os.OpenFile(filepath.Join(f.roots.OCR, "check.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = lock.Close(); err != nil {
		t.Fatal(err)
	}
}

func (f *recordFixture) gateRow(t *testing.T) *Gate {
	t.Helper()
	gate, err := readGate(context.Background(), f.pool)
	if err != nil {
		t.Fatal(err)
	}
	return gate
}

func (f *recordFixture) requireGate(t *testing.T, auth *releaseverify.WorkshopAuthorization) Gate {
	t.Helper()
	gate := f.gateRow(t)
	if gate == nil || gate.FormatVersion != 2 || gate.ReaderBaselineSequence != auth.Baseline || gate.EnablingReleaseSequence != auth.Sequence || gate.EnablingCommit != auth.Commit || gate.AuthorizationSHA256 != auth.ManifestSHA256 {
		t.Fatalf("gate %+v, want %s", gate, auth.ManifestSHA256)
	}
	return *gate
}

func (f *recordFixture) snapshot(t *testing.T) string {
	t.Helper()
	var gate string
	if err := f.pool.QueryRow(context.Background(), `SELECT coalesce((SELECT row_to_json(c)::text FROM batch_response_contract c), 'no gate')`).Scan(&gate); err != nil {
		t.Fatal(err)
	}
	parts := []string{gate}
	for _, path := range []string{filepath.Join(f.roots.OCR, StoreMarkerName), filepath.Join(f.roots.Submissions, StoreMarkerName), filepath.Join(f.roots.OCR, "check.lock")} {
		info, err := os.Lstat(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			parts = append(parts, "absent")
		case err != nil:
			t.Fatal(err)
		case info.Mode().IsRegular():
			data, readErr := os.ReadFile(path)
			if readErr != nil && info.Mode().Perm()&0400 != 0 {
				t.Fatal(readErr)
			}
			parts = append(parts, fmt.Sprintf("%s %q", info.Mode(), data))
		default:
			parts = append(parts, info.Mode().String())
		}
	}
	err := filepath.WalkDir(filepath.Join(f.home, "Library"), func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		parts = append(parts, strings.TrimPrefix(path, f.home))
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return strings.Join(parts, "\n")
}

func (f *recordFixture) requireLocksFree(t *testing.T) {
	t.Helper()
	if !exclusiveInvocationLock(t, context.Background(), f.pool) {
		t.Fatal("the invocation lock is still held")
	}
	release, err := testLockStore(f.roots.OCR)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatalf("check.lock is still held: %v", err)
	}
	release()
}

func (f *recordFixture) requireSelection(t *testing.T, want string) {
	t.Helper()
	inv, err := f.open(t, context.Background(), InvocationReadOnly)
	switch {
	case want == "version 2" && (err != nil || !inv.Version2()):
		t.Fatalf("want a version-2 selection: %v", err)
	case want == "old format" && (err != nil || inv.Version2()):
		t.Fatalf("want the old format: %v", err)
	case want != "version 2" && want != "old format" && contractCode(err) != want:
		t.Fatalf("want %s: %v", want, err)
	}
}

func requirePublished(t *testing.T, res RecordResult, want ...string) {
	t.Helper()
	if !slices.Equal(res.Published, want) {
		t.Fatalf("published %q, want %q", res.Published, want)
	}
}

func (f *recordFixture) requireOldWriterRefused(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = guardedInsert(ctx, tx); err == nil || !strings.Contains(err.Error(), "batch response writer_stale") {
		t.Fatalf("an old writer after enabling: %v", err)
	}
}
