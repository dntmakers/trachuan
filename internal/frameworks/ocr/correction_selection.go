package ocr

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
)

type correctionCandidate struct {
	sequence                  int64
	manifestSHA256            string
	sourceCheckManifestSHA256 string
	checkStatus               string
	check                     *boundCheck
	pages                     []bundlePage
	pagesSHA256               string
}

type correctionChoice struct {
	manifestSHA256            string
	sourceCheckManifestSHA256 string
	checkManifestSHA256       string
	decision                  GateDecision
}

func selectCorrection(candidates []correctionCandidate, waivers *waiverFile) (correctionChoice, bool, error) {
	ordered := slices.Clone(candidates)
	slices.SortFunc(ordered, func(a, b correctionCandidate) int { return cmp.Compare(b.sequence, a.sequence) })
	for i, c := range ordered {
		if c.sequence < 1 || (i > 0 && c.sequence == ordered[i-1].sequence) || !validHex(c.manifestSHA256, 64) || !validHex(c.sourceCheckManifestSHA256, 64) {
			return correctionChoice{}, false, errors.New("invalid correction candidate")
		}
		switch c.checkStatus {
		case "missing", "invalid":
		case "verified":
			if c.check == nil || c.check.result == nil || !validHex(c.check.binding.CheckManifestSHA256, 64) || c.check.binding.CheckManifestSHA256 == c.sourceCheckManifestSHA256 {
				return correctionChoice{}, false, fmt.Errorf("invalid corrected check at ledger sequence %d", c.sequence)
			}
		default:
			return correctionChoice{}, false, fmt.Errorf("invalid corrected check status at ledger sequence %d", c.sequence)
		}
	}
	for _, c := range ordered {
		if c.checkStatus != "verified" || !checkComplete(c.check.result, len(c.pages)) {
			continue
		}
		decision, err := gateDecision(c.check, c.pages, waivers, true)
		if err != nil {
			return correctionChoice{}, false, fmt.Errorf("validate OCR waiver for correction at ledger sequence %d: %w", c.sequence, err)
		}
		if decision.Admitted {
			decision.PagesSHA256 = c.pagesSHA256
			return correctionChoice{manifestSHA256: c.manifestSHA256, sourceCheckManifestSHA256: c.sourceCheckManifestSHA256, checkManifestSHA256: c.check.binding.CheckManifestSHA256, decision: decision}, true, nil
		}
	}
	return correctionChoice{}, false, nil
}
