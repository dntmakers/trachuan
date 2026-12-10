//go:build integration

package cli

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
	"runtime"
	"runtime/debug"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/testwait"
)

const enablingCommit = "0123456789abcdef0123456789abcdef01234567"

type recordCommand struct {
	deps          batchContractDependencies
	authorization string
	home          string
	sha256        string
	refuse        *bool
}

func newRecordCommand(t *testing.T) recordCommand {
	t.Helper()
	fixtures := filepath.Join("..", "..", "..", "..", "internal", "releaseverify", "testdata", "image", "sigstore")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	authorization := filepath.Join(base, "authorization")
	if err = os.Mkdir(authorization, 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for name, source := range map[string]string{"manifest.json": "manifest.json", "manifest.sigstore.json": "valid.json", "host-bundle.tar.gz": "host-bundle.tar.gz"} {
		data, readErr := os.ReadFile(filepath.Join(fixtures, source))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err = os.WriteFile(filepath.Join(authorization, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		files[name] = data
	}
	sum := sha256.Sum256(files["manifest.json"])
	auth := releaseverify.WorkshopAuthorization{ManifestSHA256: hex.EncodeToString(sum[:]), Commit: enablingCommit, Release: "v0.1.1", Sequence: 120, Baseline: 101, ManifestBytes: files["manifest.json"], BundleBytes: files["manifest.sigstore.json"], HostBundle: files["host-bundle.tar.gz"]}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	refuse := new(bool)
	deps := batchContractDependencies{
		verify: func(_ context.Context, manifest, bundle, hostBundle []byte) (*releaseverify.WorkshopAuthorization, error) {
			if *refuse || !bytes.Equal(manifest, auth.ManifestBytes) || !bytes.Equal(bundle, auth.BundleBytes) || !bytes.Equal(hostBundle, auth.HostBundle) {
				return nil, &releaseverify.AuthorizationError{Code: releaseverify.AuthorizationUnverified, Err: errors.New("the signature does not verify")}
			}
			copied := auth
			return &copied, nil
		},
		home: func() (string, error) { return home, nil },
		buildInfo: func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Path: "danny.vn/trachuan/apps/corpus/cmd/corpus", Main: debug.Module{Path: "danny.vn/trachuan"}, Settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: enablingCommit}, {Key: "vcs.modified", Value: "false"}}}, true
		},
	}
	return recordCommand{deps: deps, authorization: authorization, home: home, sha256: auth.ManifestSHA256, refuse: refuse}
}

func (c recordCommand) run(t *testing.T) (int, string, string) {
	t.Helper()
	var out, errout bytes.Buffer
	code := c.deps.run(testwait.Context(t, context.Background()), []string{"record", "--authorization", c.authorization}, &out, &errout)
	return code, out.String(), errout.String()
}

func (c recordCommand) recordedLine() string {
	return fmt.Sprintf("batch response contract %%s: baseline 101, release sequence 120, commit %s, authorization %s\n", enablingCommit, c.sha256)
}

func (f checkFixture) contractSnapshot(t *testing.T, home string) string {
	t.Helper()
	parts := []string{f.tableSnapshot(t), fmt.Sprint(f.count(t, `SELECT count(*) FROM batch_response_contract`))}
	for _, path := range []string{filepath.Join(f.store, batchapi.StoreMarkerName), filepath.Join(os.Getenv("CORPUS_SUBMISSIONS_DIR"), batchapi.StoreMarkerName), filepath.Join(f.store, "check.lock"), filepath.Join(home, "Library")} {
		_, err := os.Lstat(path)
		parts = append(parts, fmt.Sprint(errors.Is(err, fs.ErrNotExist)))
	}
	return strings.Join(parts, "|")
}

