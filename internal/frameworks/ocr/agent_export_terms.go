package ocr

import (
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

const agentTermsID = "coding-agents-2026-11-30"
const agentRecipeID = "agent-sol/framework-ocr-check-agent-1"

func agentExportTerms(reg *registry.Registry, edition registry.Framework, now time.Time) (string, error) {
	if reg == nil || edition.OCR == nil {
		return "", errors.New("missing agent checker")
	}
	pairs, err := registryCheckers(edition.OCR)
	if err != nil {
		return "", err
	}
	found := false
	for _, pair := range pairs {
		if pair.CheckerRecipe == agentRecipeID && pair.CheckerTerms == agentTermsID {
			if found {
				return "", errors.New("duplicate agent checker")
			}
			found = true
		}
	}
	if !found {
		return "", errors.New("missing agent checker")
	}
	digest, ok := captureTerm(reg.OCRProviderTerms, agentTermsID, "coding-agents")
	if !ok {
		return "", errors.New("invalid agent terms")
	}
	term := reg.OCRProviderTerms[agentTermsID]
	start, err := time.Parse("2006-01-02", term.ApprovedOn)
	if err != nil {
		return "", err
	}
	end, err := time.Parse("2006-01-02", term.ReviewUntil)
	if err != nil {
		return "", err
	}
	if now.Before(start) || !now.Before(end.AddDate(0, 0, 1)) {
		return "", errors.New("agent terms window closed")
	}
	return digest, nil
}
