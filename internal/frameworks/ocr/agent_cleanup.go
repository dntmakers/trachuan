package ocr

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
)

func cleanupCompletedAgentExports(l *ledger) error {
	for _, record := range l.records {
		if record.Kind != "agent_check" {
			continue
		}
		name := filepath.Join(l.work, "ocr", "agent", ".cleanup-"+record.AgentRunID)
		if _, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		bundlePath, err := agentBundlePath(l, record)
		if err != nil {
			return err
		}
		check, err := readBundleDirectory(bundlePath, "check")
		if err != nil {
			return err
		}
		m := check.Check
		version := 2
		if record.CorrectedManifestSHA256 != "" {
			version = 3
		}
		if m.SchemaVersion != version || m.CorrectedManifestSHA256 != record.CorrectedManifestSHA256 || m.Ledger.LedgerID != l.id || m.Ledger.Sequence != int64(record.Sequence) || m.Evidence.SHA256 != record.Evidence || m.TermsID != record.TermsID || m.TermsSHA256 != record.TermsDigest {
			return errors.New("cleanup agent record mismatch")
		}
		evidence, err := readAgentEvidenceDirectory(filepath.Join(l.work, "ocr", "agent-results", record.AgentRunID), record.AgentRunID)
		if err != nil {
			return err
		}
		if evidence.CheckKey != record.CheckKey || evidence.ModelID != record.ModelID {
			return errors.New("cleanup evidence mismatch")
		}
		raw, err := encodeAgentEvidence(evidence)
		if err != nil || hashLine(raw) != record.Evidence {
			return errors.New("cleanup evidence digest mismatch")
		}
		bound := newBoundCheck(m, hashLine(check.Manifest), &evidence.Result)
		expected, err := reviewQueue(bound.binding, evidence.Result.Findings)
		if err != nil {
			return err
		}
		dir, err := releaseverify.OpenPrivateDirectory(filepath.Join(l.work, "ocr", "review"))
		if err != nil {
			return err
		}
		queue, readErr := readPrivateAt(dir, bound.binding.CheckManifestSHA256+".json", int64(len(expected)))
		closeErr := dir.Close()
		if readErr != nil || closeErr != nil || !bytes.Equal(queue, expected) {
			return errors.New("cleanup review queue mismatch")
		}
		for _, parentPath := range []string{filepath.Join(l.work, "ocr", "agent-results"), filepath.Dir(bundlePath), filepath.Join(l.work, "ocr", "review")} {
			parent, e := releaseverify.OpenPrivateDirectory(parentPath)
			if e != nil {
				return e
			}
			e = errors.Join(syncDirectory(parent), parent.Close())
			if e != nil {
				return e
			}
		}
		if err = cleanupAgentExport(l, record.AgentRunID, evidence.BatchesSHA256); err != nil {
			return err
		}
	}
	return nil
}
