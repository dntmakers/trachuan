//go:build integration

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/testwait"
)

func (f checkFixture) tableSnapshot(t *testing.T) string {
	t.Helper()
	var snapshot string
	err := f.pool.QueryRow(context.Background(), `SELECT concat_ws('|',
		(SELECT coalesce(string_agg(row_to_json(a)::text, ',' ORDER BY id), '') FROM ocr_check_attempt a),
		(SELECT coalesce(string_agg(row_to_json(r)::text, ',' ORDER BY submission_id), '') FROM ocr_check_batch_replay r),
		(SELECT coalesce(string_agg(row_to_json(c)::text, ',' ORDER BY capture_id), '') FROM ocr_check_batch_call c),
		(SELECT count(*) FROM ocr_check))`).Scan(&snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func initializedStore(t *testing.T, f checkFixture) {
	t.Helper()
	unlock, err := lockOCRStore(f.store)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestCheckScan_CleanStoreExitsZero(t *testing.T) {
	f := newCheckFixture(t)
	initializedStore(t, f)
	writeCapture(t, captureDirectory(t, f, 0700), strings.Repeat("cd", 16)+".json", oldCapture(), 0600)
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO ocr_check_attempt (ocr_text_id, checker_id, mode, submission_id, state) VALUES ($1, 'checker', 'batch', '0123456789abcdef0123456789abcdef', 'failed')`, f.entry.ID); err != nil {
		t.Fatal(err)
	}
	before := f.tableSnapshot(t)
	code, out, errout := runCheck(t, "--scan")
	if code != 0 || out != "result: clean\n" || errout != "" {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	if after := f.tableSnapshot(t); after != before || len(f.provider.requests()) != 0 {
		t.Fatalf("the scan changed the workshop or called the provider")
	}
}

func TestCheckScan_ReportsEverythingThatWouldStopAFormat2Run(t *testing.T) {
	f := newCheckFixture(t)
	initializedStore(t, f)
	dir := captureDirectory(t, f, 0755)
	open, empty, garbled := strings.Repeat("a1", 16), strings.Repeat("b2", 16), strings.Repeat("c3", 16)
	writeCapture(t, dir, open+".json", oldCapture(), 0644)
	writeCapture(t, dir, empty+".json", nil, 0600)
	writeCapture(t, dir, garbled+".json", []byte("synthetic secret bytes"), 0600)
	writeCapture(t, dir, "notes.txt", []byte("synthetic note"), 0600)
	submission := "fedcba9876543210fedcba9876543210"
	f.uncertainSubmission(t, "batch", submission)
	before := f.tableSnapshot(t)
	code, out, errout := runCheck(t, "--scan")
	if code != 1 || errout != "" {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	for _, line := range []string{
		"capture_directory reason=not_private",
		"capture_directory reason=unrecognized_entry",
		"capture " + open + " reason=not_private",
		"submission " + submission + " reason=no_replay_record",
		"result: would stop a format-2 run",
	} {
		if !strings.Contains(out, line+"\n") {
			t.Fatalf("missing %q in\n%s", line, out)
		}
	}
	for _, leaked := range []string{"synthetic", "notes", f.store, "msgbatch"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("the report printed %q:\n%s", leaked, out)
		}
	}
	if after := f.tableSnapshot(t); after != before || len(f.provider.requests()) != 0 {
		t.Fatalf("the scan changed the workshop or called the provider")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCheck(t, "--scan")
	for _, line := range []string{"capture " + empty + " reason=invalid", "capture " + garbled + " reason=invalid"} {
		if code != 1 || !strings.Contains(out, line+"\n") {
			t.Fatalf("exit %d, missing %q in\n%s", code, line, out)
		}
	}
}

func TestCheckScan_ReportsAJournalRuleTheFullScanRefuses(t *testing.T) {
	f := newCheckFixture(t)
	initializedStore(t, f)
	orphan := strings.Repeat("d4", 16)
	writeCapture(t, captureDirectory(t, f, 0700), orphan+".json", oldCapture(), 0600)
	code, out, _ := runCheck(t, "--scan")
	if code != 1 || out != "journal 0123456789abcdef0123456789abcdef reason=orphan_capture\nresult: would stop a format-2 run\n" || strings.Contains(out, f.store) {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

func TestCheckScan_PrintsNoFieldNameOrPath(t *testing.T) {
	f := newCheckFixture(t)
	initializedStore(t, f)
	hostile := strings.Repeat("e5", 16)
	writeCapture(t, captureDirectory(t, f, 0700), hostile+".json", []byte(`{"operation":"get","submission_id":"0123456789abcdef0123456789abcdef","batch_id":"msgbatch_synthetic","http_status":200,"body":"","hostile_field_name":1}`), 0600)
	code, out, errout := runCheck(t, "--scan")
	if code != 1 || out != "capture "+hostile+" reason=invalid\nresult: would stop a format-2 run\n" || errout != "" {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	for _, leaked := range []string{"hostile_field_name", f.store, "msgbatch"} {
		if strings.Contains(out+errout, leaked) {
			t.Fatalf("the report printed %q", leaked)
		}
	}
}

func TestCheckScan_EmptyGateReportsVersion2Evidence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, checkFixture)
		want    string
	}{
		{"journal row", func(t *testing.T, f checkFixture) {
			f.uncertainSubmission(t, "batch", strings.Repeat("ef", 16))
			if _, err := f.pool.Exec(context.Background(), `INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) SELECT submission_id, array_agg(id ORDER BY id), repeat('a', 32) FROM ocr_check_attempt GROUP BY submission_id`); err != nil {
				t.Fatal(err)
			}
		}, "journal reason=version2_evidence_without_gate\nresult: would stop a format-2 run\n"},
		{"format version file", func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0700), strayCapture+".json", []byte(`{"format_version":2,"intent_id":"`), 0600)
		}, "capture " + strayCapture + " reason=invalid\njournal reason=version2_evidence_without_gate\nresult: would stop a format-2 run\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCheckFixture(t)
			initializedStore(t, f)
			tc.prepare(t, f)
			before := f.tableSnapshot(t)
			code, out, errout := runCheck(t, "--scan")
			if code != 1 || out != tc.want || errout != "" {
				t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
			}
			if after := f.tableSnapshot(t); after != before {
				t.Fatal("the scan changed the workshop")
			}
		})
	}
}

