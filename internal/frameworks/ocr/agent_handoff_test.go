package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentHandoff_RejectsUnsafeFiles(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	dir := filepath.Join(work, "ocr", "handoff-results")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, strings.Repeat("a", 32)+".json")
	if err := os.WriteFile(name, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := inspectHandoffDirectory(dir); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, ".ocr-state-"+strings.Repeat("b", 32))
	if err := os.WriteFile(temp, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := inspectHandoffDirectory(dir); err != nil {
		t.Fatalf("interrupted handoff: %v", err)
	}
	h := agentHandoff{RunID: strings.Repeat("c", 32)}
	if err := prepareAgentHandoff(s.ledger, h); err != nil {
		t.Fatalf("clean interrupted handoff: %v", err)
	}
	if _, err := os.Stat(temp); !os.IsNotExist(err) {
		t.Fatalf("temporary handoff remains: %v", err)
	}
	link := filepath.Join(work, "other")
	if err := os.Link(name, link); err != nil {
		t.Fatal(err)
	}
	if err := inspectHandoffDirectory(dir); err == nil {
		t.Fatal("accepted linked handoff")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(name, 0644); err != nil {
		t.Fatal(err)
	}
	if err := inspectHandoffDirectory(dir); err == nil {
		t.Fatal("accepted public handoff")
	}
}

func TestAgentHandoff_CollectsAllInvalidReplies(t *testing.T) {
	pages := []Page{{Text: "one"}, {Text: "two"}}
	batches := []agentBatch{{Batch: 1, Pages: []agentBatchPage{{PhysicalPage: 1}}}, {Batch: 2, Pages: []agentBatchPage{{PhysicalPage: 2}}}}
	_, err := mergeAgentReplies(batches, [][]byte{[]byte(`{}`), []byte(`{}`)}, pages)
	failed := agentFailedBatches(err)
	if len(failed) != 2 || failed[0] != 1 || failed[1] != 2 {
		t.Fatalf("failed batches %v: %v", failed, err)
	}
}

func TestAgentHandoff_OutcomeCheckWithoutResultsDirectory(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	if _, err := os.Lstat(filepath.Join(work, "ocr", "handoff-results")); !os.IsNotExist(err) {
		t.Fatalf("fixture already has a results directory: %v", err)
	}
	if err := rejectAgentHandoffOutcome(s.ledger, agentHandoff{RunID: strings.Repeat("c", 32)}); err != nil {
		t.Fatalf("first import on a fresh work root: %v", err)
	}
}
