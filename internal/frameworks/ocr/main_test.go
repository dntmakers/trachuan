package ocr

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	syncFile = func(*os.File) error { return nil }
	syncDirectory = func(*os.File) error { return nil }
	code := m.Run()
	if err := processBinary.remove(); err != nil && code == 0 {
		code = 1
	}
	os.Exit(code)
}

func usePlatformSync(t *testing.T) {
	t.Helper()
	fileSync, dirSync := syncFile, syncDirectory
	t.Cleanup(func() { syncFile, syncDirectory = fileSync, dirSync })
	syncFile, syncDirectory = syncFilePlatform, syncDirectoryPlatform
}

func TestPlatformSync_FlushesReadOnlyFileAndDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state")
	if err := os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{path, dir} {
		file, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		sync := syncFilePlatform
		if name == dir {
			sync = syncDirectoryPlatform
		}
		err = sync(file)
		_ = file.Close()
		if err != nil {
			t.Fatalf("sync %s: %v", name, err)
		}
	}
}
