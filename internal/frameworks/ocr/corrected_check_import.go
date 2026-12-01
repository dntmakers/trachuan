package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func importCorrectedCheckLocked(ctx context.Context, l *ledger, reg *registry.Registry, code, version, run string, options AgentExportOptions, candidate agentHandoff, state *verifiedAgentState, now func() time.Time) (AgentImportResult, error) {
	var output AgentImportResult
	if l == nil || reg == nil || state == nil || now == nil || !validHex(run, 32) {
		return output, errors.New("invalid corrected check import")
	}
	if err := cleanupCompletedAgentExports(l); err != nil {
		return output, err
	}
	in, err := correctedCheckInputs(ctx, l, reg, code, version, candidate.InputManifestSHA256, options)
	if err != nil {
		return output, err
	}
	check := in.check
	batches, _, err := encodeReadingBatches(run, check.reading, check.recipeDigest, check.termsID, check.terms)
	if err != nil {
		return output, err
	}
	var parsed agentBatches
	if json.Unmarshal(batches, &parsed) != nil {
		return output, errors.New("invalid verified batches")
	}
	expected, err := newAgentHandoff(parsed)
	if err != nil {
		return output, err
	}
	want, e1 := json.Marshal(expected)
	got, e2 := json.Marshal(candidate)
	if e1 != nil || e2 != nil || !bytes.Equal(want, got) {
		return output, errors.New("agent handoff does not match verified reading")
	}
	if err = prepareAgentHandoff(l, expected); err != nil {
		return output, err
	}
	*state = verifiedAgentState{handoff: expected, identityVerified: true}
	edition, err := correctedCheckEdition(reg, code, version)
	if err != nil {
		return output, err
	}
	dependencies := func() error {
		vision, err := readVerifiedVisionBundle(l, in.visionKey, reg.OCRProviderTerms)
		if err != nil {
			return err
		}
		if !bytes.Equal(vision.Manifest, in.vision.Manifest) || vision.InputSHA256 != in.vision.InputSHA256 {
			return errors.New("vision bundle changed")
		}
		again, err := correctedCheckInputFor(l, in.visionKey, vision, check.reading.manifest, uint64(len(l.records)), edition.OCR.Checkers, reg.OCRProviderTerms)
		if err != nil {
			return err
		}
		if again.correction != in.correction || again.check.reading.input != check.reading.input || !slices.Equal(again.check.reading.pages, check.reading.pages) {
			return errors.New("corrected reading changed")
		}
		return nil
	}
	plan := agentImportPlan{check: check, vision: in.vision, dependencies: dependencies, window: func(at time.Time) (time.Time, time.Time) {
		return boundReceiptWindow(in.termsStart, in.termsEnd, in.correctionAt, at)
	}}
	return importPlanVerified(l, run, plan, now, state, func() { state.batchesVerified = true })
}
