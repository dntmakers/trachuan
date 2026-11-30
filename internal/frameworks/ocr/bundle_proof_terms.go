package ocr

import (
	"encoding/json"
	"errors"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func proofApprovals(records []ledgerRecord, kind, key, code, version, pdf, termsID, digest string, terms map[string]registry.OCRTerms) error {
	term, ok := terms[termsID]
	if !ok || registry.ValidateOCRTerms(map[string]registry.OCRTerms{termsID: term}) != nil {
		return errors.New("invalid bundle terms")
	}
	provider := "google-vision"
	operation := "vision"
	if kind == "check" {
		provider = "claude"
		if termsID == openAITermsID {
			provider = "openai"
		}
		operation = "checker"
	}
	data, err := json.Marshal(term)
	if err != nil || hashLine(data) != digest || term.Provider != provider {
		return errors.New("bundle terms mismatch")
	}
	start, err := time.Parse("2006-01-02", term.ApprovedOn)
	if err != nil {
		return err
	}
	end, err := time.Parse("2006-01-02", term.ReviewUntil)
	if err != nil {
		return err
	}
	end = end.AddDate(0, 0, 1)
	attempts := map[string]ledgerRecord{}
	approvals := map[string]ledgerRecord{}
	closed := map[string]bool{}
	for _, r := range records {
		if r.Kind == "vision" && kind == "vision" && r.Bundle == key || r.Kind == provider && kind == "check" && r.CheckKey == key {
			attempts[r.ID] = r
		}
		if r.Kind == "body_approved" {
			approvals[r.Parent] = r
		}
		if r.Kind == "not_sent" && r.Parent != "" {
			closed[r.Parent] = true
		}
	}
	for _, r := range records {
		a, found := attempts[r.Parent]
		if r.Kind != "send" || r.Operation != operation || !found {
			continue
		}
		if closed[r.ID] {
			continue
		}
		if a.Code != code || a.Version != version || a.PDF != pdf || a.TermsID != termsID || a.TermsDigest != digest || r.Code != code || r.Version != version || r.PDF != pdf || r.TermsID != termsID || r.TermsDigest != digest {
			return errors.New("paid intent binding mismatch")
		}
		approval, found := approvals[r.ID]
		if !found || approval.TermsDigest != digest {
			return errors.New("missing paid body approval")
		}
		at, e := utcTime(approval.At)
		if e != nil || at.Before(start) || !at.Before(end) {
			return errors.New("paid approval outside terms window")
		}
	}
	return nil
}
