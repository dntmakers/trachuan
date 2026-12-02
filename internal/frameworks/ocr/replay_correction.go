package ocr

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

type sealedCorrectionState struct {
	source    sealedBundleSource
	edition   registry.Framework
	verified  *verifiedRecords
	terms     map[string]registry.OCRTerms
	visionKey string
	vision    bundleContents
	start     time.Time
	end       time.Time
	digest    string
}

func verifySealedCorrection(source sealedBundleSource, edition registry.Framework, c bundleCorrection, visionDigest string, verified *verifiedRecords, terms map[string]registry.OCRTerms) (*boundCheck, []bundlePage, error) {
	o := edition.OCR
	if o == nil || o.SchemaVersion != 3 || o.Correction == nil || o.Correction.Recipe != correctionRecipeID || o.Correction.Terms != correctionTermsID || source.sealed == nil || verified == nil || !validHex(c.ManifestSHA256, 64) || !validHex(c.CheckManifestSHA256, 64) {
		return nil, nil, errors.New("invalid sealed correction")
	}
	s := sealedCorrectionState{source: source, edition: edition, verified: verified, terms: terms}
	var err error
	if s.digest, s.start, s.end, err = correctionTermsWindow(terms); err != nil {
		return nil, nil, err
	}
	visionPath, err := source.path("vision", visionDigest)
	if err != nil {
		return nil, nil, err
	}
	if s.vision, err = readCheckerInputWith(visionPath, true, source.sealed); err != nil {
		return nil, nil, err
	}
	v := s.vision.Vision
	if hashLine(s.vision.Manifest) != visionDigest {
		return nil, nil, errors.New("sealed Vision manifest mismatch")
	}
	if s.visionKey, err = (visionBundleKey{Code: v.Code, Version: v.Version, PDF: v.PDFSHA256, Recipe: v.Recipe.SHA256, Terms: v.TermsSHA256}).digest(); err != nil {
		return nil, nil, err
	}
	in, err := s.correctionInput(c.SourceCheckManifestSHA256)
	if err != nil {
		return nil, nil, err
	}
	bundle, err := readCorrectedBundleDirectory(filepath.Join(source.root, "ocr", "corrected", c.ManifestSHA256), source.sealed)
	if err != nil {
		return nil, nil, err
	}
	if hashLine(bundle.manifestBytes) != c.ManifestSHA256 {
		return nil, nil, errors.New("sealed correction manifest mismatch")
	}
	record, err := sealedRecord(verified, bundle.manifest.Ledger, "ocr_correction")
	if err != nil {
		return nil, nil, err
	}
	corrected, err := verifyCorrectionBundle(verified.id, record, in, bundle)
	if err != nil {
		return nil, nil, err
	}
	check, err := s.correctedCheck(c, record, corrected.pages)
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

func (s sealedCorrectionState) correctionInput(sourceDigest string) (correctionInput, error) {
	var in correctionInput
	visionDigest := hashLine(s.vision.Manifest)
	path, err := s.source.path("check", sourceDigest)
	if err != nil {
		return in, err
	}
	data, err := s.source.sealed.readPath(filepath.Join(path, "manifest.json"), 1024*1024)
	if err != nil {
		return in, err
	}
	m, err := decodeCheckManifest(data)
	if err == nil && m.SchemaVersion == 3 {
		return in, errors.New("sealed correction has a corrected base: replaying a correction chain is not supported")
	}
	if err != nil || hashLine(data) != sourceDigest || m.VisionManifestSHA256 != visionDigest {
		return in, errors.New("sealed source check mismatch")
	}
	matched, err := sealedCheckerMatches(s.edition, visionDigest, m, s.terms)
	if err != nil || !matched {
		return in, errors.Join(err, errors.New("source check selection mismatch"))
	}
	bound, err := proofCheckFromSource(s.source, "vision", visionDigest, sourceDigest, s.verified, sealedApprovalReader(*s.source.sealed), s.terms)
	if err != nil {
		return in, err
	}
	if bound.result == nil || bound.result.WrongDocument || len(bound.result.Findings) == 0 {
		return in, errors.New("ineligible source check")
	}
	at, sequence, err := latestProofRecord(&ledger{id: s.verified.id, records: s.verified.records}, s.visionKey, s.vision.Vision.Ledger, m)
	if err != nil {
		return in, err
	}
	return correctionInput{visionKey: s.visionKey, vision: s.vision, sourceDigest: sourceDigest, findings: bound.result.Findings, termsDigest: s.digest, termsStart: s.start, termsEnd: s.end, inputAt: at, proofSequence: sequence, pages: s.vision.Pages, inputSHA256: s.vision.InputSHA256}, nil
}

func (s sealedCorrectionState) correctedCheck(c bundleCorrection, correction ledgerRecord, pages []bundlePage) (*boundCheck, error) {
	path, err := s.source.path("check", c.CheckManifestSHA256)
	if err != nil {
		return nil, err
	}
	bundle, err := readBundleDirectoryWith(path, "check", s.source.sealed)
	if err != nil {
		return nil, err
	}
	m := bundle.Check
	if hashLine(bundle.Manifest) != c.CheckManifestSHA256 || m.SchemaVersion != 3 || m.CorrectedManifestSHA256 != c.ManifestSHA256 {
		return nil, errors.New("sealed corrected check mismatch")
	}
	paired := false
	for _, pair := range s.edition.OCR.Correction.Checkers {
		paired = paired || (pair.CheckerRecipe == correctedCheckRecipeID && pair.CheckerTerms == m.TermsID)
	}
	record, err := sealedRecord(s.verified, m.Ledger, "agent_check")
	if err != nil || !paired || record.CorrectedManifestSHA256 != c.ManifestSHA256 {
		return nil, errors.Join(err, errors.New("sealed corrected check record mismatch"))
	}
	for _, r := range s.verified.records {
		if r.Kind == "agent_check" && r.CheckKey == record.CheckKey && r.Sequence != record.Sequence {
			return nil, errors.New("duplicate corrected check completion")
		}
	}
	members, err := sealedAgentCheckMembers(s.source.sealed, path, m)
	if err != nil {
		return nil, err
	}
	visionPath, err := s.source.path("vision", hashLine(s.vision.Manifest))
	if err != nil {
		return nil, err
	}
	v := s.vision.Vision
	input, err := readingInputDigest(filepath.Join(visionPath, "images"), v.Images, pages, s.source.sealed)
	if err != nil {
		return nil, err
	}
	at, err := utcTime(correction.At)
	if err != nil {
		return nil, err
	}
	_, recipe, err := encodeCorrectedCheckRecipe()
	if err != nil {
		return nil, err
	}
	reading := checkerReading{operation: "corrected_check", code: v.Code, version: v.Version, pdf: v.PDFSHA256, manifest: c.ManifestSHA256, input: input, visionKey: s.visionKey, images: v.Images, pages: pages}
	in := correctedCheckInput{visionKey: s.visionKey, vision: s.vision, correction: correction, check: readingCheck{reading: reading, recipeDigest: recipe, termsID: correctionTermsID, terms: s.digest}, termsStart: s.start, termsEnd: s.end, correctionAt: at}
	return verifyCorrectedCheckBundle(s.verified.id, record, in, bundle, members)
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
