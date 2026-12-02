package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

type correctionInput struct {
	visionKey     string
	vision        bundleContents
	sourceDigest  string
	findings      []checkFinding
	termsDigest   string
	termsStart    time.Time
	termsEnd      time.Time
	inputAt       time.Time
	proofSequence uint64
	pages         []bundlePage
	inputSHA256   string
	depth         int
	links         []chainLink
}

func (in correctionInput) baseBundle() bundleContents {
	return correctionBase{pages: in.pages, inputSHA256: in.inputSHA256}.bundle(in.vision)
}

type correctionOutput struct {
	key           string
	model         string
	batches       []byte
	replies       [][]byte
	edits         []byte
	rows          int
	pages         []bundlePage
	evidence      correctionEvidence
	evidenceBytes []byte
}

func correctionReceiptWindow(in correctionInput, at time.Time) (time.Time, time.Time) {
	return boundReceiptWindow(in.termsStart, in.termsEnd, in.inputAt, at)
}

func boundReceiptWindow(termsStart, termsEnd, inputAt, at time.Time) (time.Time, time.Time) {
	start, end := termsStart, at.Add(time.Nanosecond)
	if inputAt.After(start) {
		start = inputAt
	}
	if termsEnd.Before(end) {
		end = termsEnd
	}
	return start, end
}

func computeCorrection(in correctionInput, run string, batches []byte, replies [][]byte, receipts []byte, at time.Time, prior error, verified func()) (correctionOutput, error) {
	var out correctionOutput
	_, recipe, err := encodeCorrectionRecipe()
	if err != nil {
		return out, err
	}
	expected, _, err := encodeCorrectionBatches(run, in.baseBundle(), in.sourceDigest, recipe, correctionTermsID, in.termsDigest, in.findings)
	if err != nil || !bytes.Equal(expected, batches) {
		return out, errors.New("correction batches mismatch")
	}
	var parsed correctionBatches
	if json.Unmarshal(batches, &parsed) != nil || len(parsed.Batches) != len(replies) {
		return out, errors.New("invalid correction batches")
	}
	start, end := correctionReceiptWindow(in, at)
	ordered, model, receiptErr := validateAgentReceipts(receipts, replies, start, end)
	edits, replyErr := correctionBatchEdits(in, run, batches, parsed, replies)
	if err = errors.Join(prior, correctionImportPhase("receipts", receiptErr), correctionImportPhase("replies", replyErr)); err != nil {
		return out, err
	}
	if verified != nil {
		verified()
	}
	rows, pages, pagesDigest, err := proveCorrectionEdits(in.pages, in.findings, edits)
	if err != nil {
		return out, correctionImportPhase("edits", err)
	}
	editBytes, err := encodeCorrectionEditRows(rows)
	if err != nil {
		return out, err
	}
	key, err := (correctionKey{VisionManifest: hashLine(in.vision.Manifest), SourceCheckManifest: in.sourceDigest, Recipe: recipe, Terms: in.termsDigest, ModelID: model, Edits: hashLine(editBytes)}).digest()
	if err != nil {
		return out, err
	}
	refs := make([]fileReference, len(replies))
	for i, reply := range replies {
		refs[i] = fileReference{SHA256: hashLine(reply), Size: int64(len(reply))}
	}
	evidence := correctionEvidence{SchemaVersion: 1, RunID: run, CorrectionKey: key, ModelID: model, VisionManifestSHA256: hashLine(in.vision.Manifest), SourceCheckManifestSHA256: in.sourceDigest, BatchesSHA256: hashLine(batches), Receipts: ordered, Replies: refs, Edits: fileReference{SHA256: hashLine(editBytes), Size: int64(len(editBytes))}, PagesSHA256: pagesDigest}
	encoded, err := encodeCorrectionEvidence(evidence)
	if err != nil {
		return out, err
	}
	return correctionOutput{key: key, model: model, batches: batches, replies: replies, edits: editBytes, rows: len(rows), pages: pages, evidence: evidence, evidenceBytes: encoded}, nil
}

