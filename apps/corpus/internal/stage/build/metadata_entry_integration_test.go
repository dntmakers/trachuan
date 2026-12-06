//go:build integration

package build_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/buildtest"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func TestVerifyForRun_RejectsInvalidOptInMetadata(t *testing.T) {
	f := buildtest.New(t, nil)
	ctx := context.Background()
	verify := func() error {
		_, err := build.VerifyForRun(ctx, f.Config, store.New(f.Env.DB), f.Env.Artifacts, f.Run)
		return err
	}
	if err := verify(); err != nil {
		t.Fatalf("valid artifact: %v", err)
	}
	dir := f.Env.Artifacts.Abs(f.Artifact.Path)
	for _, name := range []string{"heading-exclusions.json", "heading-scan.json", "validity-review.json", "provenance.json", "calibration.json"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if e := os.WriteFile(path, data, 0600); e != nil {
					t.Error(e)
				}
			})
			if err = os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err = verify(); err == nil {
				t.Fatal("missing promised member accepted")
			}
			if err = os.WriteFile(path, []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
			if err = verify(); err == nil {
				t.Fatal("mismatched member accepted")
			}
		})
	}
	t.Run("oversized validity", func(t *testing.T) {
		path := filepath.Join(dir, "validity-review.json")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if e := os.WriteFile(path, data, 0600); e != nil {
				t.Error(e)
			}
		})
		if err = os.Truncate(path, (256<<20)+1); err != nil {
			t.Fatal(err)
		}
		if err = verify(); err == nil {
			t.Fatal("oversized member accepted")
		}
	})
	t.Run("unlisted optional reports", func(t *testing.T) {
		path := filepath.Join(dir, "reports.yaml")
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("expected absent reports: %v", err)
		}
		if err := os.WriteFile(path, []byte("unlisted"), 0600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if e := os.Remove(path); e != nil {
				t.Error(e)
			}
		})
		if err := verify(); err == nil {
			t.Fatal("unlisted optional member accepted")
		}
	})
}
