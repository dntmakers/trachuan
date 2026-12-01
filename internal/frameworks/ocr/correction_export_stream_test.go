package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportStream_RejectsStageTampering(t *testing.T) {
	s, work, _, files := testBundleStore(t)
	key, run := strings.Repeat("e", 64), strings.Repeat("a", 32)
	if err := s.publishBundle("vision", key, files); err != nil {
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
	stageFiles := testAgentStageFiles(run)
	stageFiles["batches.json"] = batches
	stageFiles["batches/1/1.jpg"], stageFiles["batches/1/1.txt"] = nil, nil
	image := vision.Vision.Images[0]
	text := fileReference{SHA256: hashLine([]byte(vision.Pages[0].Text)), Size: int64(len(vision.Pages[0].Text))}
	export := &exportStage{imagePath: filepath.Join(work, "ocr", "vision", key, "images"), pages: []exportPage{{1, 1, 1, image, text, vision.Pages[0].Text}}, references: map[string]fileReference{"batches/1/1.jpg": image, "batches/1/1.txt": text}}
	parent, err := s.bundleParent("agent", run)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	err = s.publishBundleInParentExport(parent, "agent", run, stageFiles, func(path string, _ *os.File) error {
		called = true
		return os.WriteFile(filepath.Join(path, "batches", "1", "1.txt"), []byte("changed"), 0600)
	}, export)
	if !called {
		t.Fatalf("did not reach staged data: %v", err)
	}
	if err == nil {
		t.Fatal("accepted changed staged text")
	}
	if _, err = os.Stat(filepath.Join(parent, run)); !os.IsNotExist(err) {
		t.Fatalf("published changed stage: %v", err)
	}
}
