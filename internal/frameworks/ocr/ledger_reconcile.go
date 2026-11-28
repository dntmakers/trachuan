package ocr

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

func verifyCallDirectory(work string, attempts map[string]ledgerAttempt) error {
	path := filepath.Join(work, "ocr", "calls")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return errors.New("cannot inspect checker evidence directory")
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) > 100_000 {
		return errors.New("invalid checker evidence directory")
	}
	for _, name := range names {
		if strings.HasPrefix(name, ".ocr-state-") {
			if err := removePageTemporary(dir, name); err != nil {
				return err
			}
			continue
		}
		if !strings.HasSuffix(name, ".json") {
			return errors.New("invalid checker evidence filename")
		}
		id := strings.TrimSuffix(name, ".json")
		attempt, ok := attempts[id]
		if !validHex(id, 32) || !ok || attempt.record.Kind != "claude" {
			return errors.New("unanchored checker evidence")
		}
	}
	return nil
}

func (l *ledger) reconcilePublishedEvidence(now time.Time) error {
	attempts, err := l.attempts()
	if err != nil {
		return err
	}
	if err := verifyCallDirectory(l.work, attempts); err != nil {
		return err
	}
	for _, record := range l.records {
		if record.Kind != "claude" {
			continue
		}
		attempt := attempts[record.ID]
		if attempt.finished || attempt.abandoned || attempt.state == stateDamaged || attempt.superseded || attempt.evidence == "" {
			continue
		}
		path := filepath.Join(l.work, "ocr", "calls", record.ID+".json")
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			continue
		} else if statErr != nil {
			return errors.New("cannot inspect checker evidence")
		}
		evidence, digest, readErr := readCheckEvidence(l.work, record)
		if readErr != nil || digest != attempt.evidence {
			return errors.New("invalid checker evidence")
		}
		_, pricingErr := checkerCost(evidence.Usage.Input, evidence.Usage.Output)
		if evidence.Usage.CacheRead != 0 || evidence.Usage.CacheCreation != 0 || pricingErr != nil {
			dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
			if err != nil {
				return err
			}
			err = syncDirectory(dir)
			_ = dir.Close()
			if err != nil {
				return err
			}
			if err := l.unpriced(record.ID, now); err != nil {
				return err
			}
			continue
		}
		dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
		if err != nil {
			return err
		}
		err = syncDirectory(dir)
		_ = dir.Close()
		if err != nil {
			return err
		}
		if err := l.complete(record.ID, evidence.Usage.Input, evidence.Usage.Output, now); err != nil {
			return err
		}
	}
	return nil
}
