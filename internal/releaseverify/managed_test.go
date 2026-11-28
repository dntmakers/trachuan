//go:build darwin

package releaseverify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManaged_RejectsWorktreeMarkers(t *testing.T) {
	for _, name := range []string{"directory", "cache", "cache-child"} {
		t.Run(name, func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			m, err := openManaged(home, true)
			if err != nil {
				t.Fatal(err)
			}
			path := m.path
			if name == "cache" || name == "cache-child" {
				path = m.cachePath
			}
			if name == "cache-child" {
				path = filepath.Join(path, "nested")
				if mkdirErr := os.Mkdir(path, 0700); mkdirErr != nil {
					m.Close()
					t.Fatal(mkdirErr)
				}
			}
			m.Close()
			if err := os.WriteFile(filepath.Join(path, ".git"), []byte("gitdir"), 0600); err != nil {
				t.Fatal(err)
			}
			if opened, err := openManaged(home, false); err == nil {
				opened.Close()
				t.Fatal("accepted worktree marker")
			}
		})
	}
}

func TestRefresh_StagesUnderManagedDirectory(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", t.TempDir())
	expected := filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier")
	called := false
	err = refresh(context.Background(), home, func(dir string) (string, error) {
		called = true
		if filepath.Dir(dir) != expected {
			t.Errorf("staging outside managed directory: %s", dir)
		}
		return "/cosign", nil
	}, func(context.Context, string, []string, []byte, []string) error { return errors.New("expected failure") })
	if err == nil || !called {
		t.Fatal("refresh did not run")
	}
}

func TestVerifyManaged_StagesUnderManagedDirectory(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := openManaged(home, true)
	if err != nil {
		t.Fatal(err)
	}
	expected := m.path
	if writeErr := os.WriteFile(filepath.Join(expected, "trusted_root.json"), []byte("root"), 0600); writeErr != nil {
		m.Close()
		t.Fatal(writeErr)
	}
	m.Close()
	t.Setenv("TMPDIR", t.TempDir())
	bundle, err := os.ReadFile(filepath.Join("..", "..", "deploy", "testdata", "release-manifests", "law", "sigstore", "valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	_, err = verifyManaged(context.Background(), home, Law, "vn", "20990101_1", testManifest(t), bundle, func(dir string) (string, error) {
		called = true
		if filepath.Dir(dir) != expected {
			t.Errorf("staging outside managed directory: %s", dir)
		}
		return "/cosign", nil
	}, func(context.Context, string, []string, []byte, []string) error { return nil })
	if err != nil || !called {
		t.Fatalf("verification failed: %v", err)
	}
}

