package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentExportVerify_RejectsTamperedMember(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key, run := strings.Repeat("e", 64), strings.Repeat("a", 32)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	bundle, err := readBundle(work, "vision", key)
	if err != nil {
		t.Fatal(err)
	}
	batches, _, err := encodeAgentBatches(run, bundle, strings.Repeat("b", 64), agentTermsID, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(run, key, bundle, batches); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(work, "ocr", "agent", run)
	if err = os.WriteFile(filepath.Join(root, "receipts.jsonl"), []byte("receipt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "batches", "1", "reply.json"), []byte("reply"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = readAgentExport(root, batches, bundle); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "batches", "1", "1.txt"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = readAgentExport(root, batches, bundle); err == nil {
		t.Fatal("accepted damaged export")
	}
}
