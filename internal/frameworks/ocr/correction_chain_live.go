package ocr

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type liveChainSource struct {
	l *ledger
}

func liveChain(l *ledger, visionKey string, vision bundleContents, ocr *registry.OCR, terms map[string]registry.OCRTerms) *correctionChain {
	return &correctionChain{source: liveChainSource{l: l}, visionKey: visionKey, vision: vision, ocr: ocr, terms: terms}
}

func (s liveChainSource) view() *ledger {
	return s.l
}

func (s liveChainSource) imagesPath(c *correctionChain) (string, *sealedFileReader, error) {
	path, err := (liveBundleSource{root: s.l.work}).path("vision", c.visionKey)
	return filepath.Join(path, "images"), nil, err
}

func (s liveChainSource) visionSource(c *correctionChain, digest string) (*boundCheck, checkManifest, error) {
	return resolveCorrectionSourceBundle(s.l, c.visionKey, hashLine(c.vision.Manifest), digest, c.ocr.Checkers, c.terms)
}

func (s liveChainSource) correctedSource(c *correctionChain, digest string) (ledgerRecord, bundleContents, agentCheckMembers, error) {
	record, err := correctedSourceRecord(s.l, digest, c.ocr, c.terms)
	if err != nil {
		return ledgerRecord{}, bundleContents{}, agentCheckMembers{}, err
	}
	bundle, members, err := loadLiveCorrectedCheck(s.l, record)
	return record, bundle, members, err
}

func (s liveChainSource) correction(c *correctionChain, manifest string, before uint64) (ledgerRecord, correctedBundle, error) {
	record, err := correctionForManifest(s.l, hashLine(c.vision.Manifest), manifest, before)
	if err != nil {
		return ledgerRecord{}, correctedBundle{}, err
	}
	bundle, err := loadLiveCorrection(s.l, record)
	return record, bundle, err
}

func loadLiveCorrection(l *ledger, record ledgerRecord) (correctedBundle, error) {
	if l == nil || l.lock == nil || l.failed || record.Kind != "ocr_correction" {
		return correctedBundle{}, errors.New("invalid correction proof")
	}
	path, err := agentBundlePath(l, record)
	if err != nil {
		return correctedBundle{}, err
	}
	bundle, err := readCorrectedBundleDirectory(path, nil)
	if err != nil {
		return correctedBundle{}, err
	}
	exists, err := checkedAgentPath(filepath.Join(l.work, "ocr"), []string{"correction-results", record.AgentRunID})
	if err != nil {
		return correctedBundle{}, err
	}
	if !exists {
		return correctedBundle{}, errors.New("missing correction evidence")
	}
	live, err := readCorrectionEvidenceDirectory(filepath.Join(l.work, "ocr", "correction-results", record.AgentRunID), record.AgentRunID)
	if err != nil {
		return correctedBundle{}, err
	}
	if !bytes.Equal(live.evidence, bundle.evidence) || !bytes.Equal(live.batches, bundle.batches) || !bytes.Equal(live.edits, bundle.edits) || !slices.EqualFunc(live.replies, bundle.replies, bytes.Equal) {
		return correctedBundle{}, errors.New("correction live evidence mismatch")
	}
	return bundle, nil
}

func loadLiveCorrectedCheck(l *ledger, record ledgerRecord) (bundleContents, agentCheckMembers, error) {
	if l == nil || l.lock == nil || l.failed || record.Kind != "agent_check" || !validHex(record.CorrectedManifestSHA256, 64) {
		return bundleContents{}, agentCheckMembers{}, errors.New("invalid corrected check proof")
	}
	path, err := agentBundlePath(l, record)
	if err != nil {
		return bundleContents{}, agentCheckMembers{}, err
	}
	bundle, err := readBundleDirectory(path, "check")
	if err != nil {
		return bundleContents{}, agentCheckMembers{}, err
	}
	members, err := readAgentCheckMembers(nil, path, bundle.Check)
	if err != nil {
		return bundleContents{}, agentCheckMembers{}, err
	}
	exists, err := checkedAgentPath(filepath.Join(l.work, "ocr"), []string{"agent-results", record.AgentRunID})
	if err != nil {
		return bundleContents{}, agentCheckMembers{}, err
	}
	if !exists {
		return bundleContents{}, agentCheckMembers{}, errors.New("missing corrected check evidence")
	}
	live, err := readAgentEvidenceDirectory(filepath.Join(l.work, "ocr", "agent-results", record.AgentRunID), record.AgentRunID)
	if err != nil {
		return bundleContents{}, agentCheckMembers{}, err
	}
	liveBytes, err := encodeAgentEvidence(live)
	if err != nil || !bytes.Equal(liveBytes, members.evidence) {
		return bundleContents{}, agentCheckMembers{}, errors.New("corrected check live evidence mismatch")
	}
	return bundle, members, nil
}