func correctionBatchEdits(in correctionInput, run string, batches []byte, parsed correctionBatches, replies [][]byte) ([]correctionEdit, error) {
	var all []correctionEdit
	var failures []error
	for i, batch := range parsed.Batches {
		binding, err := encodeCorrectionBinding(run, batches, i+1)
		if err != nil {
			return nil, err
		}
		local, err := decodeCorrectionReply(replies[i], binding, len(batch.Pages))
		physical := make([]correctionEdit, 0, len(local))
		for _, edit := range local {
			edit.Page = batch.Pages[edit.Page-1].PhysicalPage
			physical = append(physical, edit)
		}
		if err == nil && len(physical) > 0 {
			err = validateCorrectionBatchEdits(in.pages, in.findings, physical)
		}
		if err == nil && len(physical) > 1024-len(all) {
			err = errors.New("too many correction edits")
		}
		if err != nil {
			failures = append(failures, &AgentBatchError{Batch: batch.Batch, Err: err})
			continue
		}
		all = append(all, physical...)
	}
	return all, errors.Join(failures...)
}

func correctionReceiptLines(receipts []agentReceipt) ([]byte, error) {
	var lines []byte
	for _, receipt := range receipts {
		raw, err := json.Marshal(receipt)
		if err != nil {
			return nil, err
		}
		lines = append(append(lines, raw...), '\n')
	}
	return lines, nil
}

func correctionRecordFor(in correctionInput, out correctionOutput, at time.Time) ledgerRecord {
	return ledgerRecord{Kind: "ocr_correction", AgentRunID: out.evidence.RunID, CorrectionKey: out.key, ModelID: out.model, VisionManifestSHA256: hashLine(in.vision.Manifest), SourceCheckManifestSHA256: in.sourceDigest, TermsID: correctionTermsID, TermsDigest: in.termsDigest, Evidence: hashLine(out.evidenceBytes), At: at.UTC().Format(time.RFC3339Nano)}
}

func correctionBundleFiles(l *ledger, in correctionInput, out correctionOutput, record ledgerRecord) (map[string][]byte, map[string][]byte, error) {
	if record.Kind != "ocr_correction" || record.AgentRunID != out.evidence.RunID || record.CorrectionKey != out.key || record.ModelID != out.model || record.Evidence != hashLine(out.evidenceBytes) || record.TermsDigest != in.termsDigest || record.RunID != l.runID || record.Previous != l.head || record.Sequence != uint64(len(l.records)) {
		return nil, nil, errors.New("correction record mismatch")
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, nil, err
	}
	recipe, _, err := encodeCorrectionRecipe()
	if err != nil {
		return nil, nil, err
	}
	ref := func(data []byte) fileReference { return fileReference{SHA256: hashLine(data), Size: int64(len(data))} }
	v := in.vision.Vision
	m := correctionManifest{SchemaVersion: 1, Code: v.Code, Version: v.Version, PDFSHA256: v.PDFSHA256, VisionManifestSHA256: record.VisionManifestSHA256, SourceCheckManifestSHA256: record.SourceCheckManifestSHA256, Recipe: ref(recipe), TermsID: record.TermsID, TermsSHA256: record.TermsDigest, Ledger: ledgerPrefix{LedgerID: l.id, Sequence: int64(record.Sequence), SHA256: hashLine(raw)}, Evidence: ref(out.evidenceBytes), Batches: ref(out.batches), Replies: out.evidence.Replies, Edits: out.evidence.Edits, PagesSHA256: out.evidence.PagesSHA256}
	manifest, _, err := encodeCorrectionManifest(m)
	if err != nil {
		return nil, nil, err
	}
	evidence := map[string][]byte{"correction.json": out.evidenceBytes, "batches.json": out.batches, "edits.jsonl": out.edits}
	bundle := map[string][]byte{"manifest.json": manifest, "recipe.json": recipe, "correction.json": out.evidenceBytes, "batches.json": out.batches, "edits.jsonl": out.edits}
	for i, reply := range out.replies {
		name := "replies/" + strconv.Itoa(i+1) + ".json"
		evidence[name], bundle[name] = reply, reply
	}
	return evidence, bundle, nil
}