func TestRefresh_Serializes(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	executable := func(string) (string, error) { return "/cosign", nil }
	runner := func(context.Context, string, []string, []byte, []string) error {
		close(entered)
		<-release
		return errors.New("failed")
	}
	go func() { done <- refresh(context.Background(), home, executable, runner) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("first refresh did not reach runner: %v", err)
	}
	second := refresh(context.Background(), home, executable, func(context.Context, string, []string, []byte, []string) error {
		t.Error("concurrent refresh ran")
		return nil
	})
	close(release)
	first := <-done
	if first == nil || second == nil {
		t.Fatal("refresh lock failed")
	}
}
func TestVerifyManaged_RequiresRoot(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := openManaged(home, true)
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
	called := false
	_, err = verifyManaged(context.Background(), home, Law, "vn", "20990101_1", testManifest(t), testBundle(t), func(string) (string, error) { called = true; return "", nil }, func(context.Context, string, []string, []byte, []string) error { return nil })
	if err == nil || called {
		t.Fatal("verification accepted a missing managed root")
	}
}
func TestRefresh_RejectsReplacedCache(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = refresh(context.Background(), home, func(string) (string, error) { return "/cosign", nil }, func(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
		cache := filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier", "tuf")
		if renameErr := os.Rename(cache, cache+"-old"); renameErr != nil {
			return renameErr
		}
		if mkdirErr := os.Mkdir(cache, 0700); mkdirErr != nil {
			return mkdirErr
		}
		return os.WriteFile(args[4], []byte(`{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`), 0600)
	})
	if err == nil {
		t.Fatal("accepted replaced cache")
	}
	if _, statErr := os.Lstat(filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier", "trusted_root.json")); !os.IsNotExist(statErr) {
		t.Fatal("failed refresh published root")
	}
}
func TestRefresh_RejectsCacheChangedDuringRun(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = refresh(context.Background(), home, func(string) (string, error) { return "/cosign", nil }, func(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
		cache := filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier", "tuf")
		if chmodErr := os.Chmod(cache, 0755); chmodErr != nil {
			return chmodErr
		}
		return os.WriteFile(args[4], []byte(`{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`), 0600)
	})
	if err == nil {
		t.Fatal("accepted changed cache mode")
	}
}
func TestRefresh_RejectsInvalidStagedRoot(t *testing.T) {
	for _, tc := range []string{"format", "symlink", "mode"} {
		t.Run(tc, func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			m, err := openManaged(home, true)
			if err != nil {
				t.Fatal(err)
			}
			m.Close()
			root := filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier", "trusted_root.json")
			old := []byte("previous")
			if err = os.WriteFile(root, old, 0600); err != nil {
				t.Fatal(err)
			}
			err = refresh(context.Background(), home, func(string) (string, error) { return "/cosign", nil }, func(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
				stage := args[4]
				switch tc {
				case "format":
					return os.WriteFile(stage, []byte(`{}`), 0600)
				case "symlink":
					if removeErr := os.Remove(stage); removeErr != nil {
						return removeErr
					}
					return os.Symlink(root, stage)
				default:
					if writeErr := os.WriteFile(stage, []byte(`{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`), 0600); writeErr != nil {
						return writeErr
					}
					return os.Chmod(stage, 0644)
				}
			})
			if err == nil {
				t.Fatal("accepted unsafe staged root")
			}
			got, readErr := os.ReadFile(root)
			if readErr != nil || string(got) != string(old) {
				t.Fatal("old root changed")
			}
		})
	}
}
func TestRefresh_PublishesValidRoot(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	expected := []byte(`{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`)
	err = refresh(context.Background(), home, func(string) (string, error) { return "/cosign", nil }, func(ctx context.Context, path string, args []string, stdin []byte, env []string) error {
		info, statErr := os.Stat(filepath.Dir(args[4]))
		if statErr != nil || info.Mode().Perm() != 0700 {
			t.Fatal("root staging directory is not private")
		}
		return os.WriteFile(args[4], expected, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := openManaged(home, false)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	root, err := m.root(false)
	if err != nil || string(root) != string(expected) {
		t.Fatal("root was not published")
	}
}
func TestManaged_RejectsUnsafeCacheEntries(t *testing.T) {
	for _, tc := range []string{"symlink", "writable"} {
		t.Run(tc, func(t *testing.T) {
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			m, err := openManaged(home, true)
			if err != nil {
				t.Fatal(err)
			}
			m.Close()
			cache := filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier", "tuf")
			entry := filepath.Join(cache, "entry")
			if tc == "symlink" {
				err = os.Symlink("missing", entry)
			} else {
				err = os.WriteFile(entry, []byte("x"), 0666)
				if err == nil {
					err = os.Chmod(entry, 0666)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = openManaged(home, false); err == nil {
				t.Fatal("accepted unsafe cache entry")
			}
		})
	}
}
func TestManaged_RejectsUnsafeState(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := openManaged(home, true)
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
	base := filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier")
	root := filepath.Join(base, "trusted_root.json")
	if err := os.Symlink("target", root); err != nil {
		t.Fatal(err)
	}
	if _, err := openManaged(home, false); err == nil {
		t.Fatal("accepted symlink root")
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if writeErr := os.WriteFile(root, []byte("root"), 0644); writeErr != nil {
		t.Fatal(writeErr)
	}
	if chmodErr := os.Chmod(root, 0644); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if m2, openErr := openManaged(home, false); openErr == nil {
		m2.Close()
		t.Fatal("accepted wrong root mode")
	}
	if removeErr := os.Remove(root); removeErr != nil {
		t.Fatal(removeErr)
	}
	if err := os.Chmod(filepath.Join(base, "tuf"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := openManaged(home, false); err == nil {
		t.Fatal("accepted cache mode")
	}
}
func TestManaged_RejectsSymlinkParent(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(home, "Library")); err != nil {
		t.Fatal(err)
	}
	if _, err := openManaged(home, true); err == nil {
		t.Fatal("accepted parent symlink")
	}
}
func TestRefresh_FailurePreservesRootAndPinsMirror(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := openManaged(home, true)
	if err != nil {
		t.Fatal(err)
	}
	m.Close()
	base := filepath.Join(home, "Library", "Application Support", "trachuan", "release-verifier")
	root := filepath.Join(base, "trusted_root.json")
	old := []byte(`{"mediaType":"application/vnd.dev.sigstore.trustedroot+json;version=0.1"}`)
	if writeErr := os.WriteFile(root, old, 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if writeErr := os.WriteFile(filepath.Join(base, "tuf", "remote.json"), []byte(`{"mirror":"https://attacker.invalid"}`), 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	called := false
	err = refresh(context.Background(), home, func(string) (string, error) { return "/cosign", nil }, func(ctx context.Context, executable string, args []string, stdin []byte, env []string) error {
		called = true
		if len(args) != 5 || strings.Join(args[:4], " ") != "trusted-root create --with-default-services --out" {
			t.Fatalf("unexpected arguments %q", args)
		}
		found := false
		cacheFound := false
		for _, e := range env {
			if e == "TUF_ROOT="+filepath.Join(base, "tuf") {
				cacheFound = true
			}
			if e == "TUF_MIRROR=https://tuf-repo-cdn.sigstore.dev" {
				found = true
			}
		}
		if !found || !cacheFound {
			t.Fatal("missing pinned mirror or private TUF cache")
		}
		return errors.New("failed")
	})
	if err == nil || !called {
		t.Fatal("refresh unexpectedly succeeded")
	}
	got, err := os.ReadFile(root)
	if err != nil || string(got) != string(old) {
		t.Fatal("refresh replaced old root")
	}
}
