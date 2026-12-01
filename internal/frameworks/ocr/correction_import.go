package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type CorrectionImportResult struct {
	Key   string
	Pages int
	Edits int
}

func ImportCorrectionBatches(ctx context.Context, work string, reg *registry.Registry, code, version, run string, options AgentExportOptions) (output CorrectionImportResult, result error) {
	if !validHex(run, 32) {
		return output, errors.New("invalid correction run")
	}
	home, err := accountHome()
	if err != nil {
		return output, err
	}
	managed, err := managedForHome(home, false)
	if err != nil {
		return output, err
	}
	l, err := openLedgerWithContext(ctx, managed, work, time.Now)
	if err != nil {
		return output, correctionImportPhase("ledger", err)
	}
	defer func() { result = errors.Join(result, l.Close()) }()
	return importCorrectionWithLedger(ctx, l, reg, code, version, run, options, time.Now)
}

func importCorrectionWithLedger(ctx context.Context, l *ledger, reg *registry.Registry, code, version, run string, options AgentExportOptions, now func() time.Time) (CorrectionImportResult, error) {
	var output CorrectionImportResult
	if l == nil || reg == nil || now == nil || !validHex(run, 32) {
		return output, errors.New("invalid correction import")
	}
	completed, err := completedAgentRun(l, run)
	if err != nil {
		return output, correctionImportPhase("ledger", err)
	}
	if completed != nil {
		if completed.Kind != "ocr_correction" {
			return output, correctionImportPhase("ledger", errors.New("correction run belongs to another operation"))
		}
		recovered, e := recoverAgentOutcome(ctx, l, reg, code, version, options, *completed)
		if e != nil {
			return output, correctionImportPhase("recover", e)
		}
		return CorrectionImportResult{Key: recovered.key, Pages: recovered.pages, Edits: recovered.edits}, nil
	}
	if err = rejectUsedCorrectionRun(l, run); err != nil {
		return output, correctionImportPhase("ledger", err)
	}
	handoff, err := readCorrectionHandoff(l.work, run, code, version)
	if err != nil {
		return output, correctionImportPhase("handoff", err)
	}
	if err = rejectAgentHandoffOutcome(l, handoff); err != nil {
		return output, correctionImportPhase("handoff", err)
	}
	state := &verifiedAgentState{}
	output, err = importCorrectionLocked(ctx, l, reg, code, version, run, options, handoff, state, now)
	if state.committed {
		return output, err
	}
	return finishCorrectionImport(l, state, output, err)
}

func rejectUsedCorrectionRun(l *ledger, run string) error {
	for _, record := range l.records {
		if record.AgentRunID == run {
			return errors.New("correction run already completed")
		}
	}
	exists, err := checkedAgentPath(filepath.Join(l.work, "ocr"), []string{"correction-results", run})
	if err != nil {
		return err
	}
	if exists {
		return errors.New("correction run already used")
	}
	return nil
}

func importCorrectionLocked(ctx context.Context, l *ledger, reg *registry.Registry, code, version, run string, options AgentExportOptions, candidate agentHandoff, state *verifiedAgentState, now func() time.Time) (CorrectionImportResult, error) {
	var output CorrectionImportResult
	in, err := importCorrectionInputs(ctx, l, reg, code, version, candidate.InputManifestSHA256, options)
	if err != nil {
		return output, correctionImportPhase("source", err)
	}
	_, recipe, err := encodeCorrectionRecipe()
	if err != nil {
		return output, err
	}
	batches, _, err := encodeCorrectionBatches(run, in.vision, in.sourceDigest, recipe, correctionTermsID, in.termsDigest, in.findings)
	if err != nil {
		return output, correctionImportPhase("batches", err)
	}
	var parsed correctionBatches
	if json.Unmarshal(batches, &parsed) != nil {
		return output, correctionImportPhase("batches", errors.New("invalid verified correction batches"))
	}
	expected, err := newCorrectionHandoff(parsed)
	if err != nil {
		return output, err
	}
	want, e1 := json.Marshal(expected)
	got, e2 := json.Marshal(candidate)
	if e1 != nil || e2 != nil || !bytes.Equal(want, got) {
		return output, correctionImportPhase("handoff", errors.New("correction handoff does not match verified inputs"))
	}
	if err = prepareAgentHandoff(l, expected); err != nil {
		return output, correctionImportPhase("handoff", err)
	}
	*state = verifiedAgentState{handoff: expected, identityVerified: true}
	verifyDependencies := func() error {
		vision, err := readVerifiedVisionBundle(l, in.visionKey, reg.OCRProviderTerms)
		if err != nil {
			return err
		}
		if !bytes.Equal(vision.Manifest, in.vision.Manifest) || vision.InputSHA256 != in.vision.InputSHA256 {
			return errors.New("vision bundle changed")
		}
		for _, edition := range reg.Frameworks {
			if edition.Code == code && edition.Version == version && edition.OCR != nil {
				_, err = correctionInputFor(l, in.visionKey, vision, in.sourceDigest, edition.OCR.Checkers, reg.OCRProviderTerms)
				return err
			}
		}
		return errors.New("missing correction edition")
	}
	return importCorrectionVerified(l, run, in, state, now, verifyDependencies)
}

