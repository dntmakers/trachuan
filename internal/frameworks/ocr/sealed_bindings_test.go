package ocr

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func testSealedBindings(t *testing.T, root string) map[string]string {
	t.Helper()
	bound := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		bound[filepath.ToSlash(rel)] = hashLine(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bound
}

func testSealedReaderPtr(t *testing.T, root string) *sealedFileReader {
	t.Helper()
	reader := testSealedReader(t, root)
	return &reader
}

func testSealedReader(t *testing.T, root string) sealedFileReader {
	t.Helper()
	return sealedFileReader{root: root, bound: testSealedBindings(t, root)}
}
