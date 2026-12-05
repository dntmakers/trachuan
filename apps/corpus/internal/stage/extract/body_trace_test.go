package extract

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage/fetch"
)

func TestBodyTrace_MismatchRead(t *testing.T) {
	dir := headingBundle(t, `{"success":true,"data":[]}`, false)
	data := []byte("<p>short</p>")
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files", hash), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "files.json"), []byte(fmt.Sprintf(`[{"name":"1_content.html","sha256":"%s","size":%d}]`, hash, len(data))), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "detail.json"), []byte(`{"data":{"id":"1","docNum":"1","title":"Test"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := frozenMismatch(dir, "vn:vbpl:1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.bodyTrace.metadata, []string{"detail.json"}) || !reflect.DeepEqual(got.bodyTrace.metadataFields, map[string]any{"IsConsolidated": false, "Number": "1"}) || len(got.bodyTrace.transcriptions) != 1 || !strings.EqualFold(got.bodyTrace.transcriptions[0].SHA256, hash) || len(got.bodyTrace.textRead) != 1 {
		t.Fatalf("trace = %+v", got.bodyTrace)
	}
	selected, _, err := choose(context.Background(), dir, "vn:vbpl:1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(selected.bodyTrace.metadataFields, got.bodyTrace.metadataFields) || len(selected.bodyTrace.transcriptions) != 1 || len(selected.bodyTrace.textRead) != 1 || !selected.bodyTrace.tree {
		t.Fatalf("selection trace = %+v", selected.bodyTrace)
	}
}

func TestBodyTrace_MergeRepeatedReads(t *testing.T) {
	file := fetch.DocumentFile{Name: "1_content.html", SHA256: "a", Size: 1}
	trace := bodyTrace{metadata: []string{"detail.json"}, transcriptions: []fetch.DocumentFile{file}}
	trace.merge(trace)
	if len(trace.metadata) != 1 || len(trace.transcriptions) != 1 {
		t.Fatalf("trace = %+v", trace)
	}
}

func TestBodyTrace_OversizeTranscription(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	if err := os.WriteFile(filepath.Join(dir, "files", hash), []byte("small"), 0600); err != nil {
		t.Fatal(err)
	}
	file := fetch.DocumentFile{Name: "1_content.html", SHA256: hash, Size: 50_000_001}
	got, err := selectFiles(dir, "1", []fetch.DocumentFile{file}, absentOCR{})
	if err != nil || !got.tooLarge || len(got.bodyTrace.transcriptions) != 1 || len(got.bodyTrace.textRead) != 0 {
		t.Fatalf("selection=%+v err=%v", got, err)
	}
}

func TestBodyTrace_OCRBranches(t *testing.T) {
	files := []fetch.DocumentFile{{Name: "a.pdf", SHA256: strings.Repeat("a", 64)}, {Name: "b.pdf", SHA256: strings.Repeat("d", 64)}, {Name: "appendix.docx", SHA256: strings.Repeat("e", 64)}}
	for _, checked := range []bool{false, true} {
		source := ocrFixture(t, checked, 0)
		got, err := selectOCRFiles(context.Background(), t.TempDir(), "1", files, source, []string{"vision-ocr/builtin-latest"}, "checker")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.bodyTrace.pdfs, files[:2]) || len(got.bodyTrace.unsupported) != 0 {
			t.Fatalf("checked=%v trace=%+v", checked, got.bodyTrace)
		}
	}
	unsupported := fetch.DocumentFile{Name: "archive.zip"}
	got, err := selectFiles(t.TempDir(), "1", []fetch.DocumentFile{unsupported, files[2]}, absentOCR{})
	if err != nil || !reflect.DeepEqual(got.bodyTrace.unsupported, []fetch.DocumentFile{unsupported}) {
		t.Fatalf("trace=%+v err=%v", got.bodyTrace, err)
	}
}

func TestBodyTrace_UnselectedTranscriptionAndCandidates(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	data := []byte("<p>short</p>")
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	if err := os.WriteFile(filepath.Join(dir, "files", hash), data, 0600); err != nil {
		t.Fatal(err)
	}
	transcription := fetch.DocumentFile{Name: "1_content.html", SHA256: hash, Size: int64(len(data))}
	pdfs := []fetch.DocumentFile{{Name: "a.pdf", SHA256: "a"}, {Name: "b.pdf", SHA256: "b"}}
	files := append([]fetch.DocumentFile{transcription}, pdfs...)
	got, err := selectOCRFilesMode(context.Background(), dir, "1", files, nil, nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.bodyTrace.transcriptions, []fetch.DocumentFile{transcription}) || !reflect.DeepEqual(got.bodyTrace.pdfs, pdfs) {
		t.Fatalf("trace = %+v", got.bodyTrace)
	}
}
