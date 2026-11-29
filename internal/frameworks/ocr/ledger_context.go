package ocr

import (
	"context"
	"errors"
	"os"
)

type ledgerSequence struct {
	ledger       *ledger
	bundleDevice func(*os.File) (uint64, error)
}

func (l *ledger) beginWriteSequence() (*ledgerSequence, error) {
	return beginLedgerSequence(l.ctx, l)
}

func beginLedgerSequence(ctx context.Context, l *ledger) (*ledgerSequence, error) {
	if err := checkLedgerWrite(ctx); err != nil {
		return nil, err
	}
	return &ledgerSequence{ledger: l}, nil
}

func (l *ledger) appendOne(record ledgerRecord) error {
	sequence, err := l.beginWriteSequence()
	if err != nil {
		return err
	}
	return sequence.append(record)
}

func checkLedgerWrite(ctx context.Context) error {
	if ctx == nil {
		return errors.New("missing OCR context")
	}
	return ctx.Err()
}
