package artifact

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestVerifyArtifactBounded(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		change                     func(*testing.T, string)
		manifestLimit, memberLimit int64
		fail                       bool
	}{
		{name: "valid", manifestLimit: 1024, memberLimit: 4},
		{name: "manifest overflow", manifestLimit: 1, memberLimit: 4, fail: true},
		{name: "member overflow", manifestLimit: 1024, memberLimit: 3, fail: true},
		{name: "symlink", manifestLimit: 1024, memberLimit: 4, fail: true, change: func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, "dump")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("build.json", filepath.Join(dir, "dump")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "extra", manifestLimit: 1024, memberLimit: 4, fail: true, change: func(t *testing.T, dir string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, "extra"), []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "missing", manifestLimit: 1024, memberLimit: 4, fail: true, change: func(t *testing.T, dir string) {
			t.Helper()
			if err := os.Remove(filepath.Join(dir, "dump")); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "corrupt", manifestLimit: 1024, memberLimit: 4, fail: true, change: func(t *testing.T, dir string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(dir, "dump"), []byte("fail"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := extentTempDir(t)
			contents := map[string]string{"dump": "data", "build.json": "json"}
			var lines []string
			for name, body := range contents {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
				lines = append(lines, fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(body)), name))
			}
			sort.Strings(lines)
			manifest := []byte(strings.Join(lines, ""))
			hash := fmt.Sprintf("%x", sha256.Sum256(manifest))
			if err := os.WriteFile(filepath.Join(dir, manifestName), manifest, 0600); err != nil {
				t.Fatal(err)
			}
			if tc.change != nil {
				tc.change(t, dir)
			}
			err := VerifyArtifactBounded(context.Background(), dir, hash, tc.manifestLimit, map[string]int64{"dump": tc.memberLimit, "build.json": 4})
			if (err != nil) != tc.fail {
				t.Fatalf("error=%v", err)
			}
		})
	}
}
