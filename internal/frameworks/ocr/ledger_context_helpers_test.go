package ocr

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/releaseverify"
)

func initializeLedger(managed, work string, now time.Time) error {
	return initializeLedgerContext(context.Background(), managed, work, now)
}

func initLedgerForHome(home, work string, now time.Time) error {
	return initLedgerForHomeContext(context.Background(), home, work, now)
}

func openLedger(managed, work string) (*ledger, error) {
	return openLedgerWithContext(context.Background(), managed, work, time.Now)
}

func openLedgerAt(managed, work string, now time.Time) (*ledger, error) {
	return openLedgerWithContext(context.Background(), managed, work, func() time.Time { return now })
}

func abandonForHome(home, work, id string, now time.Time) error {
	return abandonForHomeContext(context.Background(), home, work, id, func() time.Time { return now })
}

func pageDir(work string) (string, error) {
	sequence, err := beginLedgerSequence(context.Background(), nil)
	if err != nil {
		return "", err
	}
	return sequence.pageDir(work)
}

func publishState(path string, data []byte, replace bool) error {
	sequence, err := beginLedgerSequence(context.Background(), nil)
	if err != nil {
		return err
	}
	return sequence.publishState(path, data, replace)
}

func writeCheckpointAt(dir *os.File, id string, index uint64, head string) error {
	sequence, err := beginLedgerSequence(context.Background(), nil)
	if err != nil {
		return err
	}
	return sequence.writeCheckpointAt(dir, id, index, head)
}

func writeExclusive(path string, data []byte) error {
	dir, err := releaseverify.OpenPrivateDirectory(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	sequence, err := beginLedgerSequence(context.Background(), nil)
	if err != nil {
		return err
	}
	return sequence.writeExclusiveAt(dir, filepath.Base(path), data)
}

func saveCheckEvidence(l *ledger, id string, key checkerKey, receipt countReceipt, pages []Page, usage ClaudeUsage, result *validatedCheck, failure string, now time.Time) (string, error) {
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return "", err
	}
	return sequence.saveCheckEvidence(id, key, receipt, pages, usage, result, failure, now)
}

func persistCheckEvidence(l *ledger, attempt ledgerRecord, evidence checkEvidence) (string, error) {
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return "", err
	}
	return sequence.persistCheckEvidence(attempt, evidence)
}

func (l *ledger) complete(id string, input, output int64, now time.Time) error {
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	return sequence.complete(id, input, output, now)
}

func (l *ledger) append(record ledgerRecord) error {
	return l.appendOne(record)
}

func (l *ledger) abandon(id string, now time.Time) error {
	return l.abandonContext(context.Background(), id, now)
}
