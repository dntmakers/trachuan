package ocr

import (
	"encoding/json"
	"errors"
)

type agentLedgerRecord struct {
	Kind        string `json:"kind"`
	RunID       string `json:"run_id"`
	Sequence    uint64 `json:"sequence"`
	Previous    string `json:"previous"`
	AgentRunID  string `json:"agent_run_id"`
	CheckKey    string `json:"check_key"`
	ModelID     string `json:"model_id"`
	TermsID     string `json:"terms_id"`
	TermsDigest string `json:"terms_digest"`
	Evidence    string `json:"evidence_sha256"`
	At          string `json:"at"`
}

func validateAgentLedgerRecord(record ledgerRecord) error {
	clean := ledgerRecord{Kind: "agent_check", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, AgentRunID: record.AgentRunID, CheckKey: record.CheckKey, ModelID: record.ModelID, TermsID: record.TermsID, TermsDigest: record.TermsDigest, Evidence: record.Evidence, At: record.At}
	if record != clean || !validHex(record.RunID, 32) || !validHex(record.Previous, 64) || !validHex(record.AgentRunID, 32) || !validHex(record.CheckKey, 64) || !validHex(record.TermsDigest, 64) || !validHex(record.Evidence, 64) || record.ModelID == "" || record.TermsID == "" || !validCheckString(record.ModelID) || !validCheckString(record.TermsID) || len(record.ModelID) > 256 || len(record.TermsID) > 256 {
		return errors.New("invalid agent check record")
	}
	if _, err := utcTime(record.At); err != nil {
		return errors.New("invalid agent check time")
	}
	return nil
}

func encodeAgentLedgerRecord(record ledgerRecord) ([]byte, error) {
	if err := validateAgentLedgerRecord(record); err != nil {
		return nil, err
	}
	return json.Marshal(agentLedgerRecord{record.Kind, record.RunID, record.Sequence, record.Previous, record.AgentRunID, record.CheckKey, record.ModelID, record.TermsID, record.TermsDigest, record.Evidence, record.At})
}

func (sequence *ledgerSequence) appendAgentCheck(run, key, model, termsID, termsDigest, evidence, at string) error {
	return sequence.append(ledgerRecord{Kind: "agent_check", AgentRunID: run, CheckKey: key, ModelID: model, TermsID: termsID, TermsDigest: termsDigest, Evidence: evidence, At: at})
}