func TestCheckScan_StandsAloneAndRespectsTheStoreLock(t *testing.T) {
	f := newCheckFixture(t)
	for _, args := range [][]string{{"--scan", "--max-usd", "1"}, {"--scan", "--dry-run"}, {"--dry-run", "--scan"}, {"--scan", "--scan"}} {
		if code, _, errout := runCheck(t, args...); code != 2 || !strings.Contains(errout, "--scan stands alone") {
			t.Fatalf("%v: exit %d %s", args, code, errout)
		}
	}
	if code, out, errout := runCheck(t, "--scan"); code != 0 || out != "result: clean\n" || errout != "" {
		t.Fatalf("fresh store: exit %d %s %s", code, out, errout)
	}
	if _, err := os.Stat(filepath.Join(f.store, "check.lock")); !os.IsNotExist(err) {
		t.Fatalf("the scan created check.lock: %v", err)
	}
	unlock, err := lockOCRStore(f.store)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if code, _, errout := runCheck(t, "--scan"); code != 1 || !strings.Contains(errout, "another OCR check command holds this store") {
		t.Fatalf("writer holds the store: exit %d %s", code, errout)
	}
}

func TestCheckScan_RunsTheSameScanUnderAGate(t *testing.T) {
	f := gatedCheckFixture(t)
	submission := "fedcba9876543210fedcba9876543210"
	f.uncertainSubmission(t, "batch", submission)
	before := f.tableSnapshot(t)
	code, out, errout := runCheck(t, "--scan")
	if code != 1 || out != "submission "+submission+" reason=no_replay_record\nresult: would stop a format-2 run\n" || errout != "" {
		t.Fatalf("exit %d\nstdout %q\nstderr %q", code, out, errout)
	}
	if after := f.tableSnapshot(t); after != before {
		t.Fatal("the scan changed the workshop")
	}
}

func TestCheckScan_NeedsNoRunRowAndKeepsTheContractPrefix(t *testing.T) {
	f := newCheckFixture(t)
	if n := f.count(t, `SELECT count(*) FROM run WHERE country = 'vn' AND rel = '20990199'`); n != 0 {
		t.Fatalf("%d rows for the scanned release", n)
	}
	var out, errout bytes.Buffer
	code := checkDependencies{}.run(testwait.Context(t, context.Background()), []string{"vn", "20990199", "--scan"}, &out, &errout)
	if code != 0 || out.String() != "result: clean\n" || errout.Len() != 0 {
		t.Fatalf("a release with no run row: exit %d %q %q", code, out.String(), errout.String())
	}
	if _, err := f.pool.Exec(context.Background(), `ALTER TABLE submission DISABLE TRIGGER submission_batch_response_guard`); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errout.Reset()
	code = checkDependencies{}.run(testwait.Context(t, context.Background()), []string{"vn", "20990199", "--scan"}, &out, &errout)
	if code != 1 || out.Len() != 0 || !strings.HasPrefix(errout.String(), "batch response guard_missing: ") {
		t.Fatalf("a guard gap: exit %d %q %q", code, out.String(), errout.String())
	}
}

func TestCheckScan_RefusesMalformedArguments(t *testing.T) {
	newCheckFixture(t)
	for _, args := range [][]string{{"VN", "20990101"}, {"vnm", "20990101"}, {"vn", "2099011"}, {"vn", "20990101_123"}, {"vn", "latest"}, {"", "20990101"}} {
		var out, errout bytes.Buffer
		code := checkDependencies{}.run(testwait.Context(t, context.Background()), append(args, "--scan"), &out, &errout)
		if code != 2 || out.Len() != 0 || !strings.Contains(errout.String(), "--scan needs a two-letter country and a release such as 20990101 or 20990101_2") {
			t.Fatalf("%q: exit %d %q %q", args, code, out.String(), errout.String())
		}
	}
}
