package ocr

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCredentials_RequireBoundedRegularFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "credentials.json")
	if err := os.WriteFile(file, []byte(`{"type":"service_account"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCredentials(file); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, dir} {
		if _, err := readCredentials(path); err == nil {
			t.Fatal("accepted nonregular credentials")
		}
	}
	if err := os.WriteFile(file, bytes.Repeat([]byte{'x'}, 1_048_577), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCredentials(file); err == nil {
		t.Fatal("accepted oversized credentials")
	}
}
