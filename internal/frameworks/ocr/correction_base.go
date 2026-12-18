package ocr

import (
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

const maxCorrectionDepth = 6

var errSourceCheckNotFound = errors.New("source check not found")

type correctionBase struct {
	source        *boundCheck
	links         []chainLink
	pages         []bundlePage
	inputSHA256   string
	depth         int
	inputAt       time.Time
	proofSequence uint64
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
	return liveChain(l, visionKey, vision, ocr, terms).base(sourceDigest, limit)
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
	for i, r := range l.records {
		if r.Kind != "agent_check" || r.CorrectedManifestSHA256 == "" || !correctedCheckerPaired(ocr.Correction.Checkers, r, terms) {
			continue
		}
		key, e := (agentCheckerKey{CorrectedManifest: r.CorrectedManifestSHA256, Recipe: recipe, Terms: r.TermsDigest, ModelID: r.ModelID}).digest()
		if e != nil || key != r.CheckKey {
			continue
		}
		manifest, ok := agentManifestDigest(l, r)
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

func agentManifestDigest(l *ledger, record ledgerRecord) (string, bool) {
	path, err := agentBundlePath(l, record)
	if err != nil {
		return "", false
	}
	dir, err := releaseverify.OpenPrivateDirectory(path)
	if err != nil {
		return "", false
	}
	data, readErr := readPrivateAt(dir, "manifest.json", maxBundleManifestBytes)
	identityErr := verifyDirectoryIdentity(path, dir)
	if errors.Join(readErr, identityErr, dir.Close()) != nil {
		return "", false
	}
	return hashLine(data), true
}
