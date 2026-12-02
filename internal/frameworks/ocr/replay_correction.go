package ocr

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

type sealedChainSource struct {
	source       sealedBundleSource
	edition      registry.Framework
	verified     *verifiedRecords
	visionDigest string
}

func verifySealedCorrection(source sealedBundleSource, edition registry.Framework, c bundleCorrection, visionDigest string, verified *verifiedRecords, terms map[string]registry.OCRTerms) (*boundCheck, []bundlePage, error) {
	o := edition.OCR
	if o == nil || o.SchemaVersion != 3 || o.Correction == nil || o.Correction.Recipe != correctionRecipeID || o.Correction.Terms != correctionTermsID || source.sealed == nil || verified == nil || !validHex(c.ManifestSHA256, 64) || !validHex(c.CheckManifestSHA256, 64) {
		return nil, nil, errors.New("invalid sealed correction")
	}
	visionPath, err := source.path("vision", visionDigest)
	if err != nil {
		return nil, nil, err
	}
	vision, err := readCheckerInputWith(visionPath, true, source.sealed)
	if err != nil {
		return nil, nil, err
	}
	v := vision.Vision
	if hashLine(vision.Manifest) != visionDigest {
		return nil, nil, errors.New("sealed Vision manifest mismatch")
	}
	visionKey, err := (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest()
	if err != nil {
		return nil, nil, err
	}
	chain := &correctionChain{source: sealedChainSource{source: source, edition: edition, verified: verified, visionDigest: visionDigest}, visionKey: visionKey, vision: vision, ocr: o, terms: terms}
	record, bundle, err := chain.source.correction(chain, c.ManifestSHA256, uint64(len(verified.records)))
	if err != nil {
		return nil, nil, err
	}
	if bundle.manifest.SourceCheckManifestSHA256 != c.SourceCheckManifestSHA256 {
		return nil, nil, errors.New("selection source check mismatch")
	}
	corrected, err := chain.proveCorrection(record, bundle, maxCorrectionDepth)
	if err != nil {
		return nil, nil, err
	}
	checkRecord, checkBundle, members, err := chain.source.correctedSource(chain, c.CheckManifestSHA256)
	if err != nil {
		return nil, nil, err
	}
	if checkRecord.CorrectedManifestSHA256 != c.ManifestSHA256 {
		return nil, nil, errors.New("sealed corrected check mismatch")
	}
	in, err := chain.readingInput(record, corrected)
	if err != nil {
		return nil, nil, err
	}
	check, err := chain.proveCorrectedCheck(checkRecord, checkBundle, members, in)
	return check, corrected.pages, err
}

func correctionTermsWindow(terms map[string]registry.OCRTerms) (string, time.Time, time.Time, error) {
	digest, ok := captureTerm(terms, correctionTermsID, "coding-agents")
	if !ok {
		return "", time.Time{}, time.Time{}, errors.New("invalid correction terms")
	}
	start, err := time.Parse("2006-01-02", terms[correctionTermsID].ApprovedOn)
	if err != nil {
		return "", time.Time{}, time.Time{}, err
	}
	end, err := time.Parse("2006-01-02", terms[correctionTermsID].ReviewUntil)
	return digest, start, end.AddDate(0, 0, 1), err
}

func (s sealedChainSource) view() *ledger {
	return &ledger{id: s.verified.id, records: s.verified.records}
}

func (s sealedChainSource) imagesPath(*correctionChain) (string, *sealedFileReader, error) {
	path, err := s.source.path("vision", s.visionDigest)
	return filepath.Join(path, "images"), s.source.sealed, err
}

func (s sealedChainSource) sealedCheckManifest(digest string) (checkManifest, error) {
	path, err := s.source.path("check", digest)
	if err != nil {
		return checkManifest{}, err
	}
	data, err := s.source.sealed.readPath(filepath.Join(path, "manifest.json"), 1024*1024)
	if err != nil {
		return checkManifest{}, err
	}
	m, err := decodeCheckManifest(data)
	if err != nil || hashLine(data) != digest {
		return checkManifest{}, errors.New("sealed source check mismatch")
	}
	return m, nil
}

func (s sealedChainSource) visionSource(c *correctionChain, digest string) (*boundCheck, checkManifest, error) {
	m, err := s.sealedCheckManifest(digest)
	if err != nil {
		return nil, m, err
	}
	if m.SchemaVersion == 3 {
		return nil, m, errSourceCheckNotFound
	}
	if m.VisionManifestSHA256 != s.visionDigest {
		return nil, m, errors.New("sealed source check mismatch")
	}
	matched, err := sealedCheckerMatches(s.edition, s.visionDigest, m, c.terms)
	if err != nil || !matched {
		return nil, m, errors.Join(err, errors.New("source check selection mismatch"))
	}
	bound, err := proofCheckFromSource(s.source, "vision", s.visionDigest, digest, s.verified, sealedApprovalReader(*s.source.sealed), c.terms)
	return bound, m, err
}

func (s sealedChainSource) correctedSource(_ *correctionChain, digest string) (ledgerRecord, bundleContents, agentCheckMembers, error) {
	path, err := s.source.path("check", digest)
	if err != nil {
		return ledgerRecord{}, bundleContents{}, agentCheckMembers{}, err
	}
	bundle, err := readBundleDirectoryWith(path, "check", s.source.sealed)
	if err != nil {
		return ledgerRecord{}, bundleContents{}, agentCheckMembers{}, err
	}
	m := bundle.Check
	if hashLine(bundle.Manifest) != digest || m.SchemaVersion != 3 {
		return ledgerRecord{}, bundleContents{}, agentCheckMembers{}, errors.New("sealed corrected check mismatch")
	}
	record, err := sealedRecord(s.verified, m.Ledger, "agent_check")
	if err != nil || record.CorrectedManifestSHA256 != m.CorrectedManifestSHA256 {
		return ledgerRecord{}, bundleContents{}, agentCheckMembers{}, errors.Join(err, errors.New("sealed corrected check record mismatch"))
	}
	members, err := sealedAgentCheckMembers(s.source.sealed, path, m)
	return record, bundle, members, err
}

func (s sealedChainSource) correction(_ *correctionChain, manifest string, before uint64) (ledgerRecord, correctedBundle, error) {
	if !validHex(manifest, 64) {
		return ledgerRecord{}, correctedBundle{}, errors.New("invalid sealed correction")
	}
	bundle, err := readCorrectedBundleDirectory(filepath.Join(s.source.root, "ocr", "corrected", manifest), s.source.sealed)
	if err != nil {
		return ledgerRecord{}, correctedBundle{}, err
	}
	if hashLine(bundle.manifestBytes) != manifest {
		return ledgerRecord{}, correctedBundle{}, errors.New("sealed correction manifest mismatch")
	}
	record, err := sealedRecord(s.verified, bundle.manifest.Ledger, "ocr_correction")
	if err != nil {
		return ledgerRecord{}, correctedBundle{}, err
	}
	if record.Sequence >= before {
		return ledgerRecord{}, correctedBundle{}, errors.New("sealed correction does not precede its check")
	}
	return record, bundle, nil
}

func sealedRecord(verified *verifiedRecords, prefix ledgerPrefix, kind string) (ledgerRecord, error) {
	if prefix.LedgerID != verified.id || prefix.Sequence < 0 || prefix.Sequence >= int64(len(verified.records)) {
		return ledgerRecord{}, errors.New("invalid sealed ledger reference")
	}
	record := verified.records[prefix.Sequence]
	raw, err := json.Marshal(record)
	if err != nil || hashLine(raw) != prefix.SHA256 || record.Kind != kind {
		return ledgerRecord{}, errors.New("sealed ledger reference mismatch")
	}
	return record, nil
}

func sealedAgentCheckMembers(sealed *sealedFileReader, path string, m checkManifest) (agentCheckMembers, error) {
	var members agentCheckMembers
	if m.Batches == nil {
		return members, errors.New("missing agent check batches")
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return members, err
	}
	defer func() { _ = dir.Close() }()
	if members.evidence, err = readCorrectionMember(sealed, dir, path, "check.json", m.Evidence, maxCheckEvidenceBytes); err != nil {
		return members, err
	}
	if members.batches, err = readCorrectionMember(sealed, dir, path, "batches.json", *m.Batches, 1024*1024); err != nil {
		return members, err
	}
	members.replies, err = readCorrectionReplies(sealed, path, m.Replies)
	return members, err
}

func sealedCheckerMatches(edition registry.Framework, visionDigest string, c checkManifest, terms map[string]registry.OCRTerms) (bool, error) {
	selected, err := registryCheckers(edition.OCR)
	if err != nil {
		return false, err
	}
	candidates, err := checkerCandidates(selected, visionDigest, terms)
	if err != nil {
		return false, err
	}
	for _, candidate := range candidates {
		if candidate.valid && candidate.termsID == c.TermsID && candidate.key.Terms == c.TermsSHA256 && candidate.key.Recipe == c.Recipe.SHA256 {
			return true, nil
		}
	}
	return false, nil
}
