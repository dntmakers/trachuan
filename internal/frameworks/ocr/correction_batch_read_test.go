package ocr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadCorrectionBatch_RequiresImageAllowsEmptyText(t *testing.T) {
	requireOCRFS(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	binding, findings, reply := []byte(`{}`), []byte(`[]`), []byte(`{}`)
	for name, data := range map[string][]byte{"binding.json": binding, "findings.json": findings, "reply.json": reply, "1.jpg": nil, "1.txt": nil} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	empty := fileReference{SHA256: hashLine(nil), Size: 0}
	batch := correctionBatch{Batch: 1, Pages: []agentBatchPage{{Image: empty, Text: empty}}}
	if _, err := readCorrectionBatch(dir, batch, binding, findings); err == nil {
		t.Fatal("accepted empty image")
	}
	image := []byte("synthetic image")
	if err := os.WriteFile(filepath.Join(dir, "1.jpg"), image, 0600); err != nil {
		t.Fatal(err)
	}
	batch.Pages[0].Image = fileReference{SHA256: hashLine(image), Size: int64(len(image))}
	if _, err := readCorrectionBatch(dir, batch, binding, findings); err != nil {
		t.Fatalf("rejected empty text: %v", err)
	}
}
