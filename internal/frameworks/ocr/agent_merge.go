package ocr

import (
	"encoding/json"
	"errors"
	"fmt"
)

type AgentBatchError struct {
	Batch int
	Err   error
}

func (e *AgentBatchError) Error() string { return fmt.Sprintf("batch %d: %v", e.Batch, e.Err) }
func (e *AgentBatchError) Unwrap() error { return e.Err }

func mergeAgentReplies(batches []agentBatch, replies [][]byte, pages []Page) (validatedCheck, error) {
	if len(batches) == 0 || len(batches) != len(replies) || len(pages) == 0 {
		return validatedCheck{}, errors.New("invalid agent batches")
	}
	merged := struct {
		WrongDocument bool            `json:"wrong_document"`
		Coverage      []checkCoverage `json:"coverage"`
		Findings      []checkFinding  `json:"findings"`
	}{Coverage: make([]checkCoverage, len(pages)), Findings: []checkFinding{}}
	seen := make([]bool, len(pages))
	var failures []error
	for i, batch := range batches {
		local := make([]Page, len(batch.Pages))
		for j, ref := range batch.Pages {
			if ref.PhysicalPage < 1 || ref.PhysicalPage > len(pages) || seen[ref.PhysicalPage-1] {
				return validatedCheck{}, errors.New("invalid agent physical pages")
			}
			seen[ref.PhysicalPage-1] = true
			local[j] = pages[ref.PhysicalPage-1]
		}
		valid, err := validateCheckPayload(replies[i], local)
		if err != nil {
			failures = append(failures, &AgentBatchError{Batch: batch.Batch, Err: err})
			continue
		}
		merged.WrongDocument = merged.WrongDocument || valid.WrongDocument
		for _, coverage := range valid.Coverage {
			coverage.Page = batch.Pages[coverage.Page-1].PhysicalPage
			merged.Coverage[coverage.Page-1] = coverage
		}
		var original struct {
			Findings []checkFinding `json:"findings"`
		}
		if err := json.Unmarshal(replies[i], &original); err != nil {
			failures = append(failures, &AgentBatchError{Batch: batch.Batch, Err: err})
			continue
		}
		for _, finding := range original.Findings {
			finding.Page = batch.Pages[finding.Page-1].PhysicalPage
			merged.Findings = append(merged.Findings, finding)
		}
	}
	if len(failures) != 0 {
		return validatedCheck{}, errors.Join(failures...)
	}
	for _, covered := range seen {
		if !covered {
			return validatedCheck{}, errors.New("missing agent physical page")
		}
	}
	raw, err := json.Marshal(merged)
	if err != nil {
		return validatedCheck{}, fmt.Errorf("encode merged agent result: %w", err)
	}
	return validateCheckPayload(raw, pages)
}
