package ocr

import (
	"errors"
	"fmt"
	"os"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

const maxCorrectionDepth = 3

var errSourceCheckNotFound = errors.New("source check not found")

type correctionBase struct {
	source         *boundCheck
	sourceManifest checkManifest
	pages          []bundlePage
	inputSHA256    string
	depth          int
	inputAt        time.Time
	proofSequence  uint64
}

func (b correctionBase) bundle(vision bundleContents) bundleContents {
	vision.Pages, vision.InputSHA256 = b.pages, b.inputSHA256
	return vision
}

func resolveCorrectionBase(l *ledger, visionKey string, vision bundleContents, sourceDigest string, ocr *registry.OCR, terms map[string]registry.OCRTerms) (correctionBase, error) {
	return resolveCorrectionBaseWithin(l, visionKey, vision, sourceDigest, ocr, terms, maxCorrectionDepth-1)
}

func resolveCorrectionBaseWithin(l *ledger, visionKey string, vision bundleContents, sourceDigest string, ocr *registry.OCR, terms map[string]registry.OCRTerms, limit int) (correctionBase, error) {
	if l == nil || ocr == nil || limit < 0 {
		return correctionBase{}, errors.New("invalid correction base")
	}
	bound, source, err := resolveCorrectionSourceBundle(l, visionKey, hashLine(vision.Manifest), sourceDigest, ocr.Checkers, terms)
	if err == nil {
		if err = eligibleCorrectionSource(bound); err != nil {
			return correctionBase{}, err
		}
		at, sequence, e := latestProofRecord(l, visionKey, vision.Vision.Ledger, source)
		if e != nil {
			return correctionBase{}, e
		}
		return correctionBase{source: bound, sourceManifest: source, pages: vision.Pages, inputSHA256: vision.InputSHA256, inputAt: at, proofSequence: sequence}, nil
	}
	if !errors.Is(err, errSourceCheckNotFound) {
		return correctionBase{}, err
	}
	record, err := correctedSourceRecord(l, sourceDigest, ocr, terms)
	if err != nil {
		return correctionBase{}, err
	}
	if limit < 1 {
		return correctionBase{}, fmt.Errorf("correction chain exceeds %d corrections", maxCorrectionDepth)
	}
	check, in, manifest, err := proofCorrectedCheckWithin(l, record, visionKey, vision, ocr, terms, limit)
	if err != nil {
		return correctionBase{}, fmt.Errorf("verify corrected source check: %w", err)
	}
	if check.binding.CheckManifestSHA256 != sourceDigest {
		return correctionBase{}, errors.New("source check changed")
	}
	if err = eligibleCorrectionSource(check); err != nil {
		return correctionBase{}, err
	}
	at, err := utcTime(record.At)
	if err != nil {
		return correctionBase{}, err
	}
	return correctionBase{source: check, sourceManifest: manifest, pages: in.check.reading.pages, inputSHA256: in.check.reading.input, depth: in.depth, inputAt: at, proofSequence: record.Sequence}, nil
}

func eligibleCorrectionSource(bound *boundCheck) error {
	if bound == nil || bound.result == nil || bound.result.WrongDocument || len(bound.result.Findings) == 0 {
		return errors.New("ineligible source check")
	}
	return nil
}

func correctedSourceRecord(l *ledger, digest string, ocr *registry.OCR, terms map[string]registry.OCRTerms) (ledgerRecord, error) {
	if ocr.Correction == nil {
		return ledgerRecord{}, errSourceCheckNotFound
	}
	_, recipe, err := encodeCorrectedCheckRecipe()
	if err != nil {
		return ledgerRecord{}, err
	}
	var found *ledgerRecord
	for i := range l.records {
		r := l.records[i]
		if r.Kind != "agent_check" || r.CorrectedManifestSHA256 == "" || !correctedCheckerPaired(ocr.Correction.Checkers, r, terms) {
			continue
		}
		key, e := (agentCheckerKey{CorrectedManifest: r.CorrectedManifestSHA256, Recipe: recipe, Terms: r.TermsDigest, ModelID: r.ModelID}).digest()
		if e != nil || key != r.CheckKey {
			continue
		}
		manifest, ok, e := agentManifestDigest(l, r)
		if e != nil {
			return ledgerRecord{}, e
		}
		if !ok || manifest != digest {
			continue
		}
		if found != nil {
			return ledgerRecord{}, errors.New("ambiguous corrected source check")
		}
		found = &l.records[i]
	}
	if found == nil {
		return ledgerRecord{}, errSourceCheckNotFound
	}
	return *found, nil
}

func correctedCheckerPaired(pairs []registry.OCRChecker, record ledgerRecord, terms map[string]registry.OCRTerms) bool {
	for _, pair := range pairs {
		digest, ok := captureTerm(terms, pair.CheckerTerms, "coding-agents")
		if ok && pair.CheckerRecipe == correctedCheckRecipeID && pair.CheckerTerms == record.TermsID && digest == record.TermsDigest {
			return true
		}
	}
	return false
}

func agentManifestDigest(l *ledger, record ledgerRecord) (string, bool, error) {
	path, err := agentBundlePath(l, record)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return "", false, err
	}
	data, readErr := readPrivateAt(dir, "manifest.json", 1024*1024)
	identityErr := verifyDirectoryIdentity(path, dir)
	if err = errors.Join(identityErr, dir.Close()); err != nil {
		return "", false, err
	}
	if readErr != nil {
		return "", false, captureProofError(l, readErr)
	}
	return hashLine(data), true, nil
}