func TestBatchContractCommand_FirstEnablingRefusesEveryScanFinding(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the authorization directory passes the ancestor check only on macOS")
	}
	submission := "fedcba9876543210fedcba9876543210"
	for _, tc := range []struct {
		name, line  string
		initialized bool
		prepare     func(*testing.T, checkFixture)
	}{
		{"open capture", "capture " + strayCapture + " reason=not_private", true, func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0700), strayCapture+".json", oldCapture(), 0644)
		}},
		{"open capture directory", "capture_directory reason=not_private", false, func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0755), strayCapture+".json", oldCapture(), 0600)
		}},
		{"journal rule", "journal 0123456789abcdef0123456789abcdef reason=orphan_capture", true, func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0700), strayCapture+".json", oldCapture(), 0600)
		}},
		{"version-2 evidence", "journal reason=version2_evidence_without_gate", false, func(t *testing.T, f checkFixture) {
			f.uncertainSubmission(t, "batch", submission)
			if _, err := f.pool.Exec(context.Background(), `INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) SELECT submission_id, array_agg(id ORDER BY id), repeat('a', 32) FROM ocr_check_attempt GROUP BY submission_id`); err != nil {
				t.Fatal(err)
			}
		}},
		{"open batch submission", "submission " + submission + " reason=no_replay_record", true, func(t *testing.T, f checkFixture) {
			f.uncertainSubmission(t, "batch", submission)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			if tc.initialized {
				initializedStore(t, f)
			}
			tc.prepare(t, f)
			c := newRecordCommand(t)
			before := f.contractSnapshot(t, c.home)
			code, out, errout := c.run(t)
			if code != 1 || out != "" || !strings.Contains(errout, tc.line+"\n") || !strings.Contains(errout, "batch response scan_unclean: ") || strings.Contains(errout, f.store) {
				t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
			}
			if after := f.contractSnapshot(t, c.home); after != before {
				t.Fatalf("an unclean scan let the record write:\n%s\n%s", before, after)
			}
			f.guardsReleased(t)
		})
	}
}