func importCorrectionVerified(l *ledger, run string, in correctionInput, state *verifiedAgentState, now func() time.Time, verifyDependencies func() error) (CorrectionImportResult, error) {
	var output CorrectionImportResult
	batches, replies, receipts, readErr := readCorrectionRun(l.work, run, in)
	readErr = correctionImportPhase("batches", readErr)
	if readErr != nil && agentFailedBatches(readErr) == nil {
		return output, readErr
	}
	at := now().UTC()
	computed, err := computeCorrection(in, run, batches, replies, receipts, at, readErr, func() { state.batchesVerified = true })
	if err != nil {
		return output, err
	}
	if correctionCompletion(l, computed.key) != nil {
		return output, errors.New("correction already completed")
	}
	record := correctionRecordFor(in, computed, at)
	if err = l.checkAppendBatch([]ledgerRecord{record}); err != nil {
		return output, correctionImportPhase("ledger", err)
	}
	record.RunID, record.Previous, record.Sequence = l.runID, l.head, uint64(len(l.records))
	evidence, bundle, err := correctionBundleFiles(l, in, computed, record)
	if err != nil {
		return output, err
	}
	seq, err := l.beginWriteSequence()
	if err != nil {
		return output, correctionImportPhase("ledger", err)
	}
	current, err := readBundle(l.work, "vision", in.visionKey)
	if err != nil || !bytes.Equal(current.Manifest, in.vision.Manifest) || current.InputSHA256 != in.vision.InputSHA256 {
		return output, correctionImportPhase("vision", errors.New("vision bundle changed"))
	}
	if err = seq.publishAgentResult("correction", run, computed.key, evidence, bundle, record, verifyDependencies); err != nil {
		return output, correctionImportPhase("publish", err)
	}
	output = CorrectionImportResult{Key: computed.key, Pages: len(computed.pages), Edits: computed.rows}
	state.committed = true
	state.manifest = bytes.Clone(bundle["manifest.json"])
	return finishCorrectionImport(l, state, output, nil)
}

func finishCorrectionImport(l *ledger, state *verifiedAgentState, output CorrectionImportResult, result error) (CorrectionImportResult, error) {
	if !state.identityVerified {
		return output, result
	}
	h := state.handoff
	if result == nil {
		manifest, err := committedCorrectionManifest(l, output.Key)
		if err == nil && !bytes.Equal(manifest, state.manifest) {
			err = errors.New("committed correction manifest changed")
		}
		if err != nil {
			return output, err
		}
		digest := hashLine(state.manifest)
		h.OutputKey, h.OutputManifestSHA256 = &output.Key, &digest
	} else if state.batchesVerified {
		h.FailedBatches = []int{}
	} else {
		h.FailedBatches = agentFailedBatches(result)
	}
	state.handoff = h
	return output, errors.Join(result, writeAgentHandoff(l, state))
}

func committedCorrectionManifest(l *ledger, key string) ([]byte, error) {
	record := correctionCompletion(l, key)
	if record == nil {
		return nil, errors.New("missing correction completion")
	}
	path, err := agentBundlePath(l, *record)
	if err != nil {
		return nil, err
	}
	bundle, err := readCorrectedBundleDirectory(path, nil)
	if err != nil {
		return nil, err
	}
	return bundle.manifestBytes, nil
}
