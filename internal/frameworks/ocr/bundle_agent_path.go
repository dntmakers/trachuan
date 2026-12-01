package ocr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
)

func agentBundlePath(l *ledger, record ledgerRecord) (string, error) {
	if l == nil || record.Kind != "agent_check" || !validHex(record.CheckKey, 64) || !validHex(record.AgentRunID, 32) || record.Sequence >= uint64(len(l.records)) || l.records[record.Sequence] != record {
		return "", errors.New("invalid agent completion")
	}
	path := filepath.Join(l.work, "ocr", "agent-bundles", "vision_check", record.CheckKey, record.AgentRunID)
	if _, err := os.Lstat(path); err == nil {
		return path, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	path = filepath.Join(l.work, "ocr", "check", record.CheckKey)
	parent, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	if err = parent.Close(); err != nil {
		return "", err
	}
	bundle, err := readBundleDirectory(path, "check")
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return "", err
	}
	m := bundle.Check
	if m.SchemaVersion != 2 || m.Ledger.LedgerID != l.id || m.Ledger.Sequence != int64(record.Sequence) || m.Ledger.SHA256 != hashLine(raw) || m.Evidence.SHA256 != record.Evidence || m.TermsID != record.TermsID || m.TermsSHA256 != record.TermsDigest {
		return "", errors.New("legacy agent bundle record mismatch")
	}
	return path, nil
}

func agentCompletion(l *ledger, key string) *ledgerRecord {
	for i := range l.records {
		if l.records[i].Kind == "agent_check" && l.records[i].CheckKey == key {
			return &l.records[i]
		}
	}
	return nil
}
