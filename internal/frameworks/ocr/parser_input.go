package ocr

import (
	"errors"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/registry"
)

type parserInputPolicy struct {
	legacy    bool
	approvals map[EditionKey]parserApproval
}

func approvalPolicy(reg *registry.Registry, approvalBytes []byte) (parserInputPolicy, error) {
	if approvalBytes == nil {
		return parserInputPolicy{}, nil
	}
	approvals, err := parseApprovals(approvalBytes, reg)
	if err != nil {
		return parserInputPolicy{}, fmt.Errorf("parse OCR approvals: %w", err)
	}
	return parserInputPolicy{approvals: approvals}, nil
}

func parserInputs(policy parserInputPolicy, reg *registry.Registry, decisions map[EditionKey]GateDecision) (map[EditionKey]GateDecision, error) {
	if reg == nil {
		return nil, errors.New("OCR registry missing")
	}
	editions := make(map[EditionKey]registry.Framework, len(reg.Frameworks))
	for _, f := range reg.Frameworks {
		editions[EditionKey{Code: f.Code, Version: f.Version}] = f
	}
	inputs := make(map[EditionKey]GateDecision, len(decisions))
	for key, decision := range decisions {
		edition, ok := editions[key]
		if !ok {
			return nil, errors.New("OCR decision for an unregistered edition")
		}
		inputs[key] = parserInput(policy, edition, decision)
	}
	return inputs, nil
}

func parserInput(policy parserInputPolicy, edition registry.Framework, decision GateDecision) GateDecision {
	if !decision.Admitted {
		return GateDecision{}
	}
	if policy.legacy {
		return decision
	}
	approval, ok := policy.approvals[EditionKey{Code: edition.Code, Version: edition.Version}]
	pdf := registeredOCRPDF(edition)
	if !ok || pdf == "" || approval.PDFSHA256 != pdf || !validHex(decision.PagesSHA256, 64) || approval.PagesSHA256 != decision.PagesSHA256 {
		return GateDecision{}
	}
	return decision
}

func registeredOCRPDF(edition registry.Framework) string {
	if edition.OCR == nil {
		return ""
	}
	for _, file := range edition.Files {
		if file.Path == edition.OCR.Source {
			return file.SHA256
		}
	}
	return ""
}
