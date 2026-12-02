package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type boundCorrection struct {
	manifestSHA256 string
	manifest       correctionManifest
	pages          []bundlePage
	depth          int
	links          []chainLink
}

func proofCorrection(l *ledger, record ledgerRecord, visionKey string, ocr *registry.OCR, terms map[string]registry.OCRTerms) (*boundCorrection, error) {
	if l == nil || l.lock == nil || l.failed {
		return nil, errors.New("invalid correction proof")
	}
	vision, err := readVerifiedVisionBundle(l, visionKey, terms)
	if err != nil {
		return nil, err
	}
	return proofCorrectionWithin(l, record, visionKey, vision, ocr, terms, maxCorrectionDepth)
}

func proofCorrectionWithin(l *ledger, record ledgerRecord, visionKey string, vision bundleContents, ocr *registry.OCR, terms map[string]registry.OCRTerms, limit int) (*boundCorrection, error) {
	if ocr == nil || limit < 1 {
		return nil, errors.New("invalid correction proof")
	}
	bundle, err := loadLiveCorrection(l, record)
	if err != nil {
		return nil, err
	}
	return liveChain(l, visionKey, vision, ocr, terms).proveCorrection(record, bundle, limit)
}

func verifyCorrectionBundle(ledgerID string, record ledgerRecord, in correctionInput, bundle correctedBundle) (*boundCorrection, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	recipe, recipeDigest, err := encodeCorrectionRecipe()
	if err != nil {
		return nil, err
	}
	m, v, visionDigest := bundle.manifest, in.vision.Vision, hashLine(in.vision.Manifest)
	prefix := ledgerPrefix{LedgerID: ledgerID, Sequence: int64(record.Sequence), SHA256: hashLine(raw)}
	if m.Ledger != prefix || m.Code != v.Code || m.Version != v.Version || m.PDFSHA256 != v.PDFSHA256 || m.VisionManifestSHA256 != visionDigest || record.VisionManifestSHA256 != visionDigest || m.SourceCheckManifestSHA256 != in.sourceDigest || record.SourceCheckManifestSHA256 != in.sourceDigest {
		return nil, errors.New("correction binding mismatch")
	}
	if m.Recipe != (fileReference{SHA256: recipeDigest, Size: int64(len(recipe))}) || m.TermsID != correctionTermsID || record.TermsID != m.TermsID || m.TermsSHA256 != in.termsDigest || record.TermsDigest != m.TermsSHA256 || m.Evidence.SHA256 != record.Evidence || in.proofSequence >= record.Sequence {
		return nil, errors.New("correction record mismatch")
	}
	evidence, err := decodeCorrectionEvidence(bundle.evidence, record.AgentRunID)
	if err != nil {
		return nil, err
	}
	receipts, err := correctionReceiptLines(evidence.Receipts)
	if err != nil {
		return nil, err
	}
	at, err := utcTime(record.At)
	if err != nil {
		return nil, err
	}
	out, err := computeCorrection(in, record.AgentRunID, bundle.batches, bundle.replies, receipts, at, nil, nil)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(out.evidenceBytes, bundle.evidence) || !bytes.Equal(out.edits, bundle.edits) || out.key != record.CorrectionKey || out.model != record.ModelID || m.PagesSHA256 != out.evidence.PagesSHA256 || m.Edits != out.evidence.Edits || !slices.Equal(m.Replies, out.evidence.Replies) || m.Batches != (fileReference{SHA256: hashLine(bundle.batches), Size: int64(len(bundle.batches))}) {
		return nil, errors.New("correction evidence mismatch")
	}
	digest := hashLine(bundle.manifestBytes)
	links := append(slices.Clone(in.links), chainLink{digest: digest, record: record})
	return &boundCorrection{manifestSHA256: digest, manifest: m, pages: out.pages, depth: in.depth + 1, links: links}, nil
}
