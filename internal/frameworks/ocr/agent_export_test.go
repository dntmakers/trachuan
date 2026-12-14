package ocr

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/frameworks/registry"
)

func TestAgentExport_RefusesMissingPair(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	reg := &registry.Registry{ParserTable: parse.Default(), Frameworks: []registry.Framework{{Code: "example", Version: "1", OCR: &registry.OCR{SchemaVersion: 2}}}}
	_, _, err := exportAgentLocked(context.Background(), s.ledger, reg, "example", "1", func(registry.File) ([]byte, error) { t.Fatal("read PDF before checking pair"); return nil, nil }, nil, nil, nil, time.Now())
	if err == nil {
		t.Fatal("accepted missing pair")
	}
	if _, e := os.Stat(filepath.Join(work, "ocr", "agent")); !os.IsNotExist(e) {
		t.Fatalf("published export: %v", e)
	}
}

func TestAgentPublish_RejectsDamagedVision(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	bundle, err := readBundle(work, "vision", key)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(work, "ocr", "vision", key, "images", "1.jpg"), []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat("a", 32)
	if err = s.publishAgent(run, key, bundle, []byte("batches")); err == nil {
		t.Fatal("accepted damaged image")
	}
	if _, err = os.Stat(filepath.Join(work, "ocr", "agent", run)); !os.IsNotExist(err) {
		t.Fatalf("published damaged export: %v", err)
	}
}

func TestAgentPublish_CleansInterruptedStage(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	bundle, err := readBundle(work, "vision", key)
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(work, "ocr", "agent", ".bundle-"+strings.Repeat("b", 32))
	if err = os.MkdirAll(filepath.Join(stale, "batches", "1"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(stale, "batches", "1", "1.txt"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat("a", 32)
	batches, _, err := encodeAgentBatches(run, bundle, strings.Repeat("b", 64), agentTermsID, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(run, key, bundle, batches); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale stage remains: %v", err)
	}
}

func TestAgentPublish_ReopensLedger(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	run := strings.Repeat("a", 32)
	if err := s.publishBundle("agent", run, testAgentStageFiles(run)); err != nil {
		t.Fatal(err)
	}
	if err := s.ledger.Close(); err != nil {
		t.Fatal(err)
	}
	l, err := openLedger(filepath.Join(filepath.Dir(work), "managed"), work)
	if err != nil {
		t.Fatal(err)
	}
	_ = l.Close()
}

func TestAgentPublish_Layout(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key := strings.Repeat("e", 64)
	if err := s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	bundle, err := readBundle(work, "vision", key)
	if err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat("a", 32)
	manifest, count, err := encodeAgentBatches(run, bundle, strings.Repeat("b", 64), agentTermsID, strings.Repeat("c", 64))
	if err != nil || count != 1 {
		t.Fatalf("batch: %v", err)
	}
	if err := s.publishAgent(run, key, bundle, manifest); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(work, "ocr", "agent", run)
	handoff, readErr := os.ReadFile(filepath.Join(dir, "handoff.json"))
	if readErr != nil || !strings.Contains(string(handoff), `"operation":"vision_check"`) || !strings.Contains(string(handoff), `"batch_page_counts":[1]`) {
		t.Fatalf("invalid handoff: %s %v", handoff, readErr)
	}
	for name, want := range map[string][]byte{"instruction.txt": []byte(Instruction), "schema.json": []byte(Schema), "edition.json": []byte(`{"code":"example","version":"1"}`), "batches.json": manifest, "handoff.json": handoff, "batches/1/1.jpg": files["images/1.jpg"], "batches/1/1.txt": []byte("synthetic"), "batches/1/reply.json": {}} {
		path := filepath.Join(dir, name)
		got, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: %v", name, e)
		}
		st, e := os.Stat(path)
		if e != nil || st.Mode().Perm() != 0600 {
			t.Fatalf("mode %s: %v", name, e)
		}
	}
	for _, name := range []string{"", "batches", "batches/1"} {
		st, e := os.Stat(filepath.Join(dir, name))
		if e != nil || st.Mode().Perm() != 0700 {
			t.Fatalf("directory %s: %v", name, e)
		}
	}
	if err := s.publishAgent(run, key, bundle, manifest); err == nil {
		t.Fatal("replaced existing export")
	}
}

func TestAgentExport_RequiresPairAndOpenTerms(t *testing.T) {
	term := registry.OCRTerms{Provider: "coding-agents", Operations: []registry.OCROperation{}, AccountProfile: "coding-agents-chatgpt", Payload: "Batch JPEGs, exact Vision text, instruction, schema and edition identity.", TrainingUse: "none", Retention: "The public help pages give no Codex-specific retention period.", Exceptions: "Content reaches OpenAI through the subagent and can reach Anthropic through the orchestrating session. The operator verifies that Improve the model for everyone is off before each licensed run and submits no feedback.", TermsURLs: []string{"https://help.openai.com/en/articles/11369540-using-codex-with-your-chatgpt-plan", "https://help.openai.com/en/articles/5722486-how-your-data-is-used-to-improve-model-performance"}, ReadOn: "2026-11-30", ApprovedOn: "2026-11-30", ReviewUntil: "2027-02-28"}
	reg := &registry.Registry{OCRProviderTerms: map[string]registry.OCRTerms{"coding-agents-2026-11-30": term}}
	edition := registry.Framework{OCR: &registry.OCR{SchemaVersion: 2, Checkers: []registry.OCRChecker{{CheckerRecipe: "agent-sol/framework-ocr-check-agent-1", CheckerTerms: "coding-agents-2026-11-30"}}}}
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	if _, err := agentExportTerms(reg, edition, now); err != nil {
		t.Fatal(err)
	}
	if _, err := agentExportTerms(reg, edition, now.AddDate(0, 0, -1)); err == nil {
		t.Fatal("accepted unopened terms")
	}
	if _, err := agentExportTerms(reg, edition, time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Fatal("accepted expired terms")
	}
	edition.OCR.Checkers = nil
	if _, err := agentExportTerms(reg, edition, now); err == nil {
		t.Fatal("accepted missing pair")
	}
}

func TestAgentBatches_CanonicalAndShortFinal(t *testing.T) {
	pages := make([]bundlePage, 9)
	images := make([]fileReference, 9)
	for i := range pages {
		pages[i] = bundlePage{Page: i + 1, Text: "x"}
		images[i] = fileReference{SHA256: strings.Repeat("a", 64), Size: 1}
	}
	pages[8].Text = ""
	bundle := bundleContents{Vision: visionManifest{Code: "alpha", Version: "1", PDFSHA256: strings.Repeat("b", 64), Images: images}, Pages: pages, Manifest: []byte("manifest"), InputSHA256: strings.Repeat("c", 64)}
	data, count, err := encodeAgentBatches(strings.Repeat("d", 32), bundle, strings.Repeat("e", 64), "coding-agents-2026-11-30", strings.Repeat("f", 64))
	if err != nil || count != 2 {
		t.Fatalf("batches: %d %v", count, err)
	}
	if len(data) != 2487 || hashLine(data) != "a37cc7c71b1d82dc0139e2f13dbce6c2cdeed93fc46993c7fe4f6f82c9af33b6" {
		t.Fatalf("batch golden mismatch: %s", data)
	}
	if !strings.Contains(string(data), `"batch":2,"pages":[{"physical_page":9,"image":{"sha256":"`+strings.Repeat("a", 64)+`","size":1},"text":{"sha256":"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855","size":0}}]`) {
		t.Fatalf("final batch: %s", data)
	}
}
