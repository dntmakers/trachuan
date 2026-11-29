package ocr

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestSealedApprovalReader_Binding(t *testing.T) {
	requireOCRFS(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(root, "snapshot")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	cap := registry.OCRCap{Code: "code", Version: "1", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	capData, err := capBytes(cap)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("b", 32)
	data, err := json.Marshal(overrunApproval{SchemaVersion: 1, Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, Cap: hashLine(capData), Attempt: id})
	if err != nil {
		t.Fatal(err)
	}
	name := hashLine(data)
	dir := filepath.Join(root, "ocr", "overrun-approvals", name)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string][]byte{"approval.json": data, "cap.json": capData} {
		if err = os.WriteFile(filepath.Join(dir, file), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := sealedApprovalReader(testSealedReader(t, root))
	approval, _, err := read(name)
	if err != nil || approval.Attempt != id {
		t.Fatalf("sealed approval: %v", err)
	}
	other := strings.Repeat("c", 32)
	records := []ledgerRecord{
		{Kind: "claude", ID: other, Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, Reserved: 1},
		{Kind: "complete", ID: other, Cost: 2},
		{Kind: "vision", ID: strings.Repeat("d", 32), Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, OverrunApproval: name},
	}
	if err = verifyOverrunRecords(read, records); err == nil {
		t.Fatal("accepted sealed approval for another attempt")
	}
	if err = os.WriteFile(filepath.Join(dir, "approval.json"), []byte("altered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = read(name); err == nil {
		t.Fatal("accepted altered approval")
	}
}

func TestVerifyOverrunRecords_ReaderBinding(t *testing.T) {
	records := []ledgerRecord{
		{Kind: "claude", ID: "first", Code: "code", Version: "1", PDF: "pdf", Reserved: 1},
		{Kind: "complete", ID: "first", Cost: 2},
		{Kind: "vision", ID: "second", Code: "code", Version: "1", PDF: "pdf", OverrunApproval: "approval"},
	}
	reader := func(name string) (overrunApproval, []byte, error) {
		if name != "approval" {
			return overrunApproval{}, nil, errors.New("missing")
		}
		return overrunApproval{Attempt: "first", Code: "code", Version: "1", PDF: "pdf"}, nil, nil
	}
	if err := verifyOverrunRecords(reader, records); err != nil {
		t.Fatal(err)
	}
	if err := verifyOverrunRecords(func(string) (overrunApproval, []byte, error) {
		return overrunApproval{Attempt: "different", Code: "code", Version: "1", PDF: "pdf"}, nil, nil
	}, records); err == nil {
		t.Fatal("accepted approval for another attempt")
	}
	records[2].PDF = "other"
	records[2].OverrunApproval = "approval"
	if err := verifyOverrunRecords(reader, records); err == nil {
		t.Fatal("accepted approval for another PDF")
	}
}

func TestCapBytes_CheckerAndLegacy(t *testing.T) {
	legacy := registry.OCRCap{Code: "code", Version: "1", SourceSHA256: strings.Repeat("a", 64), ApprovedOn: "2026-11-28", VisionRequests: 1, ClaudeUSD: "4.64"}
	got, err := capBytes(legacy)
	if err != nil || string(got) != `{"code":"code","version":"1","source_sha256":"`+strings.Repeat("a", 64)+`","approved_on":"2026-11-28","vision_requests":1,"claude_usd":"4.64"}` {
		t.Fatalf("legacy=%s err=%v", got, err)
	}
	legacy.ClaudeUSD, legacy.CheckerUSD = "", "4.64"
	got, err = capBytes(legacy)
	if err != nil || !strings.HasSuffix(string(got), `,"checker_usd":"4.64"}`) {
		t.Fatalf("checker=%s err=%v", got, err)
	}
}
