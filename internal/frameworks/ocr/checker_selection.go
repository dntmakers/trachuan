package ocr

import (
	"errors"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func registryCheckers(ocr *registry.OCR) ([]registry.OCRChecker, error) {
	switch ocr.SchemaVersion {
	case 1:
		return []registry.OCRChecker{{CheckerTerms: ocr.CheckerTerms, CheckerRecipe: "claude-opus-5-5/high/framework-ocr-check-1"}}, nil
	case 2:
		return ocr.Checkers, nil
	default:
		return nil, errors.New("unsupported OCR registry version")
	}
}

func selectChecker(count int, check func(int) (string, error)) (int, string, error) {
	status := "missing"
	for i := 0; i < count; i++ {
		candidate, err := check(i)
		if err != nil {
			return -1, "", err
		}
		if candidate == "verified" {
			return i, candidate, nil
		}
		if candidate == "invalid" {
			status = candidate
		}
	}
	return -1, status, nil
}

type checkerCandidate struct {
	key     checkerKey
	termsID string
	valid   bool
}

func selectLiveChecker(l *ledger, visionKey string, candidates []checkerCandidate, terms map[string]registry.OCRTerms) (int, string, *boundCheck, error) {
	var selected *boundCheck
	index, status, err := selectChecker(len(candidates), func(i int) (string, error) {
		candidate := candidates[i]
		if !candidate.valid {
			return "invalid", nil
		}
		digest, err := candidate.key.digest()
		if err != nil {
			return "", err
		}
		_, exists, err := captureDirectory(l.work, "check", digest)
		if err != nil || !exists {
			return "missing", err
		}
		bound, err := proofCheck(l, visionKey, digest, terms)
		if err != nil {
			return "invalid", captureProofError(l, err)
		}
		bundle, err := readBundle(l.work, "check", digest)
		if err != nil {
			_, failure := captureFailure(err, false)
			return "invalid", failure
		}
		if bundle.Check.TermsID != candidate.termsID || bundle.Check.TermsSHA256 != candidate.key.Terms || hashLine(bundle.Manifest) != bound.binding.CheckManifestSHA256 {
			return "invalid", nil
		}
		selected = bound
		return "verified", nil
	})
	return index, status, selected, err
}

func checkerCandidates(selection []registry.OCRChecker, vision string, terms map[string]registry.OCRTerms) ([]checkerCandidate, error) {
	candidates := make([]checkerCandidate, 0, len(selection))
	for _, checker := range selection {
		var recipe, provider string
		var err error
		switch checker.CheckerRecipe {
		case "claude-opus-5-5/high/framework-ocr-check-1":
			provider = "claude"
			_, recipe, err = encodeCheckerRecipe()
		case "gpt-6-astra/high/framework-ocr-check-2":
			provider = "openai"
			_, recipe, err = encodeOpenAICheckerRecipe()
		default:
			candidates = append(candidates, checkerCandidate{})
			continue
		}
		if err != nil {
			return nil, err
		}
		digest, valid := captureTerm(terms, checker.CheckerTerms, provider)
		candidates = append(candidates, checkerCandidate{key: checkerKey{VisionManifest: vision, Recipe: recipe, Terms: digest}, termsID: checker.CheckerTerms, valid: valid})
	}
	return candidates, nil
}
