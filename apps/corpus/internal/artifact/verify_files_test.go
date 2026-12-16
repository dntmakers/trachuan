package artifact

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyFilesCapturedBounded_ChecksManifestBeforeMembers(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, manifestName), []byte("not a manifest"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err := VerifyFilesCapturedBounded(dir, "report.json", strings.Repeat("0", 64), 256<<20, "report.json")
	if !errors.Is(err, ErrManifestHashMismatch) {
		t.Fatalf("manifest was not authenticated first: %v", err)
	}
	forged := strings.Repeat("1", 64) + "  report.json\n"
	if err = os.WriteFile(filepath.Join(dir, manifestName), []byte(forged), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, _, err = VerifyFilesCapturedBounded(dir, "report.json", strings.Repeat("0", 64), 256<<20, "report.json")
	if !errors.Is(err, ErrManifestHashMismatch) {
		t.Fatalf("missing member reached before manifest authentication: %v", err)
	}
}

func TestVerifyFilesCapturedBounded(t *testing.T) {
	s := Store{Root: t.TempDir()}
	art, err := s.PublishContent(context.Background(), "fetch", hash("recipe"), func(dir string) error {
		if e := os.WriteFile(filepath.Join(dir, "selected"), []byte("content"), 0600); e != nil {
			return e
		}
		return os.WriteFile(filepath.Join(dir, "other"), []byte("old"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := s.Abs(art.Path)
	if err = os.WriteFile(filepath.Join(dir, "other"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	sum, members, data, err := VerifyFilesCapturedBounded(dir, "selected", art.SHA256, 7, "selected")
	if err != nil || sum != art.SHA256 || string(data) != "content" || members["selected"] == "" {
		t.Fatalf("selected capture failed: %v", err)
	}
	if _, _, _, err = VerifyFilesCapturedBounded(dir, "selected", art.SHA256, 6, "selected"); err == nil {
		t.Fatal("accepted oversized selected member")
	}
}

func TestVerifyFiles_SelectedFiles(t *testing.T) {
	s := Store{Root: t.TempDir()}
	art, err := s.PublishContent(context.Background(), "fetch", hash("recipe"), func(dir string) error {
		for _, f := range []string{"detail.json", "diagram.json", "attachment"} {
			if e := os.WriteFile(filepath.Join(dir, f), []byte(f), 0600); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := s.Abs(art.Path)
	if err = os.WriteFile(filepath.Join(dir, "attachment"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := VerifyFiles(dir, "detail.json", "diagram.json")
	if err != nil || got != art.SHA256 {
		t.Fatalf("hash=%q error=%v", got, err)
	}
	if _, err = VerifyFiles(dir, "missing"); err == nil {
		t.Fatal("accepted missing manifest entry")
	}
	if err = os.WriteFile(filepath.Join(dir, "detail.json"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyFiles(dir, "detail.json"); err == nil {
		t.Fatal("accepted modified file")
	}
}
func TestVerifyFiles_RejectsSymlinksAndUnsafeNames(t *testing.T) {
	s := Store{Root: t.TempDir()}
	art := publish(t, s)
	dir := s.Abs(art.Path)
	for _, name := range []string{"../data", "/data", "data\nfoo"} {
		if _, err := VerifyFiles(dir, name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	if err := os.Remove(filepath.Join(dir, "data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "MANIFEST.sha256"), filepath.Join(dir, "data")); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyFiles(dir, "data"); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestVerifyFiles_RejectsNonRegularManifest(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("missing", filepath.Join(dir, "MANIFEST.sha256")); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyFiles(dir, "detail.json"); err == nil {
		t.Fatal("accepted symlink manifest")
	}
}

func TestVerifyFiles_RejectsSymlinkArtifactDir(t *testing.T) {
	s := Store{Root: t.TempDir()}
	art := publish(t, s)
	link := filepath.Join(t.TempDir(), "artifact")
	if err := os.Symlink(s.Abs(art.Path), link); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyFiles(link, "data"); err == nil {
		t.Fatal("accepted symlink artifact directory")
	}
}
