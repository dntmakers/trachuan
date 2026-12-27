package ocr

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentRecovery_RebuildsMissingSuccessOutcome(t *testing.T) {
	t.Parallel()
	f, checkRecord := committedCorrectedCheck(t)
	at := f.at.Add(2 * time.Hour)
	vision := strings.Repeat("5", 32)
	options := failingOptions(t)
	agentImport := func(run string) (string, error) {
		result, err := importAgentWithLedger(context.Background(), f.l, f.reg, f.code, f.version, run, options, func() time.Time { return at })
		return result.Key, err
	}
	correctionImport := func(run string) (string, error) {
		result, err := importCorrectionWithLedger(context.Background(), f.l, f.reg, f.code, f.version, run, options, func() time.Time { return at })
		return result.Key, err
	}
	for _, tc := range []struct {
		name, run, key string
		importer       func(string) (string, error)
		other          func(string) (string, error)
	}{
		{"vision_check", vision, completionKey(t, f, vision), agentImport, correctionImport},
		{"correction", f.correction.AgentRunID, f.correction.CorrectionKey, correctionImport, agentImport},
		{"corrected_check", checkRecord.AgentRunID, checkRecord.CheckKey, agentImport, correctionImport},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(f.work, "ocr", "handoff-results", tc.run+".json")
			original, err := os.ReadFile(path)
			if err == nil {
				if err = os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			for _, dir := range []string{"agent", "correction"} {
				if err = os.RemoveAll(filepath.Join(f.work, "ocr", dir, tc.run)); err != nil {
					t.Fatal(err)
				}
			}
			before := len(f.l.records)
			if _, err = tc.other(tc.run); err == nil {
				t.Fatal("another operation recovered the run")
			}
			key, err := tc.importer(tc.run)
			if err != nil || key != tc.key || len(f.l.records) != before {
				t.Fatalf("recovery key=%s want=%s records=%d/%d err=%v", key, tc.key, len(f.l.records), before, err)
			}
			outcome := f.outcome(t, tc.run)
			rebuilt, err := os.ReadFile(path)
			if err != nil || outcome.Operation != tc.name || outcome.OutputKey == nil || *outcome.OutputKey != tc.key || outcome.OutputManifestSHA256 == nil || len(outcome.FailedBatches) != 0 {
				t.Fatalf("unexpected outcome %s: %v", rebuilt, err)
			}
			if original != nil && !bytes.Equal(original, rebuilt) {
				t.Fatalf("rebuilt outcome %s differs from %s", rebuilt, original)
			}
			if _, err = tc.importer(tc.run); err == nil || len(f.l.records) != before {
				t.Fatal("accepted a completed run with an outcome")
			}
		})
	}
	if err := os.Remove(filepath.Join(f.work, "ocr", "handoff-results", checkRecord.AgentRunID+".json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.work, "ocr", "agent-results", checkRecord.AgentRunID, "check.json"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := agentImport(checkRecord.AgentRunID); err == nil {
		t.Fatal("recovered an unproven completion")
	}
	if _, err := os.Lstat(filepath.Join(f.work, "ocr", "handoff-results", checkRecord.AgentRunID+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrote an outcome for an unproven completion: %v", err)
	}
}

func completionKey(t *testing.T, f *correctedFixture, run string) string {
	t.Helper()
	for _, r := range f.l.records {
		if r.Kind == "agent_check" && r.AgentRunID == run {
			return r.CheckKey
		}
	}
	t.Fatal("missing completion")
	return ""
}
