package ocrcheck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"golang.org/x/sys/unix"
)

type ScanFinding struct {
	Subject, ID, Reason string
}

var scanReasons = []struct{ phrase, reason string }{
	{"names no submission", "orphan_capture"},
	{"belongs to more than one submission", "shared_batch"},
	{"differ from the call journal", "cursor_mismatch"},
	{"without a replay record", "unjournaled_version2_capture"},
	{"has no allocated call", "call_mismatch"},
	{"differs from its allocated call", "call_mismatch"},
	{"differs from the frozen membership", "membership_mismatch"},
	{"membership differs from its replay record", "membership_mismatch"},
	{"inconsistent membership", "membership_mismatch"},
	{"conflicting batch identities", "membership_mismatch"},
	{"appeared for an interrupted call", "interrupted_call_file"},
	{"differs from its recorded digest", "digest_mismatch"},
	{"without its capture", "missing_capture"},
	{"mixed-version corruption", "mixed_version"},
	{"unrecognized OCR capture file", "unrecognized_entry"},
}

var scanID = regexp.MustCompile(`\b[0-9a-f]{32}\b`)

func scanFinding(err error) ScanFinding {
	text := err.Error()
	finding := ScanFinding{Subject: "journal", ID: scanID.FindString(text), Reason: "scan_refused"}
	for _, r := range scanReasons {
		if strings.Contains(text, r.phrase) {
			finding.Reason = r.reason
			return finding
		}
	}
	return finding
}

func (d *Database) PreEnableScan(ctx context.Context) ([]ScanFinding, error) {
	findings := captureFindings(d.root)
	if len(findings) == 0 {
		if _, err := d.ScanCaptures(ctx); err != nil {
			findings = append(findings, scanFinding(err))
		}
	}
	if c, ok := d.contract.(Contract); !ok || !c.Version2() {
		_, err := d.requireNoVersion2Evidence(ctx)
		var contract *batchapi.ContractError
		switch {
		case errors.As(err, &contract) && contract.Code == batchapi.CodeGateMissing:
			findings = append(findings, ScanFinding{Subject: "journal", Reason: "version2_evidence_without_gate"})
		case err != nil:
			return nil, err
		}
	}
	open, err := store.New(d.pool).ListOCRCheckUnjournaledOpenBatches(ctx)
	if err != nil {
		return nil, fmt.Errorf("list open OCR batch submissions: %w", err)
	}
	for _, id := range open {
		findings = append(findings, ScanFinding{Subject: "submission", ID: id, Reason: "no_replay_record"})
	}
	return findings, nil
}

func captureFindings(root string) []ScanFinding {
	dir := filepath.Join(root, batchCaptureDir)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() {
		return []ScanFinding{{Subject: "capture_directory", Reason: "unreadable"}}
	}
	var findings []ScanFinding
	private := privateInfo(info)
	if !private {
		findings = append(findings, ScanFinding{Subject: "capture_directory", Reason: "not_private"})
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return append(findings, ScanFinding{Subject: "capture_directory", Reason: "unreadable"})
	}
	unrecognized := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".capture-") {
			continue
		}
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validAccountFingerprint(id) {
			unrecognized = true
			continue
		}
		if reason := strictCaptureReason(root, dir, e, private); reason != "" {
			findings = append(findings, ScanFinding{Subject: "capture", ID: id, Reason: reason})
		}
	}
	if unrecognized {
		findings = append(findings, ScanFinding{Subject: "capture_directory", Reason: "unrecognized_entry"})
	}
	return findings
}

func strictCaptureReason(root, dir string, e os.DirEntry, privateDirectory bool) string {
	if !e.Type().IsRegular() {
		return "not_regular"
	}
	f, err := os.OpenFile(filepath.Join(dir, e.Name()), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return "unreadable"
	}
	info, err := f.Stat()
	_ = f.Close()
	switch {
	case err != nil || !info.Mode().IsRegular():
		return "not_regular"
	case !privateInfo(info):
		return "not_private"
	case !privateDirectory:
		return ""
	}
	_, err = batchapi.ReadResponseCapture(root, filepath.Join(batchCaptureDir, e.Name()), batchapi.OCRCaptures)
	switch {
	case errors.Is(err, batchapi.ErrCaptureTooLarge):
		return "too_large"
	case err != nil:
		return "invalid"
	}
	return ""
}
