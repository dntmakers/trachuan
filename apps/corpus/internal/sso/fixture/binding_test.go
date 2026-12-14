package fixture

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/sgcache"
	"danny.vn/trachuan/apps/corpus/internal/sso/ledger"
	"danny.vn/trachuan/internal/releaseverify"
)

func requireBindingFilesystem(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("private ACL verification is unavailable on this platform")
	}
}

func TestCapture_BindingUnsupportedPlatform(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("private ACL verification is supported")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = sgcache.Open(root, "fixtures", "test"); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(base, "manifest")
	database := strings.Repeat("a", 64)
	_, err = CreateCaptureBinding(root, manifest, "test", database, nil, ledger.FixtureSnapshot{Scope: "fixture:test", Database: database, ReadComplete: true})
	if !errors.Is(err, releaseverify.ErrUnsafePath) {
		t.Fatalf("expected unsupported private path refusal: %v", err)
	}
	for _, path := range []string{manifest, filepath.Join(root, "fixtures", "test", "binding.json")} {
		if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("evidence created: %v", statErr)
		}
	}
}

func TestCapture_BindingSyncRejectsReplacement(t *testing.T) {
	requireBindingFilesystem(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = sgcache.Open(root, "fixtures", "test"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "manifest")
	db := strings.Repeat("a", 64)
	b, err := CreateCaptureBinding(root, path, "test", db, nil, ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	if _, err = b.Write([]byte("line\n")); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path, path+".original"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = b.Sync(); err == nil {
		t.Fatal("replacement accepted during sync")
	}
}

func TestCapture_BindingReplacement(t *testing.T) {
	requireBindingFilesystem(t)
	for _, kind := range []string{"manifest-replaced", "binding-replaced", "binding-modified", "manifest-nonempty", "unconfirmed"} {
		t.Run(kind, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Chmod(base, 0700); err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(base, "sso-v1")
			if err = os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			if _, err = sgcache.Open(root, "fixtures", "test"); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(base, "manifest")
			db := strings.Repeat("a", 64)
			snap := ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true}
			b, err := CreateCaptureBinding(root, path, "test", db, nil, snap)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = b.Close() }()
			bindingPath := filepath.Join(root, "fixtures", "test", "binding.json")
			switch kind {
			case "manifest-replaced":
				if err = os.Rename(path, path+".original"); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path, []byte("replacement"), 0600); err != nil {
					t.Fatal(err)
				}
			case "binding-replaced":
				if err = os.Rename(bindingPath, bindingPath+".original"); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(bindingPath, []byte("replacement"), 0600); err != nil {
					t.Fatal(err)
				}
			case "binding-modified":
				if err = os.WriteFile(bindingPath, []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
			case "manifest-nonempty":
				if _, err = b.Manifest.WriteString("evidence"); err != nil {
					t.Fatal(err)
				}
			case "unconfirmed":
				snap.ReadComplete = false
			}
			if err = b.CleanupEmpty(snap); err == nil {
				t.Fatal("unsafe cleanup accepted")
			}
			if _, err = os.Stat(path); err != nil {
				t.Fatalf("manifest removed: %v", err)
			}
			if _, err = os.Stat(bindingPath); err != nil {
				t.Fatalf("binding removed: %v", err)
			}
		})
	}
}

func TestCapture_BindingResume(t *testing.T) {
	requireBindingFilesystem(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "sso-v1")
	if err = os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = sgcache.Open(root, "fixtures", "test"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "manifest")
	db := strings.Repeat("a", 64)
	first := "https://sso.agc.gov.sg/Act/ONE"
	second := "https://sso.agc.gov.sg/Act/TWO"
	snap := ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true}
	b, err := CreateCaptureBinding(root, path, "test", db, []string{first}, snap)
	if err != nil {
		t.Fatal(err)
	}
	if err = b.CleanupEmpty(ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true, Attempts: 1}); err == nil {
		t.Fatal("reserved capture removed")
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenCaptureBinding(root, path, "test", db, []string{second}); err == nil {
		t.Fatal("changed reserved extra accepted")
	}
	if _, err = OpenCaptureBinding(root, path, "test", strings.Repeat("b", 64), []string{first}); err == nil {
		t.Fatal("changed database accepted")
	}
	b, err = OpenCaptureBinding(root, path, "test", db, []string{first, second})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	if err = b.CleanupEmpty(snap); err == nil {
		t.Fatal("resume removed evidence")
	}
	if err = b.Extend([]string{first, second}, nil); err == nil {
		t.Fatal("unproven extra accepted")
	}
	if err = b.Extend([]string{first, second}, map[string]bool{second: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenCaptureBinding(root, path, "test", db, []string{first}); err == nil {
		t.Fatal("extended binding was not durable")
	}
}

func TestCapture_BindingCleanup(t *testing.T) {
	requireBindingFilesystem(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if chmodErr := os.Chmod(base, 0700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	root := filepath.Join(base, "sso-v1")
	if mkdirErr := os.Mkdir(root, 0700); mkdirErr != nil {
		t.Fatal(mkdirErr)
	}
	if _, openErr := sgcache.Open(root, "fixtures", "test"); openErr != nil {
		t.Fatal(openErr)
	}
	manifest := filepath.Join(base, "manifest.jsonl")
	db := strings.Repeat("a", 64)
	binding, err := CreateCaptureBinding(root, manifest, "test", db, nil, ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = binding.Close() }()
	if _, err := os.Stat(filepath.Join(root, "fixtures", "test", "binding.json")); err != nil {
		t.Fatal(err)
	}
	if err := binding.CleanupEmpty(ledger.FixtureSnapshot{Scope: "fixture:test", Database: db, ReadComplete: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(manifest); !os.IsNotExist(err) {
		t.Fatalf("manifest remains: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "fixtures", "test", "binding.json")); !os.IsNotExist(err) {
		t.Fatalf("binding remains: %v", err)
	}
}
