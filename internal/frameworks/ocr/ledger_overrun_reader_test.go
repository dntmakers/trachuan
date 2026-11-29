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
		{Kind: "claude", ID: strings.Repeat("d", 32), Code: cap.Code, Version: cap.Version, PDF: cap.SourceSHA256, OverrunApproval: name},
	}
	if err = verifyOverrunRecords(read, records); err == nil || err.Error() != "invalid overrun approval binding" {
		t.Fatalf("wrong attempt binding: %v", err)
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
		{Kind: "claude", ID: "second", Code: "code", Version: "1", PDF: "pdf", OverrunApproval: "approval"},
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
	legacy := append([]ledgerRecord(nil), records...)
	legacy[2].Kind = "vision"
	if err := verifyOverrunRecords(reader, legacy); err != nil {
		t.Fatalf("legacy Vision approval: %v", err)
	}
	legacy[2].OverrunApproval = ""
	if err := verifyOverrunRecords(reader, legacy); err != nil {
		t.Fatalf("new Vision debit: %v", err)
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

func TestReadOverrunApproval_CapShapes(t *testing.T) {
	prefix := `{"code":"code","version":"1","source_sha256":"` + strings.Repeat("a", 64) + `","approved_on":"2026-11-28","vision_requests":1`
	for _, tc := range []struct {
		name, suffix string
		ok           bool
	}{
		{"legacy", `,"claude_usd":"4.64"}`, true},
		{"checker", `,"checker_usd":"4.64"}`, true},
		{"both", `,"claude_usd":"4.64","checker_usd":"4.64"}`, false},
		{"neither", `}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			capData := []byte(prefix + tc.suffix)
			approval, err := json.Marshal(overrunApproval{SchemaVersion: 1, Code: "code", Version: "1", PDF: strings.Repeat("a", 64), Cap: hashLine(capData), Attempt: strings.Repeat("b", 32)})
			if err != nil {
				t.Fatal(err)
			}
			read := func(name string) ([]byte, error) {
				switch name {
				case "approval.json":
					return approval, nil
				case "cap.json":
					return capData, nil
				default:
					return nil, errors.New("unexpected file")
				}
			}
			_, got, err := readOverrunApprovalWith(hashLine(approval), read)
			if (err == nil) != tc.ok {
				t.Fatalf("error=%v", err)
			}
			if err == nil && string(got) != string(capData) {
				t.Fatalf("cap=%s", got)
			}
		})
	}
}

func TestOverrunRecords_BreachStopsCheckersOnly(t *testing.T) {
	debit := ledgerRecord{Kind: "openai", ID: "first", Code: "code", Version: "1", PDF: "pdf", RecipeSHA256: "recipe"}
	breach := ledgerRecord{Kind: "input_bound_breach", ID: debit.ID}
	checker := ledgerRecord{Kind: "claude", ID: "second", Code: debit.Code, Version: debit.Version, PDF: debit.PDF}
	vision := checker
	vision.Kind = "vision"
	reader := func(string) (overrunApproval, []byte, error) {
		return overrunApproval{Attempt: debit.ID, Code: debit.Code, Version: debit.Version, PDF: debit.PDF}, nil, nil
	}
	if err := verifyOverrunRecords(reader, []ledgerRecord{debit, breach, checker}); err == nil {
		t.Fatal("checker accepted without approval")
	}
	if err := verifyOverrunRecords(reader, []ledgerRecord{debit, breach, vision}); err != nil {
		t.Fatalf("Vision stopped: %v", err)
	}
	if err := verifyOverrunRecords(reader, []ledgerRecord{debit, checker, breach, {Kind: "send", Parent: checker.ID, Operation: "checker"}}); err == nil {
		t.Fatal("checker send accepted from debit before stop")
	}
	checker.OverrunApproval = "approval"
	if err := verifyOverrunRecords(reader, []ledgerRecord{debit, breach, checker}); err != nil {
		t.Fatalf("approved checker stopped: %v", err)
	}
}
