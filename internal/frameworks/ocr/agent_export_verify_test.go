package ocr

import (
	"os"
	"path/filepath"
	"strconv"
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

func TestAgentExportVerify_MissingBatchIsAttributed(t *testing.T) {
	s, work, manifest, files := testBundleStore(t)
	pages := make([]bundlePage, 9)
	manifest.Images = make([]fileReference, 9)
	image := files["images/1.jpg"]
	for i := range pages {
		manifest.Images[i] = fileReference{SHA256: hashLine(image), Size: int64(len(image))}
		pages[i] = bundlePage{Page: i + 1, Text: "synthetic", ImageSHA256: hashLine(image)}
		files["images/"+strconv.Itoa(i+1)+".jpg"] = image
	}
	pageBytes, _, err := encodeBundlePages(pages)
	if err != nil {
		t.Fatal(err)
	}
	files["pages.jsonl"] = pageBytes
	manifest.Pages = fileReference{SHA256: hashLine(pageBytes), Size: int64(len(pageBytes))}
	files["manifest.json"], _, err = encodeVisionManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	key, run := strings.Repeat("e", 64), strings.Repeat("a", 32)
	if err = s.publishBundle("vision", key, files); err != nil {
		t.Fatal(err)
	}
	vision, err := readBundle(work, "vision", key)
	if err != nil {
		t.Fatal(err)
	}
	batches, _, err := encodeAgentBatches(run, vision, strings.Repeat("b", 64), agentTermsID, strings.Repeat("c", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishAgent(run, key, vision, batches); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(work, "ocr", "agent", run)
	if err = os.WriteFile(filepath.Join(root, "receipts.jsonl"), []byte("receipt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "batches", "1", "reply.json"), []byte("reply"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(filepath.Join(root, "batches", "2")); err != nil {
		t.Fatal(err)
	}
	_, _, err = readAgentExport(root, batches, vision)
	failed := agentFailedBatches(err)
	if len(failed) != 1 || failed[0] != 2 {
		t.Fatalf("missing batch: %v, %v", failed, err)
	}
}
