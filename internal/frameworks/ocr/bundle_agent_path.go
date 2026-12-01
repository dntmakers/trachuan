package ocr

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"danny.vn/trachuan/internal/releaseverify"
	"golang.org/x/sys/unix"
)

func agentBundlePath(l *ledger, record ledgerRecord) (string, error) {
	path, legacy, err := agentBundleLocation(l, record)
	if err != nil {
		return "", err
	}
	if !legacy {
		return path, nil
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

func agentCompletionOperation(record ledgerRecord) (string, string, bool) {
	switch record.Kind {
	case "agent_check":
		if record.CorrectedManifestSHA256 != "" {
			return "corrected_check", record.CheckKey, true
		}
		return "vision_check", record.CheckKey, true
	case "ocr_correction":
		return "correction", record.CorrectionKey, true
	}
	return "", "", false
}

func agentBundleLocation(l *ledger, record ledgerRecord) (string, bool, error) {
	operation, key, ok := agentCompletionOperation(record)
	if l == nil || !ok || !validHex(key, 64) || !validHex(record.AgentRunID, 32) || record.Sequence >= uint64(len(l.records)) || l.records[record.Sequence] != record {
		return "", false, errors.New("invalid agent completion")
	}
	path := filepath.Join(l.work, "ocr", "agent-bundles", operation, key, record.AgentRunID)
	exists, err := checkedAgentPath(filepath.Join(l.work, "ocr"), []string{"agent-bundles", operation, key, record.AgentRunID})
	if err != nil {
		return "", false, err
	}
	if exists {
		return path, false, nil
	}
	if operation != "vision_check" {
		return "", false, os.ErrNotExist
	}
	path = filepath.Join(l.work, "ocr", "check", record.CheckKey)
	exists, err = checkedAgentPath(filepath.Join(l.work, "ocr"), []string{"check", record.CheckKey})
	if err != nil {
		return "", false, err
	}
	if !exists {
		return "", false, os.ErrNotExist
	}
	return path, true, nil
}

func checkedAgentPath(root string, parts []string) (bool, error) {
	dir, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		return false, err
	}
	defer func() { _ = dir.Close() }()
	for _, part := range parts {
		var st unix.Stat_t
		if err = unix.Fstatat(int(dir.Fd()), part, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			if errors.Is(err, unix.ENOENT) {
				return false, nil
			}
			return false, fmt.Errorf("inspect agent bundle: %w: %w", releaseverify.ErrPrivateIO, err)
		}
		if st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&07777 != 0700 || st.Uid != uint32(unix.Getuid()) {
			return false, fmt.Errorf("invalid agent bundle directory: %w", releaseverify.ErrUnsafePath)
		}
		next, e := sealDirectory(dir, part, false)
		if e != nil {
			return false, e
		}
		if e = releaseverify.ValidatePrivateDirectory(next); e != nil {
			_ = next.Close()
			return false, e
		}
		if e = dir.Close(); e != nil {
			_ = next.Close()
			return false, e
		}
		dir = next
	}
	return true, nil
}

func agentCompletion(l *ledger, key string) *ledgerRecord {
	return completionFor(l, "agent_check", key)
}

func correctionCompletion(l *ledger, key string) *ledgerRecord {
	return completionFor(l, "ocr_correction", key)
}

func completionFor(l *ledger, kind, key string) *ledgerRecord {
	for i := range l.records {
		if _, k, ok := agentCompletionOperation(l.records[i]); ok && l.records[i].Kind == kind && k == key {
			return &l.records[i]
		}
	}
	return nil
}
