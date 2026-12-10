package batchapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

func testPrivateDirectory(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode().Perm() != 0700 || int(st.Uid) != os.Geteuid() {
		return errors.New("test private directory check failed")
	}
	return nil
}

func testRetention() retentionChecks {
	return retentionChecks{
		open: func(home string, suffix []string, create bool) (*os.File, error) {
			path := filepath.Join(append([]string{home}, suffix...)...)
			if create {
				if err := os.MkdirAll(path, 0700); err != nil {
					return nil, err
				}
			}
			if info, err := os.Lstat(path); err != nil || !info.IsDir() {
				return nil, errors.New("test retained directory unavailable")
			}
			f, err := os.Open(path)
			if err != nil {
				return nil, err
			}
			if err = testPrivateDirectory(f); err != nil {
				_ = f.Close()
				return nil, err
			}
			return f, nil
		},
		checkDirectory: testPrivateDirectory,
		checkFile:      testPrivateFile,
	}
}

func testStore(home string) retainedStore { return retainedStore{home: home, checks: testRetention()} }

func fixtureAuthorization(t *testing.T) (AuthorizationFiles, *releaseverify.WorkshopAuthorization) {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "..", "internal", "releaseverify", "testdata", "image", "sigstore")
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	files := AuthorizationFiles{Manifest: read("manifest.json"), Bundle: read("valid.json"), HostBundle: read("host-bundle.tar.gz")}
	return files, authorizationFor(files, buildCommit, "v0.1.1", 120, 101)
}

func authorizationFor(files AuthorizationFiles, commit, release string, sequence, baseline int64) *releaseverify.WorkshopAuthorization {
	sum := sha256.Sum256(files.Manifest)
	return &releaseverify.WorkshopAuthorization{ManifestSHA256: hex.EncodeToString(sum[:]), Commit: commit, Release: release, Sequence: sequence, Baseline: baseline, ManifestBytes: files.Manifest, BundleBytes: files.Bundle, HostBundle: files.HostBundle}
}

func writeAuthorization(t *testing.T, dir string, files AuthorizationFiles) {
	t.Helper()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"manifest.json": files.Manifest, "manifest.sigstore.json": files.Bundle, "host-bundle.tar.gz": files.HostBundle} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func testHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func resolvedTempDir(t *testing.T) string { return testHome(t) }

func retainedDirectory(home string) string {
	return filepath.Join(home, "Library", "Application Support", "trachuan", "workshop-contracts", "batch_response_v2")
}

func TestReadAuthorizationDirectory_ReadsExactlyTheThreeFiles(t *testing.T) {
	files, _ := fixtureAuthorization(t)
	valid := filepath.Join(resolvedTempDir(t), "authorization")
	writeAuthorization(t, valid, files)
	got, err := ReadAuthorizationDirectory(valid)
	if runtime.GOOS != "darwin" {
		if contractCode(err) != releaseverify.AuthorizationUnverified {
			t.Fatalf("the ancestor check needs ACL inspection, which only macOS has: %v", err)
		}
		return
	}
	if err != nil || !bytes.Equal(got.Manifest, files.Manifest) || !bytes.Equal(got.Bundle, files.Bundle) || !bytes.Equal(got.HostBundle, files.HostBundle) {
		t.Fatalf("read %v", err)
	}
	for name, change := range map[string]func(*testing.T, string) string{
		"missing manifest": func(t *testing.T, dir string) string {
			requireNil(t, os.Remove(filepath.Join(dir, "manifest.json")))
			return dir
		},
		"extra entry": func(t *testing.T, dir string) string {
			requireNil(t, os.WriteFile(filepath.Join(dir, "notes"), nil, 0600))
			return dir
		},
		"extra directory": func(t *testing.T, dir string) string {
			requireNil(t, os.Mkdir(filepath.Join(dir, "extra"), 0700))
			return dir
		},
		"empty bundle": func(t *testing.T, dir string) string {
			requireNil(t, os.WriteFile(filepath.Join(dir, "manifest.sigstore.json"), nil, 0600))
			return dir
		},
		"symlinked bundle": func(t *testing.T, dir string) string {
			target := filepath.Join(t.TempDir(), "bundle")
			requireNil(t, os.WriteFile(target, files.Bundle, 0600))
			requireNil(t, os.Remove(filepath.Join(dir, "manifest.sigstore.json")))
			requireNil(t, os.Symlink(target, filepath.Join(dir, "manifest.sigstore.json")))
			return dir
		},
		"directory host bundle": func(t *testing.T, dir string) string {
			requireNil(t, os.Remove(filepath.Join(dir, "host-bundle.tar.gz")))
			requireNil(t, os.Mkdir(filepath.Join(dir, "host-bundle.tar.gz"), 0700))
			return dir
		},
		"oversized manifest": func(t *testing.T, dir string) string {
			requireNil(t, os.Truncate(filepath.Join(dir, "manifest.json"), 1<<20+1))
			return dir
		},
		"oversized host bundle": func(t *testing.T, dir string) string {
			requireNil(t, os.Truncate(filepath.Join(dir, "host-bundle.tar.gz"), 16<<20+1))
			return dir
		},
		"symlinked directory": func(t *testing.T, dir string) string {
			link := filepath.Join(filepath.Dir(dir), "link")
			requireNil(t, os.Symlink(dir, link))
			return link
		},
		"symlinked ancestor": func(t *testing.T, dir string) string {
			link := filepath.Join(resolvedTempDir(t), "ancestor")
			requireNil(t, os.Symlink(filepath.Dir(dir), link))
			return filepath.Join(link, filepath.Base(dir))
		},
		"relative path": func(t *testing.T, dir string) string {
			wd, wdErr := os.Getwd()
			requireNil(t, wdErr)
			rel, relErr := filepath.Rel(wd, dir)
			requireNil(t, relErr)
			return rel
		},
		"unclean path": func(t *testing.T, dir string) string { return dir + "/." },
		"world-writable parent": func(t *testing.T, dir string) string {
			requireNil(t, os.Chmod(filepath.Dir(dir), 0777))
			return dir
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(resolvedTempDir(t), "authorization")
			writeAuthorization(t, dir, files)
			if _, readErr := ReadAuthorizationDirectory(change(t, dir)); contractCode(readErr) != releaseverify.AuthorizationUnverified {
				t.Fatalf("read %v", readErr)
			}
		})
	}
	if _, err = ReadAuthorizationDirectory(filepath.Join(valid, "absent")); contractCode(err) != releaseverify.AuthorizationUnverified {
		t.Fatalf("absent directory: %v", err)
	}
	if unresolved := t.TempDir(); unresolved != resolvedTempDir(t) {
		writeAuthorization(t, unresolved, files)
		_, err = ReadAuthorizationDirectory(unresolved)
		if contractCode(err) != releaseverify.AuthorizationUnverified || !strings.Contains(err.Error(), "a path component is a symlink or not a directory") {
			t.Fatalf("a temporary path through a symlinked ancestor: %v", err)
		}
	}
}

