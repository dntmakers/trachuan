package ocr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

func (l *ledger) recoverUnsent(now time.Time) error {
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	approved, closed := map[string]bool{}, map[string]bool{}
	for _, record := range l.records {
		switch record.Kind {
		case "body_approved":
			approved[record.Parent] = true
		case "not_sent":
			closed[record.Parent] = true
		}
	}
	for _, record := range l.records {
		if record.Kind != "send" || record.Operation == "oauth" || approved[record.ID] || closed[record.ID] {
			continue
		}
		if record.Parent != "" {
			attempt, ok := attempts[record.Parent]
			if !ok || attempt.finished || attempt.abandoned || attempt.evidence != "" || attempt.pageEvidence != "" {
				continue
			}
			exists, err := hasAttemptFile(l.work, attempt.record)
			if err != nil {
				return err
			}
			if exists {
				continue
			}
		}
		if err := l.append(ledgerRecord{Kind: "not_sent", ID: record.Parent, Parent: record.ID, At: now.UTC().Format(time.RFC3339Nano)}); err != nil {
			return err
		}
	}
	return nil
}

func hasAttemptFile(work string, attempt ledgerRecord) (bool, error) {
	if attempt.Kind == "claude" {
		_, err := os.Lstat(filepath.Join(work, "ocr", "calls", attempt.ID+".json"))
		if err == nil {
			return true, nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	path := filepath.Join(work, "ocr", "pages")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) > 100_000 {
		return false, errors.New("invalid OCR page directory")
	}
	for _, name := range names {
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		data, err := releaseverify.ReadPrivateFile(filepath.Join(path, name), 50_000_000)
		if err != nil {
			return false, err
		}
		var page pageReading
		if json.Unmarshal(data, &page) != nil {
			return false, errors.New("invalid OCR page file")
		}
		if page.Attempt == attempt.ID {
			return true, nil
		}
	}
	return false, nil
}