func TestBatchContractCommand_RecordsAndOCRCheckUsesTheJournaledWriter(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("store markers and retained authorizations pass the private-file check only on macOS")
	}
	f := newCheckFixture(t)
	initializedStore(t, f)
	c := newRecordCommand(t)
	code, out, errout := c.run(t)
	want := "published retained authorization\npublished OCR store marker\npublished submissions store marker\n" + fmt.Sprintf(c.recordedLine(), "recorded")
	if code != 0 || out != want || errout != "" {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	f.guardsReleased(t)
	if code, out, errout = c.run(t); code != 0 || out != fmt.Sprintf(c.recordedLine(), "unchanged") || errout != "" {
		t.Fatalf("rerun: exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	tx, err := f.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(context.Background(), `INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, state) VALUES ($1, 'checker', 'batch', '0123456789abcdef0123456789abcdef', 'failed')`, f.entry.ID)
	_ = tx.Rollback(context.Background())
	if err == nil || !strings.Contains(err.Error(), "batch response writer_stale") {
		t.Fatalf("an old writer after recording: %v", err)
	}
	f.provider.setHook(func(call string) error {
		if strings.HasPrefix(call, "GET /v1/messages/batches") || call == "POST /v1/messages/batches" {
			return journalGuards(f, true)(call)
		}
		return nil
	})
	code, out, errout = runCheck(t, "--max-usd", "10", "--batch")
	if code != 0 || !strings.Contains(out, "submitted: 1\n") || errout != "" {
		t.Fatalf("format-2 check: exit %d\n%s%s", code, out, errout)
	}
	captures := journalCaptures(t, f)
	if len(captures) != 1 || captures[0].Historical {
		t.Fatalf("captures %+v", captures)
	}
	if n := f.count(t, `SELECT count(*) FROM ocr_check_batch_call c JOIN ocr_check_batch_replay r USING (submission_id) WHERE c.operation = 'create'`); n != 1 {
		t.Fatalf("%d journaled Create calls", n)
	}
	if err = f.provider.hookErrors(); err != nil {
		t.Fatal(err)
	}
}

func TestBatchContractCommand_SkipsTheScanWhenAMarkerExists(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("store markers pass the private-file check only on macOS")
	}
	f := newCheckFixture(t)
	submission := "fedcba9876543210fedcba9876543210"
	f.uncertainSubmission(t, "batch", submission)
	if err := batchapi.PublishStoreMarker(os.Getenv("CORPUS_SUBMISSIONS_DIR"), 101, nil); err != nil {
		t.Fatal(err)
	}
	c := newRecordCommand(t)
	code, out, errout := c.run(t)
	want := "published retained authorization\npublished OCR store marker\n" + fmt.Sprintf(c.recordedLine(), "recorded")
	if code != 0 || out != want || errout != "" {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	if code, out, _ = runCheck(t, "--scan"); code != 1 || out != "submission "+submission+" reason=no_replay_record\nresult: would stop a format-2 run\n" {
		t.Fatalf("scan under the restored gate: exit %d %q", code, out)
	}
}

func TestBatchContractCommand_TellsTheOperatorWhenMarkersExistWithoutAGate(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("store markers pass the private-file check only on macOS")
	}
	f := newCheckFixture(t)
	if err := batchapi.PublishStoreMarker(f.store, 101, nil); err != nil {
		t.Fatal(err)
	}
	c := newRecordCommand(t)
	*c.refuse = true
	code, out, errout := c.run(t)
	if code != 1 || out != "" || !strings.HasSuffix(errout, batchapi.NoticeMarkersWithoutGate+"\n") || strings.Contains(errout, f.store) {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	*c.refuse = false
	if code, out, errout = c.run(t); code != 0 || out != "published retained authorization\npublished submissions store marker\n"+fmt.Sprintf(c.recordedLine(), "recorded") || errout != "" {
		t.Fatalf("rerun: exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
}

func TestBatchContractCommand_UnwritableSubmissionsRootStopsBeforeAnyMarker(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the authorization directory passes the ancestor check only on macOS")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	f := newCheckFixture(t)
	submissions := os.Getenv("CORPUS_SUBMISSIONS_DIR")
	if err := os.Remove(submissions); err != nil {
		t.Fatal(err)
	}
	parent := filepath.Dir(submissions)
	if err := os.Chmod(parent, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0700) })
	c := newRecordCommand(t)
	code, out, errout := c.run(t)
	if code != 1 || out != "" || strings.Contains(errout, "store markers exist") || strings.Contains(errout, parent) {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	if _, err := os.Lstat(filepath.Join(f.store, batchapi.StoreMarkerName)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the OCR marker was published before the submissions root was ready: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM batch_response_contract`); n != 0 {
		t.Fatalf("%d gate rows", n)
	}
}

func TestBatchContractCommand_IntermediateStatesBehaveAsDesigned(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("store markers pass the private-file check only on macOS")
	}
	ctx := testwait.Context(t, context.Background())
	staging := ".batch-response-contract-0123456789abcdef"
	t.Run("staged markers from a killed record", func(t *testing.T) {
		f := newCheckFixture(t)
		submissions := os.Getenv("CORPUS_SUBMISSIONS_DIR")
		for _, root := range []string{f.store, submissions} {
			if err := os.WriteFile(filepath.Join(root, staging), []byte(`{"baseline_sequence":101,"contract":"batch_response_v2"}`+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		var out, errout bytes.Buffer
		if code := runSubmissions(ctx, []string{"--rebuild"}, &out, &errout); code != 0 {
			t.Fatalf("classification rebuild over a staged marker: exit %d %s", code, &errout)
		}
		if code, _, stderr := runCheck(t, "--max-usd", "10", "--dry-run"); code != 0 {
			t.Fatalf("OCR dry run over a staged marker: exit %d %s", code, stderr)
		}
		c := newRecordCommand(t)
		if code, _, stderr := c.run(t); code != 0 {
			t.Fatalf("record over staged markers: exit %d %s", code, stderr)
		}
		for _, root := range []string{f.store, submissions} {
			if _, err := os.Lstat(filepath.Join(root, staging)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("a staged marker survived the record: %v", err)
			}
		}
	})
	t.Run("one marker from a record killed between markers", func(t *testing.T) {
		f := newCheckFixture(t)
		if err := batchapi.PublishStoreMarker(f.store, 101, nil); err != nil {
			t.Fatal(err)
		}
		var out, errout bytes.Buffer
		if code := runSubmissions(ctx, nil, &out, &errout); code != 1 || !strings.Contains(errout.String(), "batch response gate_missing") {
			t.Fatalf("classification listing with one marker: exit %d %s", code, &errout)
		}
		if code, _, stderr := runCheck(t, "--max-usd", "10", "--dry-run"); code != 1 || !strings.Contains(stderr, "batch response gate_missing") {
			t.Fatalf("OCR dry run with one marker: exit %d %s", code, stderr)
		}
		c := newRecordCommand(t)
		if code, out, stderr := c.run(t); code != 0 || !strings.Contains(out, "published submissions store marker\n") || strings.Contains(out, "published OCR store marker") {
			t.Fatalf("record after a kill between markers: exit %d %q %s", code, out, stderr)
		}
		errout.Reset()
		if code := runSubmissions(ctx, []string{"--rebuild"}, &out, &errout); code != 0 {
			t.Fatalf("classification rebuild under the gate: exit %d %s", code, &errout)
		}
	})
}
