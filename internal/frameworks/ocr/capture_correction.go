package ocr

import (
	"errors"
	"path/filepath"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type selectionPolicy struct {
	version int
	waivers *waiverFile
}

type captureCorrection struct {
	choice      correctionChoice
	record      ledgerRecord
	checkRecord ledgerRecord
	root        string
	path        string
	checkPath   string
	chain       []chainBundle
	links       []chainLink
}

type chainBundle struct {
	kind   string
	digest string
	path   string
}

func liveCorrection(l *ledger, visionKey, visionDigest string, edition registry.Framework, terms map[string]registry.OCRTerms, waivers *waiverFile) (*captureCorrection, error) {
	if l == nil || edition.OCR == nil || edition.OCR.Correction == nil {
		return nil, errors.New("invalid correction selection state")
	}
	var candidates []correctionCandidate
	found := make(map[string]*captureCorrection)
	for _, record := range l.records {
		if record.Kind != "ocr_correction" || record.VisionManifestSHA256 != visionDigest {
			continue
		}
		bound, err := proofCorrection(l, record, visionKey, edition.OCR, terms)
		if err != nil {
			if failure := captureProofError(l, err); failure != nil {
				return nil, failure
			}
			continue
		}
		status, check, checkRecord, err := liveCorrectedCheck(l, visionKey, bound.manifestSHA256, edition, terms)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, correctionCandidate{sequence: int64(record.Sequence), manifestSHA256: bound.manifestSHA256, sourceCheckManifestSHA256: record.SourceCheckManifestSHA256, checkStatus: status, check: check, pages: bound.pages, pagesSHA256: bound.manifest.PagesSHA256})
		found[bound.manifestSHA256] = &captureCorrection{record: record, checkRecord: checkRecord, links: bound.links}
	}
	choice, ok, err := selectCorrection(candidates, waivers)
	if err != nil || !ok {
		return nil, err
	}
	selected := found[choice.manifestSHA256]
	selected.choice = choice
	selected.choice.decision.Corrected = true
	selected.root = filepath.Join(l.work, "ocr")
	if selected.path, err = agentBundlePath(l, selected.record); err != nil {
		return nil, err
	}
	if selected.checkPath, err = agentBundlePath(l, selected.checkRecord); err != nil {
		return nil, err
	}
	selected.chain, err = liveChainBundles(l, selected.links)
	return selected, err
}

func liveChainBundles(l *ledger, links []chainLink) ([]chainBundle, error) {
	if len(links) < 2 || links[len(links)-1].check != nil {
		return nil, errors.New("invalid correction chain")
	}
	bundles := make([]chainBundle, 0, len(links)-1)
	for _, link := range links[:len(links)-1] {
		b := chainBundle{kind: "corrected", digest: link.digest}
		var err error
		if link.check != nil {
			b.kind = "check"
			b.path, err = liveCheckPath(l, *link.check)
		} else {
			b.path, err = agentBundlePath(l, link.record)
		}
		if err != nil {
			return nil, err
		}
		bundles = append(bundles, b)
	}
	return bundles, nil
}

func liveCorrectedCheck(l *ledger, visionKey, manifest string, edition registry.Framework, terms map[string]registry.OCRTerms) (string, *boundCheck, ledgerRecord, error) {
	_, recipe, err := encodeCorrectedCheckRecipe()
	if err != nil {
		return "", nil, ledgerRecord{}, err
	}
	pairs := edition.OCR.Correction.Checkers
	var bound *boundCheck
	var chosen ledgerRecord
	_, status, err := selectChecker(len(pairs), func(i int) (string, error) {
		pair := pairs[i]
		digest, valid := captureTerm(terms, pair.CheckerTerms, "coding-agents")
		if pair.CheckerRecipe != correctedCheckRecipeID || !valid {
			return "invalid", nil
		}
		status := "missing"
		for _, record := range l.records {
			if record.Kind != "agent_check" || record.CorrectedManifestSHA256 != manifest || record.TermsID != pair.CheckerTerms || record.TermsDigest != digest {
				continue
			}
			key, e := (agentCheckerKey{CorrectedManifest: manifest, Recipe: recipe, Terms: digest, ModelID: record.ModelID}).digest()
			if e != nil || key != record.CheckKey {
				continue
			}
			check, e := proofCorrectedCheck(l, record, visionKey, edition.OCR, terms)
			if e != nil {
				if failure := captureProofError(l, e); failure != nil {
					return "", failure
				}
				status = "invalid"
				continue
			}
			bound, chosen = check, record
			return "verified", nil
		}
		return status, nil
	})
	return status, bound, chosen, err
}

func liveCheckPath(l *ledger, m checkManifest) (string, error) {
	if m.SchemaVersion == 1 {
		key, err := (checkerKey{VisionManifest: m.VisionManifestSHA256, Recipe: m.Recipe.SHA256, Terms: m.TermsSHA256}).digest()
		if err != nil {
			return "", err
		}
		return bundleLocation(l.work, "check", key)
	}
	if (m.SchemaVersion != 2 && m.SchemaVersion != 3) || m.Ledger.LedgerID != l.id || m.Ledger.Sequence < 0 || m.Ledger.Sequence >= int64(len(l.records)) {
		return "", errors.New("invalid source check reference")
	}
	return agentBundlePath(l, l.records[m.Ledger.Sequence])
}
