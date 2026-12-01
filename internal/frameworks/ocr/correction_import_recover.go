package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func recoverCorrectionHandoff(ctx context.Context, l *ledger, reg *registry.Registry, code, version string, options AgentExportOptions, record ledgerRecord) (CorrectionImportResult, error) {
	var output CorrectionImportResult
	in, err := importCorrectionInputs(ctx, l, reg, code, version, record.SourceCheckManifestSHA256, options)
	if err != nil {
		return output, correctionImportPhase("source", err)
	}
	for _, edition := range reg.Frameworks {
		if edition.Code != code || edition.Version != version || edition.OCR == nil {
			continue
		}
		bound, err := proofCorrection(l, record, in.visionKey, edition.OCR.Checkers, reg.OCRProviderTerms)
		if err != nil {
			return output, err
		}
		path, err := agentBundlePath(l, record)
		if err != nil {
			return output, err
		}
		bundle, err := readCorrectedBundleDirectory(path, nil)
		if err != nil || hashLine(bundle.manifestBytes) != bound.manifestSHA256 {
			return output, errors.New("correction bundle changed")
		}
		var parsed correctionBatches
		if err = json.Unmarshal(bundle.batches, &parsed); err != nil {
			return output, err
		}
		handoff, err := newCorrectionHandoff(parsed)
		if err != nil || handoff.Code != code || handoff.Version != version || handoff.InputManifestSHA256 != record.SourceCheckManifestSHA256 {
			return output, errors.New("invalid correction completion handoff")
		}
		if err = rejectAgentHandoffOutcome(l, handoff); err != nil {
			return output, err
		}
		output = CorrectionImportResult{Key: record.CorrectionKey, Pages: len(bound.pages), Edits: bytes.Count(bundle.edits, []byte{'\n'})}
		state := &verifiedAgentState{handoff: handoff, identityVerified: true, batchesVerified: true, committed: true, manifest: bundle.manifestBytes}
		return finishCorrectionImport(l, state, output, nil)
	}
	return output, errors.New("missing correction edition")
}
