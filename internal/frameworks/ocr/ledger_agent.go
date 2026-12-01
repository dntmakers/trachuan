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

type correctedCheckLedgerRecord struct {
	Kind                    string `json:"kind"`
	RunID                   string `json:"run_id"`
	Sequence                uint64 `json:"sequence"`
	Previous                string `json:"previous"`
	AgentRunID              string `json:"agent_run_id"`
	CheckKey                string `json:"check_key"`
	ModelID                 string `json:"model_id"`
	CorrectedManifestSHA256 string `json:"corrected_manifest_sha256"`
	TermsID                 string `json:"terms_id"`
	TermsDigest             string `json:"terms_digest"`
	Evidence                string `json:"evidence_sha256"`
	At                      string `json:"at"`
}

func validateAgentLedgerRecord(record ledgerRecord) error {
	clean := ledgerRecord{Kind: "agent_check", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, AgentRunID: record.AgentRunID, CheckKey: record.CheckKey, ModelID: record.ModelID, CorrectedManifestSHA256: record.CorrectedManifestSHA256, TermsID: record.TermsID, TermsDigest: record.TermsDigest, Evidence: record.Evidence, At: record.At}
	if record != clean || (record.CorrectedManifestSHA256 != "" && !validHex(record.CorrectedManifestSHA256, 64)) || !validHex(record.RunID, 32) || !validHex(record.Previous, 64) || !validHex(record.AgentRunID, 32) || !validHex(record.CheckKey, 64) || !validHex(record.TermsDigest, 64) || !validHex(record.Evidence, 64) || record.ModelID == "" || record.TermsID == "" || !validCheckString(record.ModelID) || !validCheckString(record.TermsID) || len(record.ModelID) > 256 || len(record.TermsID) > 256 {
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
	if record.CorrectedManifestSHA256 != "" {
		return json.Marshal(correctedCheckLedgerRecord{record.Kind, record.RunID, record.Sequence, record.Previous, record.AgentRunID, record.CheckKey, record.ModelID, record.CorrectedManifestSHA256, record.TermsID, record.TermsDigest, record.Evidence, record.At})
	}
	return json.Marshal(agentLedgerRecord{record.Kind, record.RunID, record.Sequence, record.Previous, record.AgentRunID, record.CheckKey, record.ModelID, record.TermsID, record.TermsDigest, record.Evidence, record.At})
}

type correctionLedgerRecord struct {
	Kind                      string `json:"kind"`
	RunID                     string `json:"run_id"`
	Sequence                  uint64 `json:"sequence"`
	Previous                  string `json:"previous"`
	AgentRunID                string `json:"agent_run_id"`
	CorrectionKey             string `json:"correction_key"`
	ModelID                   string `json:"model_id"`
	VisionManifestSHA256      string `json:"vision_manifest_sha256"`
	SourceCheckManifestSHA256 string `json:"source_check_manifest_sha256"`
	TermsID                   string `json:"terms_id"`
	TermsDigest               string `json:"terms_digest"`
	Evidence                  string `json:"evidence_sha256"`
	At                        string `json:"at"`
}

func validateCorrectionLedgerRecord(record ledgerRecord) error {
	clean := ledgerRecord{Kind: "ocr_correction", RunID: record.RunID, Sequence: record.Sequence, Previous: record.Previous, AgentRunID: record.AgentRunID, CorrectionKey: record.CorrectionKey, ModelID: record.ModelID, VisionManifestSHA256: record.VisionManifestSHA256, SourceCheckManifestSHA256: record.SourceCheckManifestSHA256, TermsID: record.TermsID, TermsDigest: record.TermsDigest, Evidence: record.Evidence, At: record.At}
	if record != clean || !validHex(record.RunID, 32) || !validHex(record.Previous, 64) || !validHex(record.AgentRunID, 32) || !validHex(record.CorrectionKey, 64) || !validHex(record.VisionManifestSHA256, 64) || !validHex(record.SourceCheckManifestSHA256, 64) || !validHex(record.TermsDigest, 64) || !validHex(record.Evidence, 64) || record.ModelID == "" || record.TermsID == "" || !validCheckString(record.ModelID) || !validCheckString(record.TermsID) || len(record.ModelID) > 256 || len(record.TermsID) > 256 {
		return errors.New("invalid correction record")
	}
	if _, err := utcTime(record.At); err != nil {
		return errors.New("invalid correction time")
	}
	return nil
}

func encodeCorrectionLedgerRecord(record ledgerRecord) ([]byte, error) {
	if err := validateCorrectionLedgerRecord(record); err != nil {
		return nil, err
	}
	return json.Marshal(correctionLedgerRecord{record.Kind, record.RunID, record.Sequence, record.Previous, record.AgentRunID, record.CorrectionKey, record.ModelID, record.VisionManifestSHA256, record.SourceCheckManifestSHA256, record.TermsID, record.TermsDigest, record.Evidence, record.At})
}

type agentReplay struct {
	keys map[string]map[string]bool
	runs map[string]bool
}

func newAgentReplay() agentReplay {
	return agentReplay{keys: map[string]map[string]bool{"agent_check": {}, "ocr_correction": {}}, runs: map[string]bool{}}
}

func (a agentReplay) add(record ledgerRecord) error {
	key := record.CheckKey
	validate := validateAgentLedgerRecord
	if record.Kind == "ocr_correction" {
		key, validate = record.CorrectionKey, validateCorrectionLedgerRecord
	}
	if err := validate(record); err != nil {
		return err
	}
	if a.keys[record.Kind][key] || a.runs[record.AgentRunID] {
		return errors.New("duplicate agent completion")
	}
	a.keys[record.Kind][key] = true
	a.runs[record.AgentRunID] = true
	return nil
}

func rejectAgentFields(record ledgerRecord) error {
	if record.Kind != "agent_check" && record.Kind != "ocr_correction" && (record.AgentRunID != "" || record.ModelID != "") {
		return errors.New("unexpected agent check fields")
	}
	if record.Kind != "ocr_correction" && (record.CorrectionKey != "" || record.VisionManifestSHA256 != "" || record.SourceCheckManifestSHA256 != "") {
		return errors.New("unexpected correction fields")
	}
	if record.Kind != "agent_check" && record.CorrectedManifestSHA256 != "" {
		return errors.New("unexpected corrected check fields")
	}
	return nil
}
