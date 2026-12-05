package artifact

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamVerifiedMember_RejectsMismatchAfterConsumedHeader(t *testing.T) {
	dir := t.TempDir()
	original := []byte("header\noriginal\n")
	manifest := fmt.Sprintf("%x  member\n", sha256.Sum256(original))
	if err := os.WriteFile(filepath.Join(dir, manifestName), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "member"), []byte("header\nchanged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(manifest)))
	_, _, err := StreamVerifiedMember(dir, "member", hash, func(r io.Reader) error {
		buf := make([]byte, len("header\n"))
		_, err := io.ReadFull(r, buf)
		return err
	})
	if err == nil {
		t.Fatal("accepted changed content after header")
	}
}

func TestReadVerifiedMember(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		listed, disk                  bool
		kind                          string
		badManifest, badFile, wantErr bool
	}{
		{name: "listed", listed: true, disk: true}, {name: "missing"}, {name: "unlisted on disk", disk: true, wantErr: true},
		{name: "manifest hash", listed: true, disk: true, badManifest: true, wantErr: true}, {name: "file hash", listed: true, disk: true, badFile: true, wantErr: true},
		{name: "symlink", listed: true, kind: "symlink", wantErr: true}, {name: "directory", listed: true, kind: "directory", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			body := []byte("content")
			manifest := ""
			if tc.listed {
				manifest = fmt.Sprintf("%x  member\n", sha256.Sum256(body))
			}
			if err := os.WriteFile(filepath.Join(dir, manifestName), []byte(manifest), 0600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "member")
			switch tc.kind {
			case "symlink":
				if err := os.Symlink(manifestName, path); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			default:
				if tc.disk {
					if tc.badFile {
						body = []byte("changed")
					}
					if err := os.WriteFile(path, body, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			hash := fmt.Sprintf("%x", sha256.Sum256([]byte(manifest)))
			if tc.badManifest {
				hash = "bad"
			}
			listed, digest, data, err := ReadVerifiedMember(dir, "member", hash, 100)
			if (err != nil) != tc.wantErr {
				t.Fatalf("error = %v", err)
			}
			if err == nil && (listed != tc.listed || (listed && (digest != fmt.Sprintf("%x", sha256.Sum256(body)) || string(data) != string(body)))) {
				t.Fatalf("got %v %q %q", listed, digest, data)
			}
		})
	}
}
