package ocr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/releaseverify"
)

type overrunApproval struct {
	SchemaVersion int    `json:"schema_version"`
	Code          string `json:"code"`
	Version       string `json:"version"`
	PDF           string `json:"pdf_sha256"`
	Cap           string `json:"cap_sha256"`
	Attempt       string `json:"overrun_attempt_id"`
}
type overrunCap struct {
	Code           string `json:"code"`
	Version        string `json:"version"`
	SourceSHA256   string `json:"source_sha256"`
	ApprovedOn     string `json:"approved_on"`
	VisionRequests int    `json:"vision_requests"`
	ClaudeUSD      string `json:"claude_usd,omitempty"`
	CheckerUSD     string `json:"checker_usd,omitempty"`
}

func capBytes(c registry.OCRCap) ([]byte, error) {
	return json.Marshal(overrunCap{Code: c.Code, Version: c.Version, SourceSHA256: c.SourceSHA256, ApprovedOn: c.ApprovedOn, VisionRequests: c.VisionRequests, ClaudeUSD: c.ClaudeUSD, CheckerUSD: c.CheckerUSD})
}
func readOverrunApproval(work, digest string) (overrunApproval, []byte, error) {
	if !validHex(digest, 64) {
		return overrunApproval{}, nil, errors.New("invalid overrun approval digest")
	}
	dir := filepath.Join(work, "ocr", "overrun-approvals", digest)
	checked, err := releaseverify.OpenPrivateDirectory(dir)
	if err != nil {
		return overrunApproval{}, nil, err
	}
	_ = checked.Close()
	return readOverrunApprovalWith(digest, func(name string) ([]byte, error) {
		return readOCRPrivateFile(filepath.Join(dir, name), 16384)
	})
}

