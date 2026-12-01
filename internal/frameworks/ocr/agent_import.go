package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func ImportAgentBatches(ctx context.Context, work string, reg *registry.Registry, code, version, run string, options AgentExportOptions) (output AgentImportResult, result error) {
	if !validHex(run, 32) {
		return output, errors.New("invalid agent run")
	}
	home, err := accountHome()
	if err != nil {
		return output, err
	}
	return importAgentForHome(ctx, home, work, reg, code, version, run, options)
}

func importAgentForHome(ctx context.Context, home, work string, reg *registry.Registry, code, version, run string, options AgentExportOptions) (output AgentImportResult, result error) {
	managed, err := managedForHome(home, false)
	if err != nil {
		return output, err
	}
	l, err := openLedgerWithContext(ctx, managed, work, time.Now)
	if err != nil {
		return output, err
	}
	defer func() { result = errors.Join(result, l.Close()) }()
	return importAgentWithLedger(ctx, l, reg, code, version, run, options, time.Now)
}

func importAgentWithLedger(ctx context.Context, l *ledger, reg *registry.Registry, code, version, run string, options AgentExportOptions, now func() time.Time) (AgentImportResult, error) {
	var output AgentImportResult
	completed, err := completedAgentRun(l, run)
	if err != nil {
		return output, err
	}
	if completed != nil {
		if completed.Kind != "agent_check" {
			return output, errors.New("agent run belongs to another operation")
		}
		recovered, e := recoverAgentOutcome(ctx, l, reg, code, version, options, *completed)
		if e != nil {
			return output, e
		}
		return AgentImportResult{Key: recovered.key, Verdict: recovered.verdict, Pages: recovered.pages, Findings: recovered.findings, DroppedEqual: recovered.dropped}, nil
	}
	handoff, err := readAgentHandoff(l.work, run, code, version)
	if err != nil {
		return output, err
	}
	if err = rejectAgentHandoffOutcome(l, handoff); err != nil {
		return output, err
	}
	verified := &verifiedAgentState{}
	var result error
	if handoff.Operation == "corrected_check" {
		output, result = importCorrectedCheckLocked(ctx, l, reg, code, version, run, options, handoff, verified, now)
	} else {
		options.handoffCandidate = &handoff
		options.handoffState = verified
		output, result = importAgentLocked(ctx, l, reg, code, version, run, options, now)
	}
	if verified.committed {
		return output, result
	}
	return finishAgentImport(l, verified, output, result)
}

func finishAgentImport(l *ledger, verified *verifiedAgentState, output AgentImportResult, result error) (AgentImportResult, error) {
	if !verified.identityVerified {
		return output, result
	}
	handoff := verified.handoff
	if result == nil {
		var bundle bundleContents
		var e error
		if record := agentCompletion(l, output.Key); record != nil {
			var path string
			path, e = agentBundlePath(l, *record)
			if e == nil {
				bundle, e = readBundleDirectory(path, "check")
			}
		} else {
			e = errors.New("missing agent completion")
		}
		if e != nil {
			result = e
			if verified.batchesVerified {
				handoff.FailedBatches = []int{}
			} else {
				handoff.FailedBatches = nil
			}
		} else {
			digest := hashLine(bundle.Manifest)
			handoff.OutputKey, handoff.OutputManifestSHA256 = &output.Key, &digest
			handoff.Verdict, handoff.FindingCount, handoff.DroppedEqual = &output.Verdict, &output.Findings, &output.DroppedEqual
		}
	} else if verified.batchesVerified {
		handoff.FailedBatches = []int{}
	} else {
		handoff.FailedBatches = agentFailedBatches(result)
	}
	verified.handoff = handoff
	result = errors.Join(result, writeAgentHandoff(l, verified))
	return output, result
}

func importAgentLocked(ctx context.Context, l *ledger, reg *registry.Registry, code, version, run string, options AgentExportOptions, now func() time.Time) (AgentImportResult, error) {
	var output AgentImportResult
	if reg == nil || l == nil || !validHex(run, 32) {
		return output, errors.New("invalid agent import")
	}
	if err := cleanupCompletedAgentExports(l); err != nil {
		return output, err
	}
	if err := rejectUsedAgentRun(l, run); err != nil {
		return output, err
	}
	var edition *registry.Framework
	for i := range reg.Frameworks {
		f := &reg.Frameworks[i]
		if f.Code == code && f.Version == version {
			if edition != nil {
				return output, errors.New("duplicate edition")
			}
			edition = f
		}
	}
	if edition == nil || edition.OCR == nil {
		return output, errors.New("missing OCR edition")
	}
	term, ok := reg.OCRProviderTerms[agentTermsID]
	if !ok {
		return output, errors.New("missing agent terms")
	}
	start, err := time.Parse("2006-01-02", term.ApprovedOn)
	if err != nil {
		return output, err
	}
	end, err := time.Parse("2006-01-02", term.ReviewUntil)
	if err != nil {
		return output, err
	}
	end = end.AddDate(0, 0, 1)
	terms, err := agentExportTerms(reg, *edition, start)
	if err != nil {
		return output, err
	}
	var file *registry.File
	for i := range edition.Files {
		f := &edition.Files[i]
		if f.Path == edition.OCR.Source {
			if file != nil {
				return output, errors.New("duplicate PDF")
			}
			file = f
		}
	}
	if file == nil || file.Format != "pdf" || options.ReadPDF == nil {
		return output, errors.New("missing OCR PDF")
	}
	pdf, err := options.ReadPDF(*file)
	if err != nil {
		return output, err
	}
	if int64(len(pdf)) != file.Size || hashLine(pdf) != file.SHA256 {
		return output, errors.New("OCR PDF mismatch")
	}
	e := captureEdition{row: captureRow{SchemaVersion: 1, Code: code, Version: version, PDFSHA256: file.SHA256}, edition: *edition, pdf: pdf}
	row, err := captureVisionSelection(ctx, l, e, reg.OCRProviderTerms, options.Count, options.Layout, options.Renderer)
	if err != nil {
		return output, err
	}
	if row.Vision.Status != "verified" || row.Vision.ManifestSHA256 == nil {
		return output, errors.New("vision bundle not verified")
	}
	vision, err := readBundle(l.work, "vision", row.visionKey)
	if err != nil {
		return output, err
	}
	if hashLine(vision.Manifest) != *row.Vision.ManifestSHA256 {
		return output, errors.New("vision bundle changed")
	}
	if options.handoffCandidate != nil && options.handoffState != nil {
		_, recipe, e := encodeAgentCheckerRecipe()
		if e != nil {
			return output, e
		}
		canonical, _, e := encodeAgentBatches(run, vision, recipe, agentTermsID, terms)
		if e != nil {
			return output, e
		}
		var batches agentBatches
		if json.Unmarshal(canonical, &batches) != nil {
			return output, errors.New("invalid verified batches")
		}
		expected, e := newAgentHandoff(batches)
		if e != nil {
			return output, e
		}
		want, e1 := json.Marshal(expected)
		got, e2 := json.Marshal(options.handoffCandidate)
		if e1 != nil || e2 != nil || !bytes.Equal(want, got) {
			return output, errors.New("agent handoff does not match verified vision")
		}
		if e = prepareAgentHandoff(l, expected); e != nil {
			return output, e
		}
		*options.handoffState = verifiedAgentState{handoff: expected, identityVerified: true}
	}
	return importAgentVerifiedWithState(l, run, row.visionKey, vision, terms, start, end, now, options.handoffState, func() {
		if options.handoffState != nil && options.handoffState.identityVerified {
			options.handoffState.batchesVerified = true
		}
	})
}
