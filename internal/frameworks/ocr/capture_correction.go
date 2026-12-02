package ocr

import (
	"errors"
	"fmt"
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
	sourcePath  string
	checkPath   string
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
		if bound.depth != 1 {
			return nil, fmt.Errorf("correction at ledger sequence %d has a corrected base: selecting a correction chain is not supported", record.Sequence)
		}
		status, check, checkRecord, err := liveCorrectedCheck(l, visionKey, bound.manifestSHA256, edition, terms)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, correctionCandidate{sequence: int64(record.Sequence), manifestSHA256: bound.manifestSHA256, sourceCheckManifestSHA256: record.SourceCheckManifestSHA256, checkStatus: status, check: check, pages: bound.pages})
		found[bound.manifestSHA256] = &captureCorrection{record: record, checkRecord: checkRecord}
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
	_, source, err := resolveCorrectionSourceBundle(l, visionKey, visionDigest, choice.sourceCheckManifestSHA256, edition.OCR.Checkers, terms)
	if err != nil {
		return nil, err
	}
	selected.sourcePath, err = liveCheckPath(l, source)
	return selected, err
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
	if m.SchemaVersion != 2 || m.Ledger.LedgerID != l.id || m.Ledger.Sequence < 0 || m.Ledger.Sequence >= int64(len(l.records)) {
		return "", errors.New("invalid source check reference")
	}
	return agentBundlePath(l, l.records[m.Ledger.Sequence])
}
