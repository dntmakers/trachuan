package artifact

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func capsuleFixture(t *testing.T, sidecars bool) (string, string, map[string]string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := map[string]string{"report.json": "report", "manifest.json": "manifest", "manifest.sigstore.json": "bundle"}
	if sidecars {
		data["findings.json"] = "findings"
		data["identity.jsonl"] = "identity"
	}
	pins := make(map[string]string, len(data))
	var lines []string
	for name, content := range data {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		pins[name] = fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
		lines = append(lines, fmt.Sprintf("%s  %s\n", pins[name], name))
	}
	sort.Strings(lines)
	manifest := strings.Join(lines, "")
	if err := os.WriteFile(filepath.Join(dir, manifestName), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	return dir, fmt.Sprintf("%x", sha256.Sum256([]byte(manifest))), pins
}

func TestVerifyCapsule_DirectoryPath(t *testing.T) {
	dir, digest, pins := capsuleFixture(t, false)
	parent := filepath.Dir(dir)
	alias := filepath.Join(parent, "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	ancestor := filepath.Join(parent, "ancestor")
	if err := os.Symlink(parent, ancestor); err != nil {
		t.Fatal(err)
	}
	consume := func(_ string, r io.Reader) error { _, err := io.Copy(io.Discard, r); return err }
	for _, path := range []string{alias, filepath.Join(ancestor, filepath.Base(dir))} {
		if err := VerifyCapsule(context.Background(), path, digest, pins, consume); err == nil {
			t.Errorf("accepted symlink directory %s", path)
		}
	}
}

func TestCapsuleOpenDir_RelativeAndParent(t *testing.T) {
	fd, err := capsuleOpenDir(context.Background(), ".")
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.Close(fd); err != nil {
		t.Fatal(err)
	}
	if fd, err := capsuleOpenDir(context.Background(), "../"); err == nil {
		_ = unix.Close(fd)
		t.Fatal("accepted parent component")
	}
}

func TestVerifyCapsule_RetainsDirectoryAcrossRename(t *testing.T) {
	dir, digest, pins := capsuleFixture(t, false)
	moved := dir + "-moved"
	renamed := false
	err := VerifyCapsule(context.Background(), dir, digest, pins, func(_ string, r io.Reader) error {
		if !renamed {
			if e := os.Rename(dir, moved); e != nil {
				return e
			}
			if e := os.Mkdir(dir, 0700); e != nil {
				return e
			}
			renamed = true
		}
		_, e := io.Copy(io.Discard, r)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(moved); err != nil {
		t.Fatal(err)
	}
}

func TestCapsuleRead_ActualLimit(t *testing.T) {
	dir, _, pins := capsuleFixture(t, false)
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := unix.Close(fd); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	for _, tc := range []struct {
		limit int64
		fail  bool
	}{{6, false}, {5, true}} {
		err := capsuleRead(context.Background(), fd, "report.json", tc.limit, pins["report.json"], func(r io.Reader) error { _, copyErr := io.Copy(io.Discard, r); return copyErr })
		if (err != nil) != tc.fail {
			t.Fatalf("limit %d: error = %v", tc.limit, err)
		}
	}
}

func TestVerifyCapsule_Cancellation(t *testing.T) {
	dir, hash, pins := capsuleFixture(t, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := VerifyCapsule(ctx, dir, hash, pins, func(_ string, r io.Reader) error {
		cancel()
		_, readErr := io.Copy(io.Discard, r)
		return readErr
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want cancellation", err)
	}
}

func TestVerifyCapsule_Members(t *testing.T) {
	for _, tc := range []struct {
		name     string
		sidecars bool
		mutate   func(*testing.T, string, map[string]string)
		prefix   bool
		fail     bool
	}{
		{name: "complete", sidecars: true},
		{name: "absence", mutate: func(t *testing.T, d string, _ map[string]string) {
			t.Helper()
			if err := os.Symlink("missing", filepath.Join(d, "identity.jsonl")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "incorrect pin set", mutate: func(t *testing.T, _ string, pins map[string]string) {
			t.Helper()
			pins["findings.json"] = pins["report.json"]
		}, fail: true},
		{name: "missing", mutate: func(t *testing.T, d string, _ map[string]string) {
			t.Helper()
			if err := os.Remove(filepath.Join(d, "report.json")); err != nil {
				t.Fatal(err)
			}
		}, fail: true},
		{name: "symlink", mutate: func(t *testing.T, d string, _ map[string]string) {
			t.Helper()
			p := filepath.Join(d, "report.json")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("manifest.json", p); err != nil {
				t.Fatal(err)
			}
		}, fail: true},
		{name: "altered", mutate: func(t *testing.T, d string, _ map[string]string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(d, "report.json"), []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
		}, fail: true},
		{name: "prefix", prefix: true, fail: true},
		{name: "trailing manifest", mutate: func(t *testing.T, d string, _ map[string]string) {
			t.Helper()
			f, err := os.OpenFile(filepath.Join(d, manifestName), os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.WriteString("x"); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
		}, fail: true},
		{name: "over cap", mutate: func(t *testing.T, d string, _ map[string]string) {
			t.Helper()
			f, err := os.OpenFile(filepath.Join(d, "manifest.json"), os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.Truncate(1024*1024 + 1); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
		}, fail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, hash, pins := capsuleFixture(t, tc.sidecars)
			if tc.mutate != nil {
				tc.mutate(t, dir, pins)
			}
			err := VerifyCapsule(context.Background(), dir, hash, pins, func(_ string, r io.Reader) error {
				if tc.prefix {
					var b [1]byte
					_, e := r.Read(b[:])
					return e
				}
				_, e := io.Copy(io.Discard, r)
				return e
			})
			if (err != nil) != tc.fail {
				t.Fatalf("error = %v, want failure %v", err, tc.fail)
			}
		})
	}
}
