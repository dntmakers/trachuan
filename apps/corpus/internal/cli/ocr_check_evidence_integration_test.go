//go:build integration

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const strayCapture = "abababababababababababababababab"

func captureDirectory(t *testing.T, f checkFixture, mode os.FileMode) string {
	t.Helper()
	dir := filepath.Join(f.store, "ocr-check-batch-responses")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeCapture(t *testing.T, dir, name string, data []byte, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func oldCapture() []byte {
	return []byte(`{"operation":"get","submission_id":"0123456789abcdef0123456789abcdef","batch_id":"msgbatch_synthetic","http_status":200,"body":""}`)
}

func TestCheckCommand_EmptyGateLeavesUnreadableCapturesAsMainDoes(t *testing.T) {
	for _, tc := range []struct {
		name, note string
		prepare    func(*testing.T, checkFixture)
	}{
		{"open capture", "OCR capture " + strayCapture + " needs repair before enabling: not_private", func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0700), strayCapture+".json", oldCapture(), 0644)
		}},
		{"empty file", "OCR capture " + strayCapture + " needs repair before enabling: malformed", func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0700), strayCapture+".json", nil, 0600)
		}},
		{"not JSON", "OCR capture " + strayCapture + " needs repair before enabling: malformed", func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0700), strayCapture+".json", []byte("synthetic bytes"), 0600)
		}},
		{"open directory", "OCR capture directory needs repair before enabling: not_private", func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0755), strings.Repeat("cd", 16)+".json", oldCapture(), 0600)
		}},
		{"stray entry", "OCR capture " + strayCapture + " needs repair before enabling: not_regular", func(t *testing.T, f checkFixture) {
			if err := os.Mkdir(filepath.Join(captureDirectory(t, f, 0700), strayCapture+".json"), 0700); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		for _, dry := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s dry %v", tc.name, dry), func(t *testing.T) {
				f := newCheckFixture(t)
				tc.prepare(t, f)
				args := []string{"--max-usd", "10"}
				want := checkOutput(defaultChecker, [5]int{1, 0, 0, 0, 0}, "0.000700", 0, "0.000000", fmt.Sprintf("ocr_text_id=%d pages=1 input_tokens=100 output_tokens=50 cost_usd=0.000700 outcome=clean", f.entry.ID))
				if dry {
					args = append(args, "--dry-run")
					want = checkOutput(defaultChecker, [5]int{}, "0.000000", 1, "0.320200", fmt.Sprintf("ocr_text_id=%d pages=1 input_tokens=100 output_tokens=0 cost_usd=0.320200 outcome=estimated", f.entry.ID))
				}
				code, out, errout := runCheck(t, args...)
				if code != 0 || out != want || errout != tc.note+"\n" {
					t.Fatalf("exit %d\nstdout %q\nwant   %q\nstderr %q", code, out, want, errout)
				}
			})
		}
	}
}

func TestCheckCommand_EmptyGateRefusesVersionedCaptures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, checkFixture)
	}{
		{"format 2", func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0700), strayCapture+".json", []byte(`{"format_version":2,"intent_id":"`), 0600)
		}},
		{"unknown version", func(t *testing.T, f checkFixture) {
			writeCapture(t, captureDirectory(t, f, 0700), strayCapture+".json", []byte(`{"operation":"get","body":"","format_version":3}`), 0644)
		}},
		{"journal row", func(t *testing.T, f checkFixture) {
			f.uncertainSubmission(t, "batch", strings.Repeat("ef", 16))
			if _, err := f.pool.Exec(context.Background(), `INSERT INTO ocr_check_batch_replay (submission_id, attempt_ids, account_fingerprint) SELECT submission_id, array_agg(id ORDER BY id), repeat('a', 32) FROM ocr_check_attempt GROUP BY submission_id`); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		for _, dry := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s dry %v", tc.name, dry), func(t *testing.T) {
				f := newCheckFixture(t)
				tc.prepare(t, f)
				args := []string{"--max-usd", "10"}
				if dry {
					args = append(args, "--dry-run")
				}
				code, _, errout := runCheck(t, args...)
				if code != 1 || !strings.Contains(errout, "batch response gate_missing") {
					t.Fatalf("exit %d: %s", code, errout)
				}
				if calls := f.provider.requests(); len(calls) != 0 {
					t.Fatalf("provider calls %v", calls)
				}
			})
		}
	}
}
