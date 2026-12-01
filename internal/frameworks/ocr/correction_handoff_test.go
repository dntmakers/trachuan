package ocr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCorrectionRequest_CanonicalAndPrivate(t *testing.T) {
	s, work, _, _ := testBundleStore(t)
	_ = s
	dir := filepath.Join(work, "ocr", "handoff")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	path := filepath.Join(dir, id+".json")
	data := []byte(`{"schema_version":1,"code":"example","version":"1","operation":"correction","input_manifest_sha256":"` + strings.Repeat("b", 64) + `"}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCorrectionRequest(work, id, "example", "1"); err != nil {
		t.Fatal(err)
	}
	for name, invalid := range map[string][]byte{
		"operation":    []byte(strings.Replace(string(data), `"correction"`, `"corrected_check"`, 1)),
		"identity":     []byte(strings.Replace(string(data), `"example"`, `"other"`, 1)),
		"noncanonical": append(append([]byte{}, data...), '\n'),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, invalid, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readCorrectionRequest(work, id, "example", "1"); err == nil {
				t.Fatal("accepted invalid request")
			}
		})
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, strings.Repeat("c", 32)+".json")
	if err := os.Link(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readCorrectionRequest(work, id, "example", "1"); err == nil {
		t.Fatal("accepted linked request")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readCorrectionRequest(work, id, "example", "1"); err == nil {
		t.Fatal("accepted public request")
	}
}