func TestRetainedAuthorization_PublishesOnceAndNeverReplaces(t *testing.T) {
	files, auth := fixtureAuthorization(t)
	home := testHome(t)
	if copies, err := testStore(home).siblings(); err != nil || len(copies) != 0 {
		t.Fatalf("fresh home: %v %v", copies, err)
	}
	if _, err := os.Stat(filepath.Join(home, "Library")); !os.IsNotExist(err) {
		t.Fatalf("listing created the retained directory: %v", err)
	}
	published, err := testStore(home).publish(auth)
	if err != nil || !published {
		t.Fatalf("publish %v %v", published, err)
	}
	dir := filepath.Join(retainedDirectory(home), auth.ManifestSHA256)
	info, err := os.Lstat(dir)
	if err != nil || info.Mode().Perm() != 0700 || !info.IsDir() {
		t.Fatalf("retained directory %v %v", info, err)
	}
	entries, err := os.ReadDir(retainedDirectory(home))
	if err != nil || len(entries) != 1 {
		t.Fatalf("staging left behind: %v %v", entries, err)
	}
	for name, data := range map[string][]byte{"manifest.json": files.Manifest, "manifest.sigstore.json": files.Bundle, "host-bundle.tar.gz": files.HostBundle} {
		got, readErr := os.ReadFile(filepath.Join(dir, name))
		fileInfo, statErr := os.Lstat(filepath.Join(dir, name))
		if readErr != nil || statErr != nil || !bytes.Equal(got, data) || fileInfo.Mode().Perm() != 0600 {
			t.Fatalf("%s: %v %v", name, readErr, statErr)
		}
	}
	if published, err = testStore(home).publish(auth); err != nil || published {
		t.Fatalf("second publish %v %v", published, err)
	}
	copies, err := testStore(home).siblings()
	if err != nil || len(copies) != 1 || copies[0].name != auth.ManifestSHA256 || !bytes.Equal(copies[0].files.Manifest, files.Manifest) {
		t.Fatalf("siblings %v %v", copies, err)
	}
	for name, change := range map[string]func(*testing.T, string){
		"different bytes": func(t *testing.T, dir string) {
			requireNil(t, os.WriteFile(filepath.Join(dir, "host-bundle.tar.gz"), []byte("tampered"), 0600))
		},
		"extra file":     func(t *testing.T, dir string) { requireNil(t, os.WriteFile(filepath.Join(dir, "notes"), nil, 0600)) },
		"missing file":   func(t *testing.T, dir string) { requireNil(t, os.Remove(filepath.Join(dir, "manifest.sigstore.json"))) },
		"readable file":  func(t *testing.T, dir string) { requireNil(t, os.Chmod(filepath.Join(dir, "manifest.json"), 0644)) },
		"open directory": func(t *testing.T, dir string) { requireNil(t, os.Chmod(dir, 0755)) },
		"linked file": func(t *testing.T, dir string) {
			requireNil(t, os.Link(filepath.Join(dir, "manifest.json"), filepath.Join(t.TempDir(), "second-link")))
		},
		"symlinked file": func(t *testing.T, dir string) {
			target := filepath.Join(t.TempDir(), "manifest")
			requireNil(t, os.WriteFile(target, files.Manifest, 0600))
			requireNil(t, os.Remove(filepath.Join(dir, "manifest.json")))
			requireNil(t, os.Symlink(target, filepath.Join(dir, "manifest.json")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := testHome(t)
			if _, err := testStore(home).publish(auth); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(retainedDirectory(home), auth.ManifestSHA256)
			change(t, dir)
			if _, err := testStore(home).publish(auth); contractCode(err) != CodeRetentionFailed {
				t.Fatalf("publish over a changed copy: %v", err)
			}
			if _, err := testStore(home).siblings(); name != "different bytes" && contractCode(err) != CodeRetentionFailed {
				t.Fatalf("list a changed copy: %v", err)
			}
		})
	}
}

func TestRetainedAuthorization_ListsOnlyAuthorizationDirectories(t *testing.T) {
	_, auth := fixtureAuthorization(t)
	home := testHome(t)
	store := testStore(home)
	if _, err := store.publish(auth); err != nil {
		t.Fatal(err)
	}
	parent := retainedDirectory(home)
	requireNil(t, os.Mkdir(filepath.Join(parent, ".staging-abandoned"), 0700))
	copies, err := store.siblings()
	if err != nil || len(copies) != 1 {
		t.Fatalf("a dot entry is not an authorization: %v %v", copies, err)
	}
	hexName := strings.Repeat("e", 64)
	for name, create := range map[string]func(string) error{
		"notes":                 func(path string) error { return os.Mkdir(path, 0700) },
		strings.Repeat("A", 64): func(path string) error { return os.Mkdir(path, 0700) },
		hexName + " file":       func(string) error { return os.WriteFile(filepath.Join(parent, hexName), nil, 0600) },
		hexName + " symlink": func(string) error {
			return os.Symlink(filepath.Join(parent, auth.ManifestSHA256), filepath.Join(parent, hexName))
		},
		hexName + " empty":          func(string) error { return os.Mkdir(filepath.Join(parent, hexName), 0700) },
		hexName + " open directory": func(string) error { return os.Mkdir(filepath.Join(parent, hexName), 0755) },
	} {
		path := filepath.Join(parent, name)
		requireNil(t, create(path))
		if _, err = store.siblings(); contractCode(err) != CodeRetentionFailed {
			t.Fatalf("%s: %v", name, err)
		}
		for _, leftover := range []string{path, filepath.Join(parent, hexName)} {
			if removeErr := os.Remove(leftover); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				t.Fatal(removeErr)
			}
		}
	}
	requireNil(t, os.Chmod(parent, 0755))
	if _, err = store.siblings(); contractCode(err) != CodeRetentionFailed {
		t.Fatalf("open retained directory: %v", err)
	}
	if _, err = store.publish(auth); contractCode(err) != CodeRetentionFailed {
		t.Fatalf("publish into an open retained directory: %v", err)
	}
	names := []string{}
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !slices.Equal(names, []string{".staging-abandoned", auth.ManifestSHA256}) {
		t.Fatalf("entries %v", names)
	}
}

func TestRetainedAuthorization_ProductionChecks(t *testing.T) {
	files, auth := fixtureAuthorization(t)
	home := testHome(t)
	store := retainedStore{home: home}
	published, err := store.publish(auth)
	if runtime.GOOS != "darwin" {
		if contractCode(err) != CodeRetentionFailed || published {
			t.Fatalf("production checks without ACL inspection: %v %v", published, err)
		}
		if _, statErr := os.Lstat(filepath.Join(home, "Library")); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("a refused publish created directories: %v", statErr)
		}
		return
	}
	if err != nil || !published {
		t.Fatalf("publish %v %v", published, err)
	}
	copies, err := store.siblings()
	if err != nil || len(copies) != 1 || !copies[0].files.equal(files) {
		t.Fatalf("siblings %v %v", copies, err)
	}
	requireNil(t, os.Chmod(filepath.Join(retainedDirectory(home), auth.ManifestSHA256, "manifest.json"), 0640))
	if _, err = store.siblings(); contractCode(err) != CodeRetentionFailed {
		t.Fatalf("a group-readable retained file: %v", err)
	}
}

func requireNil(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
