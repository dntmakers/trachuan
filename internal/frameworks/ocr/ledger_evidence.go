package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"time"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

type checkEvidence struct {
	Version     int             `json:"version"`
	Attempt     string          `json:"attempt"`
	CheckKey    string          `json:"check_key"`
	InputDigest string          `json:"input_sha256"`
	Usage       ClaudeUsage     `json:"usage"`
	Failure     string          `json:"failure,omitempty"`
	Result      *validatedCheck `json:"result,omitempty"`
}

func (s *ledgerSequence) checkEvidenceDir(work string) (string, error) {
	return s.ensureChildDirectory(filepath.Join(work, "ocr"), "calls")
}
func validEvidenceRecord(e checkEvidence, attempt ledgerRecord) bool {
	if e.Version != 1 || e.Attempt != attempt.ID || e.CheckKey != attempt.CheckKey || e.InputDigest != attempt.InputDigest || !e.Usage.Final || e.Usage.Input < 0 || e.Usage.Output < 0 || e.Usage.CacheRead < 0 || e.Usage.CacheCreation < 0 {
		return false
	}
	if e.Failure == "" {
		return e.Result != nil && e.Usage.CacheRead == 0 && e.Usage.CacheCreation == 0
	}
	return e.Result == nil && (e.Failure == "invalid_result" || e.Failure == "checker_error" || e.Failure == "unexpected_cache" || e.Failure == "unpriced_usage")
}
func (sequence *ledgerSequence) saveCheckEvidence(id string, key checkerKey, receipt countReceipt, pages []Page, usage ClaudeUsage, result *validatedCheck, failure string, now time.Time) (string, error) {
	l := sequence.ledger
	attempts, err := l.attempts()
	if err != nil {
		return "", err
	}
	attempt, ok := attempts[id]
	keyDigest, keyErr := key.digest()
	if !ok || attempt.record.Kind != "claude" || attempt.finished || attempt.abandoned || keyErr != nil || attempt.record.CheckKey != keyDigest || attempt.record.InputDigest != hashReceipt(receipt) {
		return "", errors.New("invalid checker evidence binding")
	}
	sent := false
	for _, record := range l.records {
		if record.Kind == "send" && record.Operation == "checker" && record.Parent == id {
			sent = true
			break
		}
	}
	if !sent {
		return "", errors.New("checker evidence has no send")
	}
	if result != nil {
		if validateErr := validateStoredCheck(*result, pages); validateErr != nil {
			return "", validateErr
		}
	}
	evidence := checkEvidence{Version: 1, Attempt: id, CheckKey: keyDigest, InputDigest: hashReceipt(receipt), Usage: usage, Failure: failure, Result: result}
	if !validEvidenceRecord(evidence, attempt.record) {
		return "", errors.New("invalid checker evidence")
	}
	data, err := json.Marshal(evidence)
	if err != nil || len(data) > 16*1024*1024 {
		return "", errors.New("cannot encode checker evidence")
	}
	digest := hashLine(data)
	if appendErr := sequence.append(ledgerRecord{Kind: "evidence", ID: id, At: now.UTC().Format(time.RFC3339Nano), Evidence: digest}); appendErr != nil {
		return "", appendErr
	}
	published, err := sequence.persistCheckEvidence(attempt.record, evidence)
	if err != nil || published != digest {
		return "", errors.New("cannot publish checker evidence")
	}
	return digest, nil
}
func (sequence *ledgerSequence) persistCheckEvidence(attempt ledgerRecord, evidence checkEvidence) (string, error) {
	l := sequence.ledger
	if !validEvidenceRecord(evidence, attempt) {
		return "", errors.New("invalid checker evidence")
	}
	data, err := json.Marshal(evidence)
	if err != nil || len(data) > 16*1024*1024 {
		return "", errors.New("cannot encode checker evidence")
	}
	dir, err := sequence.checkEvidenceDir(l.work)
	if err != nil {
		return "", err
	}
	if err = sequence.publishState(filepath.Join(dir, attempt.ID+".json"), data, false); err != nil {
		return "", err
	}
	return hashLine(data), nil
}
func readCheckEvidence(work string, attempt ledgerRecord) (checkEvidence, string, error) {
	path := filepath.Join(work, "ocr", "calls", attempt.ID+".json")
	data, err := readOCRPrivateFile(path, 16*1024*1024)
	if err != nil {
		return checkEvidence{}, "", err
	}
	if _, err = steprecipe.CanonicalJSON(data); err != nil {
		return checkEvidence{}, "", errors.New("invalid checker evidence")
	}
	var evidence checkEvidence
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&evidence) != nil {
		return checkEvidence{}, "", errors.New("invalid checker evidence")
	}
	encoded, err := json.Marshal(evidence)
	if err != nil || !bytes.Equal(encoded, data) || !validEvidenceRecord(evidence, attempt) {
		return checkEvidence{}, "", errors.New("invalid checker evidence")
	}
	return evidence, hashLine(data), nil
}
func validateStoredCheck(result validatedCheck, pages []Page) error {
	payload, err := json.Marshal(struct {
		WrongDocument bool            `json:"wrong_document"`
		Coverage      []checkCoverage `json:"coverage"`
		Findings      []checkFinding  `json:"findings"`
	}{result.WrongDocument, result.Coverage, result.Findings})
	if err != nil {
		return errors.New("invalid stored checker result")
	}
	valid, err := validateCheckPayload(payload, pages)
	if err != nil {
		return err
	}
	if result.DroppedEqual < 0 {
		return errors.New("invalid stored checker result")
	}
	valid.DroppedEqual = result.DroppedEqual
	if !reflect.DeepEqual(valid, result) {
		return errors.New("invalid stored checker result")
	}
	return nil
}
