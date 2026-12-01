package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type recoveredRun struct {
	key      string
	pages    int
	verdict  string
	findings int
	dropped  int
	edits    int
}

func completedAgentRun(l *ledger, run string) (*ledgerRecord, error) {
	var found *ledgerRecord
	for i := range l.records {
		if l.records[i].AgentRunID != run {
			continue
		}
		if _, _, ok := agentCompletionOperation(l.records[i]); !ok || found != nil {
			return nil, errors.New("invalid completed agent run")
		}
		found = &l.records[i]
	}
	return found, nil
}

func editionVision(ctx context.Context, l *ledger, reg *registry.Registry, code, version string, options AgentExportOptions) (*registry.Framework, string, bundleContents, error) {
	var edition *registry.Framework
	for i := range reg.Frameworks {
		f := &reg.Frameworks[i]
		if f.Code == code && f.Version == version {
			if edition != nil {
				return nil, "", bundleContents{}, errors.New("duplicate edition")
			}
			edition = f
		}
	}
	if edition == nil || edition.OCR == nil {
		return nil, "", bundleContents{}, errors.New("missing OCR edition")
	}
	var file *registry.File
	for i := range edition.Files {
		f := &edition.Files[i]
		if f.Path == edition.OCR.Source {
			if file != nil {
				return nil, "", bundleContents{}, errors.New("duplicate PDF")
			}
			file = f
		}
	}
	if file == nil || file.Format != "pdf" || options.ReadPDF == nil {
		return nil, "", bundleContents{}, errors.New("missing OCR PDF")
	}
	pdf, err := options.ReadPDF(*file)
	if err != nil {
		return nil, "", bundleContents{}, err
	}
	if int64(len(pdf)) != file.Size || hashLine(pdf) != file.SHA256 {
		return nil, "", bundleContents{}, errors.New("OCR PDF mismatch")
	}
	e := captureEdition{row: captureRow{SchemaVersion: 1, Code: code, Version: version, PDFSHA256: file.SHA256}, edition: *edition, pdf: pdf}
	row, err := captureVisionSelection(ctx, l, e, reg.OCRProviderTerms, options.Count, options.Layout, options.Renderer)
	if err != nil {
		return nil, "", bundleContents{}, err
	}
	if row.Vision.Status != "verified" || row.Vision.ManifestSHA256 == nil {
		return nil, "", bundleContents{}, errors.New("vision bundle not verified")
	}
	vision, err := readBundle(l.work, "vision", row.visionKey)
	if err != nil {
		return nil, "", bundleContents{}, err
	}
	if hashLine(vision.Manifest) != *row.Vision.ManifestSHA256 {
		return nil, "", bundleContents{}, errors.New("vision bundle changed")
	}
	return edition, row.visionKey, vision, nil
}

func recoverAgentOutcome(ctx context.Context, l *ledger, reg *registry.Registry, code, version string, options AgentExportOptions, record ledgerRecord) (recoveredRun, error) {
	var out recoveredRun
	if l == nil || reg == nil {
		return out, errors.New("invalid agent recovery")
	}
	operation, key, ok := agentCompletionOperation(record)
	if !ok {
		return out, errors.New("invalid agent completion")
	}
	edition, visionKey, vision, err := editionVision(ctx, l, reg, code, version, options)
	if err != nil {
		return out, err
	}
	path, err := agentBundlePath(l, record)
	if err != nil {
		return out, err
	}
	var handoff agentHandoff
	var manifest []byte
	var bound *boundCheck
	switch operation {
	case "correction":
		correction, e := proofCorrection(l, record, visionKey, edition.OCR.Checkers, reg.OCRProviderTerms)
		if e != nil {
			return out, e
		}
		bundle, e := readCorrectedBundleDirectory(path, nil)
		if e != nil || hashLine(bundle.manifestBytes) != correction.manifestSHA256 {
			return out, errors.New("correction bundle changed")
		}
		var parsed correctionBatches
		if e = json.Unmarshal(bundle.batches, &parsed); e != nil {
			return out, e
		}
		if handoff, e = newCorrectionHandoff(parsed); e != nil || handoff.InputManifestSHA256 != record.SourceCheckManifestSHA256 {
			return out, errors.New("invalid correction completion handoff")
		}
		manifest, out.pages, out.edits = bundle.manifestBytes, len(correction.pages), bytes.Count(bundle.edits, []byte{'\n'})
	case "vision_check", "corrected_check":
		if operation == "vision_check" {
			bound, err = proofCheck(l, visionKey, key, reg.OCRProviderTerms)
		} else {
			bound, err = proofCorrectedCheck(l, record, visionKey, edition.OCR.Checkers, reg.OCRProviderTerms)
		}
		if err != nil {
			return out, err
		}
		bundle, e := readBundleDirectory(path, "check")
		if e != nil || hashLine(bundle.Manifest) != bound.binding.CheckManifestSHA256 || bound.result == nil {
			return out, errors.New("agent check bundle changed")
		}
		members, e := readAgentCheckMembers(path, bundle.Check)
		if e != nil {
			return out, e
		}
		var parsed agentBatches
		if e = json.Unmarshal(members.batches, &parsed); e != nil {
			return out, e
		}
		if handoff, e = newAgentHandoff(parsed); e != nil || handoff.Operation != operation || (operation == "vision_check" && handoff.InputManifestSHA256 != hashLine(vision.Manifest)) || (operation == "corrected_check" && handoff.InputManifestSHA256 != record.CorrectedManifestSHA256) {
			return out, errors.New("invalid agent completion handoff")
		}
		result := bound.result
		manifest, out.pages, out.verdict, out.findings, out.dropped = bundle.Manifest, len(result.Coverage), result.Verdict, len(result.Findings), result.DroppedEqual
		handoff.Verdict, handoff.FindingCount, handoff.DroppedEqual = &out.verdict, &out.findings, &out.dropped
	default:
		return out, errors.New("invalid agent operation")
	}
	if handoff.RunID != record.AgentRunID || handoff.Code != code || handoff.Version != version {
		return out, errors.New("agent completion identity mismatch")
	}
	if err = rejectAgentHandoffOutcome(l, handoff); err != nil {
		return out, err
	}
	if bound != nil {
		if err = publishReviewQueue(l, bound); err != nil {
			return out, err
		}
	}
	out.key = key
	digest := hashLine(manifest)
	handoff.OutputKey, handoff.OutputManifestSHA256 = &out.key, &digest
	return out, writeAgentHandoff(l, &verifiedAgentState{handoff: handoff, identityVerified: true, batchesVerified: true, committed: true, manifest: manifest})
}
