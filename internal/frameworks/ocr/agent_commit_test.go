package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type commitCase struct {
	operation string
	run       string
	importer  func(string, AgentExportOptions) error
}

func commitCases(t *testing.T, f *correctedFixture, suffix string) []commitCase {
	t.Helper()
	at := f.at.Add(time.Hour)
	agent := func(run string, options AgentExportOptions) error {
		_, err := importAgentWithLedger(context.Background(), f.l, f.reg, f.code, f.version, run, options, func() time.Time { return at })
		return err
	}
	correction := func(run string, options AgentExportOptions) error {
		_, err := importCorrectionWithLedger(context.Background(), f.l, f.reg, f.code, f.version, run, options, func() time.Time { return at })
		return err
	}
	corrected := f.exportCheck(t)
	f.writeCheck(t, corrected, "sol-model"+suffix, [][]byte{f.envelope(t, corrected, corrected, "corrected_check", 1, cleanCheckResult(1))}, f.at.Add(time.Minute))
	return []commitCase{
		{"vision_check", f.visionRun(t, "vision-model"+suffix, f.at), agent},
		{"correction", f.correctionRun(t, "second-model"+suffix, f.at.Add(time.Minute)), correction},
		{"corrected_check", corrected, agent},
	}
}

func atLedgerRecordSync(t *testing.T, f *correctedFixture, action func() error) *bool {
	t.Helper()
	info, err := f.l.file.Stat()
	if err != nil {
		t.Fatal(err)
	}
	size := info.Size()
	oldSync := syncFile
	t.Cleanup(func() { syncFile = oldSync })
	fired := false
	syncFile = func(file *os.File) error {
		if err := oldSync(file); err != nil {
			return err
		}
		a, e1 := file.Stat()
		b, e2 := f.l.file.Stat()
		if fired || e1 != nil || e2 != nil || !os.SameFile(a, b) || a.Size() <= size {
			return nil
		}
		fired = true
		syncFile = oldSync
		return action()
	}
	return &fired
}

func committedManifestPath(t *testing.T, f *correctedFixture, operation, run string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(f.work, "ocr", "agent-bundles", operation, "*", run, "manifest.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("published manifest: %v %v", matches, err)
	}
	return matches[0]
}

func alteredManifest(operation string, data []byte) ([]byte, error) {
	if operation == "correction" {
		m, err := decodeCorrectionManifest(data)
		if err != nil {
			return nil, err
		}
		m.TermsID = "altered"
		altered, _, err := encodeCorrectionManifest(m)
		return altered, err
	}
	m, err := decodeCheckManifest(data)
	if err != nil {
		return nil, err
	}
	m.TermsID = "altered"
	altered, _, err := encodeCheckManifest(m)
	return altered, err
}

func (f *correctedFixture) noOutcome(t *testing.T, run string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(f.work, "ocr", "handoff-results", run+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outcome written: %v", err)
	}
}

func (f *correctedFixture) recoverOnce(t *testing.T, tc commitCase, manifest []byte) {
	t.Helper()
	before := len(f.l.records)
	if err := tc.importer(tc.run, failingOptions(t)); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	outcome := f.outcome(t, tc.run)
	if len(f.l.records) != before || outcome.Operation != tc.operation || outcome.OutputManifestSHA256 == nil || *outcome.OutputManifestSHA256 != hashLine(manifest) {
		t.Fatalf("unexpected recovery %+v records %d/%d", outcome, len(f.l.records), before)
	}
	if err := tc.importer(tc.run, failingOptions(t)); err == nil || len(f.l.records) != before {
		t.Fatal("accepted a second recovery")
	}
}

func committedMemberPath(t *testing.T, f *correctedFixture, operation, run, member string) string {
	t.Helper()
	if member == "evidence" {
		results, _, err := agentResultKinds(operation)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Join(f.work, "ocr", results, run, "replies", "1.json")
	}
	path := committedManifestPath(t, f, operation, run)
	if member == "manifest" {
		return path
	}
	if operation == "correction" {
		return filepath.Join(filepath.Dir(path), "edits.jsonl")
	}
	return filepath.Join(filepath.Dir(path), "replies", "1.json")
}

func TestAgentCommit_StopsWhenCommittedFilesChangeAfterAppend(t *testing.T) {
	f := newCorrectedFixture(t, false)
	for _, member := range []string{"manifest", "bundle", "evidence"} {
		for _, tc := range commitCases(t, f, "-"+member) {
			t.Run(member+"/"+tc.operation, func(t *testing.T) {
				var original, manifest []byte
				var path string
				fired := atLedgerRecordSync(t, f, func() error {
					var err error
					if manifest, err = os.ReadFile(committedManifestPath(t, f, tc.operation, tc.run)); err != nil {
						return err
					}
					path = committedMemberPath(t, f, tc.operation, tc.run, member)
					if original, err = os.ReadFile(path); err != nil {
						return err
					}
					changed := append([]byte(nil), original...)
					changed[len(changed)-1] ^= 1
					if member == "manifest" {
						if changed, err = alteredManifest(tc.operation, original); err != nil {
							return err
						}
					}
					return os.WriteFile(path, changed, 0600)
				})
				before := len(f.l.records)
				if err := tc.importer(tc.run, f.opts); err == nil || !*fired || len(f.l.records) != before+1 {
					t.Fatalf("fired=%t err=%v records=%d/%d", *fired, err, len(f.l.records), before)
				}
				f.noOutcome(t, tc.run)
				if _, err := os.Lstat(filepath.Join(f.work, "ocr", "review", hashLine(manifest)+".json")); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("review queue published after a committed file changed: %v", err)
				}
				if err := os.WriteFile(path, original, 0600); err != nil {
					t.Fatal(err)
				}
				f.recoverOnce(t, tc, manifest)
			})
		}
	}
}

func TestAgentCommit_UncertainAppendLeavesRecovery(t *testing.T) {
	f := newCorrectedFixture(t, false)
	outer := t
	for _, tc := range commitCases(t, f, "") {
		t.Run(tc.operation, func(t *testing.T) {
			fired := atLedgerRecordSync(t, f, func() error { return errors.New("sync failed after the record write") })
			before := len(f.l.records)
			if err := tc.importer(tc.run, f.opts); err == nil || !*fired {
				t.Fatalf("fired=%t err=%v", *fired, err)
			}
			f.noOutcome(t, tc.run)
			f.reopen(outer, f.at.Add(time.Hour))
			if len(f.l.records) != before+1 {
				t.Fatalf("records %d want %d", len(f.l.records), before+1)
			}
			manifest, err := os.ReadFile(committedManifestPath(t, f, tc.operation, tc.run))
			if err != nil {
				t.Fatal(err)
			}
			f.recoverOnce(t, tc, manifest)
		})
	}
}
