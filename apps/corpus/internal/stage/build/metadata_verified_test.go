package build

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
)

func TestVerifiedMetadata_RejectsChangesAfterArtifactVerification(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name          string
		before, after []byte
	}{
		{"heading-scan.json", []byte("before"), []byte("after")},
		{"validity-review.json", []byte(`{"version":1,"entries":[]}`), []byte(`{"version":1,"entries":[],"changed":true}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := realTempDir(t)
			store := artifact.Store{Root: root}
			art, err := store.Publish(ctx, "build", strings.Repeat("a", 64), strings.Repeat("b", 64), func(dir string) error {
				if err := os.WriteFile(filepath.Join(dir, "heading-exclusions.json"), []byte("[]"), 0600); err != nil {
					return err
				}
				return os.WriteFile(filepath.Join(dir, tc.name), tc.before, 0600)
			})
			if err != nil {
				t.Fatal(err)
			}
			dir := store.Abs(art.Path)
			if err = artifact.VerifyArtifactBounded(ctx, dir, art.SHA256, 1<<20, map[string]int64{"heading-exclusions.json": 256 << 20, tc.name: 256 << 20}); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(dir, tc.name), tc.after, 0600); err != nil {
				t.Fatal(err)
			}
			if tc.name == "heading-scan.json" {
				err = verifyHeadingEvidence(buildMetadataReader{ctx: ctx, dir: dir, manifest: art.SHA256, verified: true}, BuildRecord{HeadingExclusionsSHA256: hashBytes([]byte("[]")), HeadingScanSHA256: hashBytes(tc.after)})
			} else {
				err = verifyValidityReview(buildMetadataReader{ctx: ctx, dir: dir, manifest: art.SHA256, verified: true})
			}
			if err == nil {
				t.Fatal("accepted metadata changed after artifact verification")
			}
		})
	}
}

func TestVerifiedMetadataReader_RequiredAndOptionalMembers(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"build.json", "inputs.json", "heading-exclusions.json", "heading-scan.json", "validity-review.json", "provenance.json", "calibration.json", reportsFileName} {
		t.Run(name, func(t *testing.T) {
			store := artifact.Store{Root: realTempDir(t)}
			art, err := store.Publish(ctx, "build", strings.Repeat("a", 64), strings.Repeat("b", 64), func(dir string) error { return os.WriteFile(filepath.Join(dir, name), []byte("original"), 0600) })
			if err != nil {
				t.Fatal(err)
			}
			dir := store.Abs(art.Path)
			reader := buildMetadataReader{ctx: ctx, dir: dir, manifest: art.SHA256, verified: true}
			data, present, err := reader.read(name, true)
			if err != nil || !present || string(data) != "original" {
				t.Fatalf("data=%q present=%v err=%v", data, present, err)
			}
			if err = os.WriteFile(filepath.Join(dir, name), []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err = reader.read(name, true); err == nil {
				t.Fatal("changed member accepted")
			}
			if err = os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			if _, _, err = reader.read(name, false); err == nil {
				t.Fatal("missing promised member accepted")
			}
		})
	}
	store := artifact.Store{Root: realTempDir(t)}
	art, err := store.Publish(ctx, "build", strings.Repeat("c", 64), strings.Repeat("d", 64), func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	dir := store.Abs(art.Path)
	reader := buildMetadataReader{ctx: ctx, dir: dir, manifest: art.SHA256, verified: true}
	var present bool
	if _, present, err = reader.read(reportsFileName, false); err != nil || present {
		t.Fatalf("missing optional: present=%v err=%v", present, err)
	}
	if _, _, err = reader.read(reportsFileName, true); err == nil {
		t.Fatal("missing required member accepted")
	}
	if err = os.WriteFile(filepath.Join(dir, reportsFileName), []byte("unlisted"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = reader.read(reportsFileName, false); err == nil {
		t.Fatal("unlisted optional member accepted")
	}
}

func TestVerifiedMetadataReader_RejectsOversizedReports(t *testing.T) {
	ctx := context.Background()
	store := artifact.Store{Root: realTempDir(t)}
	art, err := store.Publish(ctx, "build", strings.Repeat("a", 64), strings.Repeat("b", 64), func(dir string) error {
		return os.WriteFile(filepath.Join(dir, reportsFileName), []byte("small"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.Abs(art.Path), reportsFileName)
	if err = os.Truncate(path, (8<<20)+1); err != nil {
		t.Fatal(err)
	}
	_, _, err = (buildMetadataReader{ctx: ctx, dir: store.Abs(art.Path), manifest: art.SHA256, verified: true}).read(reportsFileName, false)
	if err == nil || !strings.Contains(err.Error(), "exceeds limit") {
		t.Fatalf("oversized report: %v", err)
	}
}
