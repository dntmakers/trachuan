package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func fetchVerifyFixture(t *testing.T) (string, string, map[string]string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"detail.json": "metadata", "files/body": "attachment"} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	data, err := manifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, manifestName), data, 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := parseManifest(data)
	if err != nil {
		t.Fatal(err)
	}
	return dir, fmt.Sprintf("%x", sha256.Sum256(data)), entries
}

func TestVerifyFetchBounded_VerifiesMembers(t *testing.T) {
	dir, hash, expected := fetchVerifyFixture(t)
	members, err := VerifyFetchBounded(context.Background(), dir, hash, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(members) != len(expected) {
		t.Fatalf("members=%v", members)
	}
	for name, digest := range expected {
		if members[name] != digest {
			t.Fatalf("member %s mismatch", name)
		}
	}
}

func TestVerifyFetchBounded_ManifestBindingAndLimit(t *testing.T) {
	dir, hash, _ := fetchVerifyFixture(t)
	path := filepath.Join(dir, manifestName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyFetchBounded(context.Background(), dir, hash, int64(len(data))); err != nil {
		t.Fatalf("inclusive limit: %v", err)
	}
	if _, err = VerifyFetchBounded(context.Background(), dir, hash, int64(len(data)-1)); err == nil {
		t.Fatal("accepted oversized manifest")
	}
	if _, err = VerifyFetchBounded(context.Background(), dir, hash, -1); err != nil {
		t.Fatalf("extent mode: %v", err)
	}
	if err = os.WriteFile(path, []byte("malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyFetchBounded(context.Background(), dir, hash, 1<<20); !errors.Is(err, ErrManifestHashMismatch) {
		t.Fatalf("want hash error before parse, got %v", err)
	}
}

func TestVerifyFetchBounded_RejectsManifestPaths(t *testing.T) {
	for _, name := range []string{"../outside", "files/../detail.json", "files//body", "MANIFEST.sha256", "files/./body"} {
		t.Run(name, func(t *testing.T) {
			dir, _, _ := fetchVerifyFixture(t)
			data := []byte(fmt.Sprintf("%064d  %s\n", 0, name))
			if err := os.WriteFile(filepath.Join(dir, manifestName), data, 0600); err != nil {
				t.Fatal(err)
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(data))
			if _, err := VerifyFetchBounded(context.Background(), dir, hash, 1<<20); err == nil {
				t.Fatal("accepted invalid member path")
			}
		})
	}
}

func TestVerifyFetchBounded_EmptyProducerFilesDirectory(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"vbpl-empty", map[string]string{"detail.json": `{"data":{"id":"1"}}`, "tree.json": `{}`, "diagram.json": `{}`, "files.json": `[]`, "report.json": `{"missing":[],"too_large":[]}`}},
		{"vbpl-failed", map[string]string{"detail.json": `{"data":{"id":"1"}}`, "tree.json": `{}`, "diagram.json": `{}`, "files.json": `[]`, "report.json": `{"missing":["file.pdf"],"too_large":[]}`}},
		{"chinhphu-empty", map[string]string{"document.json": `{"version":2,"document":{}}`, "metadata.json": `{"version":1,"occurrences":[],"attachments":[]}`, "files.json": `{"version":2,"files":[]}`, "report.json": `{"version":1,"missing":[],"too_large":[]}`, "detail.html": "synthetic"}},
		{"chinhphu-failed", map[string]string{"document.json": `{"version":2,"document":{}}`, "metadata.json": `{"version":1,"occurrences":[],"attachments":[]}`, "files.json": `{"version":2,"files":[]}`, "report.json": `{"version":1,"missing":[{"name":"file.pdf","url":"https://example.invalid/file"}],"too_large":[]}`, "detail.html": "synthetic"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Mkdir(filepath.Join(dir, "files"), 0700); err != nil {
				t.Fatal(err)
			}
			for name, data := range tc.files {
				if err = os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			data, err := manifest(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, manifestName), data, 0600); err != nil {
				t.Fatal(err)
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(data))
			if _, err = VerifyFetchBounded(context.Background(), dir, hash, 1<<20); err != nil {
				t.Fatalf("empty files directory: %v", err)
			}
			if err = os.WriteFile(filepath.Join(dir, "files", "unlisted"), []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = VerifyFetchBounded(context.Background(), dir, hash, 1<<20); err == nil {
				t.Fatal("accepted unlisted file")
			}
			if err = os.Remove(filepath.Join(dir, "files", "unlisted")); err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink("../detail.json", filepath.Join(dir, "files", "link")); err != nil {
				t.Fatal(err)
			}
			if _, err = VerifyFetchBounded(context.Background(), dir, hash, 1<<20); err == nil {
				t.Fatal("accepted unlisted symlink")
			}
			if err = os.Remove(filepath.Join(dir, "files", "link")); err != nil {
				t.Fatal(err)
			}
			if err = os.Mkdir(filepath.Join(dir, "files", "unexpected"), 0700); err != nil {
				t.Fatal(err)
			}
			if _, err = VerifyFetchBounded(context.Background(), dir, hash, 1<<20); err == nil {
				t.Fatal("accepted unlisted directory")
			}
			if err = os.Remove(filepath.Join(dir, "files", "unexpected")); err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(filepath.Join(dir, "files")); err != nil {
				t.Fatal(err)
			}
			if err = os.Symlink(".", filepath.Join(dir, "files")); err != nil {
				t.Fatal(err)
			}
			if _, err = VerifyFetchBounded(context.Background(), dir, hash, 1<<20); err == nil {
				t.Fatal("accepted files directory symlink")
			}
		})
	}
}

func TestVerifyFetchBounded_RejectsChanges(t *testing.T) {
	for _, mode := range []string{"manifest hash", "manifest limit", "tamper", "missing", "extra", "extra directory", "symlink", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			dir, hash, _ := fetchVerifyFixture(t)
			ctx := context.Background()
			limit := int64(1 << 20)
			switch mode {
			case "manifest hash":
				hash = fmt.Sprintf("%064d", 0)
			case "manifest limit":
				limit = 1
			case "tamper":
				if err := os.WriteFile(filepath.Join(dir, "detail.json"), []byte("modified"), 0600); err != nil {
					t.Fatal(err)
				}
			case "missing":
				if err := os.Remove(filepath.Join(dir, "detail.json")); err != nil {
					t.Fatal(err)
				}
			case "extra":
				if err := os.WriteFile(filepath.Join(dir, "extra"), []byte("x"), 0600); err != nil {
					t.Fatal(err)
				}
			case "extra directory":
				if err := os.Mkdir(filepath.Join(dir, "extra"), 0700); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Remove(filepath.Join(dir, "detail.json")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("files/body", filepath.Join(dir, "detail.json")); err != nil {
					t.Fatal(err)
				}
			case "cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			if _, err := VerifyFetchBounded(ctx, dir, hash, limit); err == nil {
				t.Fatal("accepted invalid artifact")
			}
		})
	}
}
