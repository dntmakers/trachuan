//go:build darwin

package releasefetch

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/releaseverify"
)

func TestFetch_FrameworksPair(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "verification failure"}[fail], func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(root, "output")
			ops := operations{refresh: func(context.Context) error { return nil }, artifact: func(_ context.Context, kind, rel string) ([]byte, []byte, error) {
				if kind != "frameworks" || rel != "20990101" {
					t.Fatal("wrong artifact identity")
				}
				return []byte("m"), []byte("b"), nil
			}, verify: func(_ context.Context, kind, rel string, m, b []byte) (*releaseverify.Result, error) {
				if kind != "frameworks" || rel != "20990101" {
					t.Fatal("wrong verify identity")
				}
				if fail {
					return nil, errors.New("bad signature")
				}
				return &releaseverify.Result{ManifestBytes: m, BundleBytes: b}, nil
			}, download: func(context.Context, dumpMetadata, io.Writer, *staging) error { t.Fatal("downloaded dump"); return nil }, space: func(*os.File, int64) error { t.Fatal("checked dump space"); return nil }}
			err = fetch(context.Background(), Request{Country: "frameworks", Release: "20990101", Out: out}, ops)
			if fail {
				if err == nil {
					t.Fatal("accepted failed verification")
				}
				entries, e := os.ReadDir(root)
				if e != nil || len(entries) != 0 {
					t.Fatal("partial output")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(out)
			if err != nil || len(entries) != 2 {
				t.Fatal("wrong output entries", err)
			}
		})
	}
}

func TestFetch_FrameworksRejectsSyncedOutput(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	synced := filepath.Join(home, "Dropbox")
	if err = os.Mkdir(synced, 0700); err != nil {
		t.Fatal(err)
	}
	called := false
	ops := operations{refresh: func(context.Context) error { called = true; return errors.New("should not refresh") }}
	if err = fetch(context.Background(), Request{Country: "frameworks", Release: "20990101", Out: filepath.Join(synced, "out")}, ops); err == nil || called {
		t.Fatal("synced output reached refresh")
	}
}
func TestFetch_FrameworksRejectsInvalidRelease(t *testing.T) {
	for _, rel := range []string{"20990101_100", "20990101_0", "20990101_01", "20990230", "00000101"} {
		t.Run(rel, func(t *testing.T) {
			if validRelease("frameworks", rel) {
				t.Fatal("accepted invalid release")
			}
		})
	}
}
