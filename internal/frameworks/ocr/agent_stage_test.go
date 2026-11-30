package ocr

import (
	"encoding/json"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAgentStage_RejectsChangedFileBeforePublish(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	run := strings.Repeat("a", 32)
	files := testAgentStageFiles(run)
	err := s.publishBundleWithStage("agent", run, files, func(path string, _ *os.File) error {
		return os.WriteFile(filepath.Join(path, "instruction.txt"), []byte("changed"), 0600)
	})
	if err == nil {
		t.Fatal("accepted changed stage file")
	}
	if _, err = os.Lstat(filepath.Join(work, "ocr", "agent", run)); !os.IsNotExist(err) {
		t.Fatalf("published changed stage: %v", err)
	}
}

func TestAgentStage_RejectsReplacedDirectory(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	run := strings.Repeat("c", 32)
	files := testAgentStageFiles(run)
	err := s.publishBundleWithStage("agent", run, files, func(path string, _ *os.File) error {
		dir := filepath.Join(path, "batches", "1")
		if e := os.Rename(dir, filepath.Join(path, "batches", "2")); e != nil {
			return e
		}
		return os.Mkdir(dir, 0700)
	})
	if err == nil {
		t.Fatal("accepted replaced directory")
	}
	if _, err = os.Lstat(filepath.Join(work, "ocr", "agent", run)); !os.IsNotExist(err) {
		t.Fatalf("published replaced stage: %v", err)
	}
}

func TestAgentPublish_CleansStageWithDifferentBatchCount(t *testing.T) {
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
	if err = os.MkdirAll(filepath.Join(stale, "batches", "2"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(stale, "batches", "2", "8.jpg"), []byte("old"), 0600); err != nil {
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
	if _, err = os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale stage remains: %v", err)
	}
}

func TestAgentStage_RejectsIncompleteExport(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	run := strings.Repeat("d", 32)
	if err := s.publishBundle("agent", run, map[string][]byte{"instruction.txt": []byte("x")}); err == nil {
		t.Fatal("accepted incomplete export")
	}
	if _, err := os.Lstat(filepath.Join(work, "ocr", "agent", run)); !os.IsNotExist(err) {
		t.Fatalf("published incomplete export: %v", err)
	}
}

func testAgentStageFiles(run string) map[string][]byte {
	return map[string][]byte{"instruction.txt": []byte("original"), "schema.json": {}, "edition.json": {}, "batches.json": []byte(`{"run_id":"` + run + `","batches":[{"batch":1,"pages":[{}]}]}`), "batches/1/1.txt": []byte("original"), "batches/1/1.jpg": {}, "batches/1/reply.json": {}}
}

func TestAgentStage_500PagesLimitedDescriptors(t *testing.T) {
	if os.Getenv("OCR_STAGE_LIMIT_TEST") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestAgentStage_500PagesLimitedDescriptors$")
		cmd.Env = append(os.Environ(), "OCR_STAGE_LIMIT_TEST=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("limited export: %v\n%s", err, out)
		}
		return
	}
	if err := unix.Setrlimit(unix.RLIMIT_NOFILE, &unix.Rlimit{Cur: 256, Max: 256}); err != nil {
		t.Fatal(err)
	}
	s, _, _, _ := testBundleStore(t)
	run := strings.Repeat("e", 32)
	b := agentBatches{RunID: run}
	files := map[string][]byte{"instruction.txt": {}, "schema.json": {}, "edition.json": {}}
	for i := 0; i < 500; i++ {
		if i%8 == 0 {
			b.Batches = append(b.Batches, agentBatch{Batch: i/8 + 1})
		}
		batch := &b.Batches[len(b.Batches)-1]
		batch.Pages = append(batch.Pages, agentBatchPage{})
		prefix := "batches/" + strconv.Itoa(i/8+1) + "/"
		page := strconv.Itoa(i%8 + 1)
		files[prefix+page+".jpg"] = []byte("image")
		files[prefix+page+".txt"] = []byte("text")
		files[prefix+"reply.json"] = []byte{}
	}
	var err error
	files["batches.json"], err = json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publishBundle("agent", run, files); err != nil {
		t.Fatal(err)
	}
}
