package batchapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

func versionFields() []string {
	return []string{"format_version", "intent_id", "capture_id", "operation", "account_fingerprint", "http_status", "body", "body_bytes", "read_complete", "read_error_class", "request_id"}
}

func historicalFields(p CaptureProfile) []string {
	if p == OCRCaptures {
		return []string{"operation", "submission_id", "http_status", "body"}
	}
	return []string{"intent_id", "capture_id", "operation", "account_fingerprint", "http_status", "body"}
}

func ReadResponseCapture(root, rel string, p CaptureProfile) (ResponseCapture, error) {
	id, ok := strings.CutSuffix(filepath.Base(rel), ".json")
	if !ok || !lowerHexID(id, 16) {
		return ResponseCapture{}, fmt.Errorf("invalid response capture name")
	}
	data, err := readCaptureFile(root, rel, maxCaptureBytes)
	if err != nil {
		return ResponseCapture{}, err
	}
	c, err := decodeResponseCapture(data, id, p)
	if err != nil {
		return ResponseCapture{}, fmt.Errorf("corrupt response capture %s: %w", id, err)
	}
	digest := sha256.Sum256(data)
	c.SHA256 = hex.EncodeToString(digest[:])
	return c, nil
}

func decodeResponseCapture(data []byte, id string, p CaptureProfile) (ResponseCapture, error) {
	fields, err := DecodeEvidenceObject(data, slices.Concat(versionFields(), historicalFields(OCRCaptures), []string{"requests", "provider_job_id", "get_sequence", "batch_id", "custom_ids"})...)
	if err != nil {
		return ResponseCapture{}, err
	}
	op, _ := evidenceString(fields["operation"])
	if _, versioned := fields["format_version"]; !versioned {
		return decodeHistorical(fields, id, op, p)
	}
	if string(fields["format_version"]) != "2" {
		return ResponseCapture{}, fmt.Errorf("unknown response capture version")
	}
	allowed := versionFields()
	switch {
	case op == "create":
		allowed = append(allowed, "requests")
	case op == "get" && p == OCRCaptures:
		allowed = append(allowed, "provider_job_id", "get_sequence")
	case op == "get":
		allowed = append(allowed, "provider_job_id")
	}
	if err = exactFields(fields, allowed); err != nil {
		return ResponseCapture{}, err
	}
	var env captureEnvelope
	if err = json.Unmarshal(data, &env); err != nil {
		return ResponseCapture{}, fmt.Errorf("decode response capture: %w", err)
	}
	if err = canonicalBody(fields["body"]); err != nil || env.BodyBytes != len(env.Body) || env.CaptureID != id {
		return ResponseCapture{}, fmt.Errorf("response capture body or identity differs")
	}
	if env.Requests, err = decodeRequests(fields["requests"], p == ClassificationCaptures); err != nil {
		return ResponseCapture{}, err
	}
	c := ResponseCapture{IntentID: env.IntentID, CaptureID: env.CaptureID, Operation: env.Operation, AccountFingerprint: env.AccountFingerprint, Status: env.HTTPStatus, Body: env.Body, ReadComplete: env.ReadComplete, ReadErrorClass: env.ReadErrorClass, RequestID: env.RequestID, Requests: env.Requests, ProviderJobID: env.ProviderJobID, GetSequence: env.GetSequence}
	return c, p.validate(c)
}

func decodeHistorical(fields map[string]json.RawMessage, id, op string, p CaptureProfile) (ResponseCapture, error) {
	c := ResponseCapture{Historical: true, CaptureID: id, Operation: op}
	allowed := historicalFields(p)
	idField, batchField, requestField := "intent_id", "provider_job_id", "requests"
	switch p {
	case OCRCaptures:
		idField, batchField, requestField = "submission_id", "batch_id", "custom_ids"
	case ClassificationCaptures:
	default:
		return c, fmt.Errorf("unknown capture profile")
	}
	switch op {
	case "create":
		allowed = append(allowed, requestField)
	case "get":
		allowed = append(allowed, batchField)
	default:
		return c, fmt.Errorf("invalid capture operation")
	}
	if err := exactFields(fields, allowed); err != nil {
		return c, err
	}
	var err error
	c.IntentID, _ = evidenceString(fields[idField])
	c.ProviderJobID, _ = evidenceString(fields[batchField])
	if p == ClassificationCaptures {
		capture, _ := evidenceString(fields["capture_id"])
		c.AccountFingerprint, _ = evidenceString(fields["account_fingerprint"])
		c.Requests, err = decodeRequests(fields["requests"], true)
		if err != nil || capture != id || !lowerHexID(c.AccountFingerprint, 16) {
			return c, fmt.Errorf("invalid historical capture identity")
		}
	} else if c.Requests, err = decodeCustomIDs(fields["custom_ids"]); err != nil {
		return c, err
	}
	status, ok := TokenInteger(fields["http_status"], 0)
	if !ok || canonicalBody(fields["body"]) != nil || json.Unmarshal(fields["body"], &c.Body) != nil || c.Body == nil {
		return c, fmt.Errorf("invalid historical captured response")
	}
	c.Status = int(status)
	if !lowerHexID(c.IntentID, 16) || (c.Status != 0 && (c.Status < 100 || c.Status > 599)) || (op == "get" && c.ProviderJobID == "") {
		return c, fmt.Errorf("invalid historical capture fields")
	}
	if op == "create" {
		return c, p.validateRequests(c.Requests)
	}
	return c, nil
}

func exactFields(fields map[string]json.RawMessage, allowed []string) error {
	for _, name := range allowed {
		value, found := fields[name]
		if !found || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("missing or null capture field %s", name)
		}
	}
	for name := range fields {
		if !slices.Contains(allowed, name) {
			return fmt.Errorf("unexpected capture field %s", name)
		}
	}
	return nil
}

func canonicalBody(raw json.RawMessage) error {
	text, ok := evidenceString(raw)
	if !ok {
		return fmt.Errorf("capture body is not a string")
	}
	decoded, err := base64.StdEncoding.DecodeString(text)
	if err != nil || base64.StdEncoding.EncodeToString(decoded) != text {
		return fmt.Errorf("capture body is not canonical base64")
	}
	return nil
}

func decodeRequests(raw json.RawMessage, hashes bool) ([]CapturedRequest, error) {
	if raw == nil {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return nil, fmt.Errorf("invalid captured requests")
	}
	allowed := []string{"custom_id"}
	if hashes {
		allowed = append(allowed, "request_hash")
	}
	requests := make([]CapturedRequest, len(items))
	for i, item := range items {
		fields, err := DecodeEvidenceObject(item, "custom_id", "request_hash")
		if err != nil {
			return nil, err
		}
		if err = exactFields(fields, allowed); err != nil {
			return nil, err
		}
		var ok bool
		if requests[i].CustomID, ok = evidenceString(fields["custom_id"]); !ok {
			return nil, fmt.Errorf("invalid captured custom ID")
		}
		if hashes {
			if requests[i].RequestHash, ok = evidenceString(fields["request_hash"]); !ok {
				return nil, fmt.Errorf("invalid captured request hash")
			}
		}
	}
	return requests, nil
}

func decodeCustomIDs(raw json.RawMessage) ([]CapturedRequest, error) {
	if raw == nil {
		return nil, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return nil, fmt.Errorf("invalid historical custom IDs")
	}
	requests := make([]CapturedRequest, len(items))
	for i, item := range items {
		id, ok := evidenceString(item)
		if !ok {
			return nil, fmt.Errorf("invalid historical custom ID")
		}
		requests[i].CustomID = id
	}
	return requests, nil
}