func readOverrunApprovalWith(digest string, read func(string) ([]byte, error)) (overrunApproval, []byte, error) {
	var approval overrunApproval
	if !validHex(digest, 64) {
		return approval, nil, errors.New("invalid overrun approval digest")
	}
	data, err := read("approval.json")
	if err != nil {
		return approval, nil, fmt.Errorf("read overrun approval: %w", err)
	}
	if hashLine(data) != digest || !validJSONUnicode(data) {
		return approval, nil, errors.New("invalid overrun approval")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&approval) != nil {
		return approval, nil, errors.New("invalid overrun approval")
	}
	encoded, err := json.Marshal(approval)
	if err != nil || !bytes.Equal(encoded, data) || approval.SchemaVersion != 1 || approval.Code == "" || approval.Version == "" || !validHex(approval.PDF, 64) || !validHex(approval.Cap, 64) || !validHex(approval.Attempt, 32) {
		return approval, nil, errors.New("invalid overrun approval")
	}
	capData, err := read("cap.json")
	if err != nil {
		return approval, nil, fmt.Errorf("read overrun cap: %w", err)
	}
	if hashLine(capData) != approval.Cap || !validJSONUnicode(capData) {
		return approval, nil, errors.New("invalid overrun cap")
	}
	var cap overrunCap
	dec = json.NewDecoder(bytes.NewReader(capData))
	dec.DisallowUnknownFields()
	if dec.Decode(&cap) != nil {
		return approval, nil, errors.New("invalid overrun cap")
	}
	encoded, err = json.Marshal(cap)
	if err != nil || !bytes.Equal(encoded, capData) || cap.Code != approval.Code || cap.Version != approval.Version || cap.SourceSHA256 != approval.PDF || cap.VisionRequests <= 0 {
		return approval, nil, errors.New("invalid overrun cap")
	}
	if _, err = time.Parse("2006-01-02", cap.ApprovedOn); err != nil {
		return approval, nil, errors.New("invalid overrun cap")
	}
	if _, err = (registry.OCRCap{ClaudeUSD: cap.ClaudeUSD, CheckerUSD: cap.CheckerUSD}).ClaudeMicroUSD(); err != nil {
		return approval, nil, errors.New("invalid overrun cap")
	}
	return approval, capData, nil
}
func findOverrunApproval(work string, cap registry.OCRCap, id string) (string, error) {
	expected, err := capBytes(cap)
	if err != nil {
		return "", err
	}
	root := filepath.Join(work, "ocr", "overrun-approvals")
	dir, err := releaseverify.OpenPrivateDirectory(root)
	if err != nil {
		return "", errors.New("missing overrun approval")
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.Readdirnames(-1)
	if err != nil || len(names) > 10000 {
		return "", errors.New("invalid overrun approvals")
	}
	for _, name := range names {
		approval, capData, readErr := readOverrunApproval(work, name)
		if readErr == nil && approval.Code == cap.Code && approval.Version == cap.Version && approval.PDF == cap.SourceSHA256 && approval.Attempt == id && bytes.Equal(capData, expected) {
			return name, nil
		}
	}
	return "", errors.New("missing current overrun approval")
}

type approvalReader func(string) (overrunApproval, []byte, error)

func liveApprovalReader(work string) approvalReader {
	return func(name string) (overrunApproval, []byte, error) {
		return readOverrunApproval(work, name)
	}
}

func sealedApprovalReader(sealed sealedFileReader) approvalReader {
	return func(name string) (overrunApproval, []byte, error) {
		return readOverrunApprovalWith(name, func(member string) ([]byte, error) {
			return sealed.read(filepath.ToSlash(filepath.Join("ocr", "overrun-approvals", name, member)), 16384)
		})
	}
}

func verifyOverrunRecords(read approvalReader, records []ledgerRecord) error {
	attempts := map[string]ledgerRecord{}
	latest := map[string]string{}
	disabled := map[string]bool{}
	for _, record := range records {
		switch record.Kind {
		case "vision", "claude", "openai":
			if record.Kind == "vision" {
				if record.OverrunApproval != "" {
					return errors.New("unexpected Vision overrun approval")
				}
				attempts[record.ID] = record
				continue
			}
			key := record.Code + "\x00" + record.Version + "\x00" + record.PDF
			id := latest[key]
			if id == "" && record.OverrunApproval != "" {
				return errors.New("unexpected overrun approval")
			}
			if id != "" {
				if record.OverrunApproval == "" {
					return errors.New("missing overrun approval")
				}
				approval, _, err := read(record.OverrunApproval)
				if err != nil {
					return fmt.Errorf("read overrun approval binding: %w", err)
				}
				if approval.Attempt != id || approval.Code != record.Code || approval.Version != record.Version || approval.PDF != record.PDF {
					return errors.New("invalid overrun approval binding")
				}
			}
			attempts[record.ID] = record
		case "send":
			if record.Operation != "checker" {
				continue
			}
			attempt, ok := attempts[record.Parent]
			if !ok {
				continue
			}
			if disabled[attempt.RecipeSHA256] {
				return errors.New("disabled checker recipe")
			}
			stop := latest[attempt.Code+"\x00"+attempt.Version+"\x00"+attempt.PDF]
			if stop != "" {
				if attempt.OverrunApproval == "" {
					return errors.New("missing checker send approval")
				}
				approval, _, err := read(attempt.OverrunApproval)
				if err != nil || approval.Attempt != stop || approval.Code != attempt.Code || approval.Version != attempt.Version || approval.PDF != attempt.PDF {
					return errors.New("invalid checker send approval")
				}
			}
		case "input_bound_breach":
			attempt, ok := attempts[record.ID]
			if ok {
				disabled[attempt.RecipeSHA256] = true
				latest[attempt.Code+"\x00"+attempt.Version+"\x00"+attempt.PDF] = record.ID
			}
		case "complete":
			attempt, ok := attempts[record.ID]
			if ok && record.Cost > attempt.Reserved {
				latest[attempt.Code+"\x00"+attempt.Version+"\x00"+attempt.PDF] = record.ID
			}
		}
	}
	return nil
}
func (l *ledger) checkerOverrunApproval(cap registry.OCRCap) (string, error) {
	stop := latestOverrun(l.records, cap)
	if stop == "" {
		return "", nil
	}
	if l.registry == nil {
		return "", errors.New("missing OCR registry for overrun approval")
	}
	registered, err := l.registry.OCRCapFor(cap.Code, cap.Version, cap.SourceSHA256)
	if err != nil {
		return "", err
	}
	return findOverrunApproval(l.work, registered, stop)
}

func latestOverrun(records []ledgerRecord, cap registry.OCRCap) string {
	attempts := map[string]ledgerRecord{}
	latest := ""
	for _, record := range records {
		if record.Kind == "claude" || record.Kind == "openai" {
			attempts[record.ID] = record
		}
		if record.Kind == "complete" || record.Kind == "input_bound_breach" {
			attempt, ok := attempts[record.ID]
			if ok && attempt.Code == cap.Code && attempt.Version == cap.Version && attempt.PDF == cap.SourceSHA256 && (record.Kind == "input_bound_breach" || record.Cost > attempt.Reserved) {
				latest = record.ID
			}
		}
	}
	return latest
}
