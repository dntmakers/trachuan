package ocr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func ExportCorrectedCheckBatches(ctx context.Context, work string, reg *registry.Registry, code, version, handoff string, options AgentExportOptions) (run string, count int, result error) {
	home, err := accountHome()
	if err != nil {
		return "", 0, err
	}
	managed, err := managedForHome(home, false)
	if err != nil {
		return "", 0, err
	}
	l, err := openLedgerWithContext(ctx, managed, work, time.Now)
	if err != nil {
		return "", 0, err
	}
	defer func() { result = errors.Join(result, l.Close()) }()
	return exportCorrectedCheckLocked(ctx, l, reg, code, version, handoff, options, time.Now())
}

func exportCorrectedCheckLocked(ctx context.Context, l *ledger, reg *registry.Registry, code, version, handoff string, options AgentExportOptions, now time.Time) (string, int, error) {
	if l == nil || reg == nil {
		return "", 0, errors.New("missing export state")
	}
	if err := cleanupCompletedAgentExports(l); err != nil {
		return "", 0, err
	}
	request, err := readHandoffRequest(l.work, handoff, code, version, "corrected_check")
	if err != nil {
		return "", 0, err
	}
	in, err := correctedCheckInputs(ctx, l, reg, code, version, request.InputManifestSHA256, options)
	if err != nil {
		return "", 0, err
	}
	if now.Before(in.termsStart) || !now.Before(in.termsEnd) {
		return "", 0, errors.New("corrected check terms window closed")
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return "", 0, err
	}
	run := hex.EncodeToString(id[:])
	if err = ensureCorrectionRunUnused(l, run); err != nil {
		return "", 0, err
	}
	batches, n, err := encodeReadingBatches(run, in.check.reading, in.check.recipeDigest, in.check.termsID, in.check.terms)
	if err != nil {
		return "", 0, err
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		return "", 0, err
	}
	if err = seq.publishReadingExport(run, in.check.reading, in.vision, batches); err != nil {
		return "", 0, err
	}
	return run, n, nil
}
