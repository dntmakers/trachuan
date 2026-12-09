package batchapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type CaptureProfile int

const (
	OCRCaptures CaptureProfile = iota + 1
	ClassificationCaptures
)

const captureFormatVersion = 2

type CapturedRequest struct {
	CustomID    string `json:"custom_id"`
	RequestHash string `json:"request_hash,omitempty"`
}

type ResponseCapture struct {
	Historical         bool
	SHA256             string
	IntentID           string
	CaptureID          string
	Operation          string
	AccountFingerprint string
	Status             int
	Body               []byte
	ReadComplete       bool
	ReadErrorClass     string
	RequestID          string
	Requests           []CapturedRequest
	ProviderJobID      string
	GetSequence        int64
	BodyTooLarge       bool
}

type captureEnvelope struct {
	FormatVersion      int               `json:"format_version"`
	IntentID           string            `json:"intent_id"`
	CaptureID          string            `json:"capture_id"`
	Operation          string            `json:"operation"`
	AccountFingerprint string            `json:"account_fingerprint"`
	HTTPStatus         int               `json:"http_status"`
	Body               []byte            `json:"body"`
	BodyBytes          int               `json:"body_bytes"`
	ReadComplete       bool              `json:"read_complete"`
	ReadErrorClass     string            `json:"read_error_class"`
	RequestID          string            `json:"request_id"`
	Requests           []CapturedRequest `json:"requests,omitempty"`
	ProviderJobID      string            `json:"provider_job_id,omitempty"`
	GetSequence        int64             `json:"get_sequence,omitempty"`
}

func NewCaptureID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("create capture identity: %w", err)
	}
	return hex.EncodeToString(id[:]), nil
}

func (p CaptureProfile) validate(c ResponseCapture) error {
	if p != OCRCaptures && p != ClassificationCaptures {
		return fmt.Errorf("unknown capture profile")
	}
	if !lowerHexID(c.IntentID, 16) || !lowerHexID(c.CaptureID, 16) || !lowerHexID(c.AccountFingerprint, 16) {
		return fmt.Errorf("invalid capture identity")
	}
	if c.Body == nil || (c.RequestID != "" && !validRequestID(c.RequestID)) {
		return fmt.Errorf("invalid captured response")
	}
	switch c.ReadErrorClass {
	case ReadNone, ReadMissingBody, ReadError, ReadTransportError:
	default:
		return fmt.Errorf("invalid capture read class")
	}
	if c.ReadComplete != (c.ReadErrorClass == ReadNone) || (c.ReadErrorClass == ReadMissingBody && len(c.Body) > 0) {
		return fmt.Errorf("inconsistent capture completeness")
	}
	if c.Status == 0 && (c.ReadErrorClass != ReadTransportError || len(c.Body) > 0 || c.RequestID != "") || c.Status != 0 && (c.Status < 100 || c.Status > 599) {
		return fmt.Errorf("invalid captured status")
	}
	switch c.Operation {
	case "create":
		if c.ProviderJobID != "" || c.GetSequence != 0 {
			return fmt.Errorf("create capture has Get fields")
		}
		return p.validateRequests(c.Requests)
	case "get":
		if c.Requests != nil || !validRequestID(c.ProviderJobID) || (p == OCRCaptures) != (c.GetSequence > 0) || c.GetSequence < 0 {
			return fmt.Errorf("invalid Get capture fields")
		}
		return nil
	}
	return fmt.Errorf("invalid capture operation")
}

func (p CaptureProfile) validateRequests(requests []CapturedRequest) error {
	if len(requests) == 0 || len(requests) > maxCaptureRequests {
		return fmt.Errorf("create capture request count is outside the provider limit")
	}
	seen := map[string]bool{}
	for _, r := range requests {
		if !validCustomID(r.CustomID) || seen[r.CustomID] || (p == ClassificationCaptures) != lowerHexID(r.RequestHash, 32) || (p == OCRCaptures && r.RequestHash != "") {
			return fmt.Errorf("invalid captured request membership")
		}
		seen[r.CustomID] = true
	}
	return nil
}

func encodeResponseCapture(c ResponseCapture, p CaptureProfile, limit int64) ([]byte, error) {
	if c.Historical {
		return nil, fmt.Errorf("historical captures are never written")
	}
	if bound := captureBodyLimit(limit); c.BodyTooLarge || int64(len(c.Body)) > bound {
		return nil, fmt.Errorf("%w: capture %s body exceeds %d bytes for a %d byte envelope", ErrCaptureTooLarge, c.CaptureID, bound, limit)
	}
	if err := p.validate(c); err != nil {
		return nil, err
	}
	data, err := json.Marshal(captureEnvelope{FormatVersion: captureFormatVersion, IntentID: c.IntentID, CaptureID: c.CaptureID, Operation: c.Operation, AccountFingerprint: c.AccountFingerprint, HTTPStatus: c.Status, Body: c.Body, BodyBytes: len(c.Body), ReadComplete: c.ReadComplete, ReadErrorClass: c.ReadErrorClass, RequestID: c.RequestID, Requests: c.Requests, ProviderJobID: c.ProviderJobID, GetSequence: c.GetSequence})
	if err != nil {
		return nil, fmt.Errorf("encode response capture: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: capture %s envelope is %d bytes, limit %d", ErrCaptureTooLarge, c.CaptureID, len(data), limit)
	}
	return data, nil
}

func PublishResponseCapture(root, dir string, c ResponseCapture, p CaptureProfile) (ResponseCapture, error) {
	if c.Body == nil {
		c.Body = []byte{}
	}
	data, err := encodeResponseCapture(c, p, maxCaptureBytes)
	if err != nil {
		return ResponseCapture{}, err
	}
	if err = publishOnce(root, dir, c.CaptureID+".json", data, (*os.File).Sync); err != nil {
		return ResponseCapture{}, fmt.Errorf("publish response capture %s: %w", c.CaptureID, err)
	}
	published, err := ReadResponseCapture(root, filepath.Join(dir, c.CaptureID+".json"), p)
	if err != nil {
		return ResponseCapture{}, err
	}
	digest := sha256.Sum256(data)
	if published.SHA256 != hex.EncodeToString(digest[:]) {
		return ResponseCapture{}, fmt.Errorf("published response capture %s differs", c.CaptureID)
	}
	return published, nil
}

func lowerHexID(v string, size int) bool {
	b, err := hex.DecodeString(v)
	return err == nil && len(b) == size && strings.ToLower(v) == v
}

func validCustomID(v string) bool { return len(v) <= 64 && validRequestID(v) }
