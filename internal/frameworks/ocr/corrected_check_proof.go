package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

type agentCheckMembers struct {
	evidence []byte
	batches  []byte
	replies  [][]byte
}

func proofCorrectedCheck(l *ledger, record ledgerRecord, visionKey string, ocr *registry.OCR, terms map[string]registry.OCRTerms) (*boundCheck, error) {
	if l == nil || l.lock == nil || l.failed {
		return nil, errors.New("invalid corrected check proof")
	}
	vision, err := readVerifiedVisionBundle(l, visionKey, terms)
	if err != nil {
		return nil, err
	}
	bound, _, _, err := proofCorrectedCheckWithin(l, record, visionKey, vision, ocr, terms, maxCorrectionDepth)
	return bound, err
}

func proofCorrectedCheckWithin(l *ledger, record ledgerRecord, visionKey string, vision bundleContents, ocr *registry.OCR, terms map[string]registry.OCRTerms, limit int) (*boundCheck, correctedCheckInput, checkManifest, error) {
	var in correctedCheckInput
	if l == nil || l.lock == nil || l.failed || record.Kind != "agent_check" || !validHex(record.CorrectedManifestSHA256, 64) {
		return nil, in, checkManifest{}, errors.New("invalid corrected check proof")
	}
	path, err := agentBundlePath(l, record)
	if err != nil {
		return nil, in, checkManifest{}, err
	}
	bundle, err := readBundleDirectory(path, "check")
	if err != nil {
		return nil, in, checkManifest{}, err
	}
	members, err := readAgentCheckMembers(path, bundle.Check)
	if err != nil {
		return nil, in, checkManifest{}, err
	}
	exists, err := checkedAgentPath(filepath.Join(l.work, "ocr"), []string{"agent-results", record.AgentRunID})
	if err != nil {
		return nil, in, checkManifest{}, err
	}
	if !exists {
		return nil, in, checkManifest{}, errors.New("missing corrected check evidence")
	}
	live, err := readAgentEvidenceDirectory(filepath.Join(l.work, "ocr", "agent-results", record.AgentRunID), record.AgentRunID)
	if err != nil {
		return nil, in, checkManifest{}, err
	}
	liveBytes, err := encodeAgentEvidence(live)
	if err != nil || !bytes.Equal(liveBytes, members.evidence) {
		return nil, in, checkManifest{}, errors.New("corrected check live evidence mismatch")
	}
	if in, err = correctedCheckInputWithin(l, visionKey, vision, record.CorrectedManifestSHA256, record.Sequence, ocr, terms, limit); err != nil {
		return nil, in, checkManifest{}, err
	}
	for _, r := range l.records[:record.Sequence] {
		if r.Kind == "agent_check" && r.CheckKey == record.CheckKey {
			return nil, in, checkManifest{}, errors.New("duplicate corrected check completion")
		}
	}
	bound, err := verifyCorrectedCheckBundle(l.id, record, in, bundle, members)
	return bound, in, bundle.Check, err
}

func verifyCorrectedCheckBundle(ledgerID string, record ledgerRecord, in correctedCheckInput, bundle bundleContents, members agentCheckMembers) (*boundCheck, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return nil, err
	}
	recipe, recipeDigest, err := encodeCorrectedCheckRecipe()
	if err != nil {
		return nil, err
	}
	m, reading := bundle.Check, in.check.reading
	prefix := ledgerPrefix{LedgerID: ledgerID, Sequence: int64(record.Sequence), SHA256: hashLine(raw)}
	if m.SchemaVersion != 3 || m.Ledger != prefix || m.Code != reading.code || m.Version != reading.version || m.PDFSHA256 != reading.pdf || m.CorrectedManifestSHA256 != reading.manifest || record.CorrectedManifestSHA256 != reading.manifest || in.correction.Sequence >= record.Sequence {
		return nil, errors.New("corrected check binding mismatch")
	}
	if m.Recipe != (fileReference{SHA256: recipeDigest, Size: int64(len(recipe))}) || recipeDigest != in.check.recipeDigest || m.TermsID != in.check.termsID || record.TermsID != m.TermsID || m.TermsSHA256 != in.check.terms || record.TermsDigest != m.TermsSHA256 || m.Evidence.SHA256 != record.Evidence {
		return nil, errors.New("corrected check record mismatch")
	}
	evidence, err := decodeAgentEvidence(members.evidence, record.AgentRunID)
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
	start, end := boundReceiptWindow(in.termsStart, in.termsEnd, in.correctionAt, at)
	computed, encoded, err := computeReadingEvidence(record.AgentRunID, in.check, members.batches, members.replies, receipts, start, end, nil, nil)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(encoded, members.evidence) || computed.CheckKey != record.CheckKey || computed.ModelID != record.ModelID || !slices.Equal(m.Replies, computed.Replies) || m.Batches == nil || *m.Batches != (fileReference{SHA256: hashLine(members.batches), Size: int64(len(members.batches))}) {
		return nil, errors.New("corrected check evidence mismatch")
	}
	return newBoundCheck(m, hashLine(bundle.Manifest), &computed.Result), nil
}

func readAgentCheckMembers(path string, m checkManifest) (agentCheckMembers, error) {
	var members agentCheckMembers
	if m.Batches == nil {
		return members, errors.New("missing agent check batches")
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return members, err
	}
	defer func() { _ = dir.Close() }()
	if members.evidence, err = readCorrectionMember(nil, dir, path, "check.json", m.Evidence, maxCheckEvidenceBytes); err != nil {
		return members, err
	}
	if members.batches, err = readCorrectionMember(nil, dir, path, "batches.json", *m.Batches, 1024*1024); err != nil {
		return members, err
	}
	if members.replies, err = readCorrectionReplies(nil, path, m.Replies); err != nil {
		return members, err
	}
	return members, verifyDirectoryIdentity(path, dir)
}
