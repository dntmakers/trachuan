package eval

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestResolve_ValidatesPolicyBeforeInventory(t *testing.T) {
	store := artifact.Store{Root: realTempDir(t)}
	input := strings.Repeat("a", 64)
	art, err := store.Publish(context.Background(), "eval", input, strings.Repeat("b", 64), func(dir string) error {
		data, err := json.Marshal(map[string]any{"version": 1, "recipes": testRecipeDigests(), "status": "complete", "country": "vn", "rel": "20990101_1", "release_eligible": false})
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "report.json"), data, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	run := stage.Run{Country: "vn", Rel: "20990101_1", Snapshot: stage.Snapshot{GapPolicy: &stage.GapPolicy{}}}
	_, err = New(Config{}).Resolve(context.Background(), stage.Env{Artifacts: store}, run, stage.Item{Key: "vn/20990101_1", InputHash: input}, art)
	if err == nil || !strings.Contains(err.Error(), "invalid evaluation gap policy") {
		t.Fatalf("policy error masked: %v", err)
	}
}

func TestResolve_ValidatesReportBeforeInventory(t *testing.T) {
	store := artifact.Store{Root: realTempDir(t)}
	input := strings.Repeat("a", 64)
	art, err := store.Publish(context.Background(), "eval", input, strings.Repeat("b", 64), func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{"status":`), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	run := stage.Run{Country: "vn", Rel: "20990101_1", Snapshot: stage.Snapshot{GapPolicy: &stage.GapPolicy{}}}
	_, err = New(Config{}).Resolve(context.Background(), stage.Env{Artifacts: store}, run, stage.Item{Key: "vn/20990101_1", InputHash: input}, art)
	if err == nil || !strings.Contains(err.Error(), "decode report") {
		t.Fatalf("report error masked: %v", err)
	}
}

func TestResolveWithInputs_RejectsInvalidIdentity(t *testing.T) {
	_, _, _, err := New(Config{}).ResolveWithInputs(context.Background(), stage.Env{}, stage.Run{Country: "vn", Rel: "20990101"}, stage.Item{Key: "other"}, artifact.Result{})
	if err == nil {
		t.Fatal("accepted invalid identity")
	}
}

func TestResolve_OptInRejectsCanceledAndSymlinkReport(t *testing.T) {
	store := artifact.Store{Root: realTempDir(t)}
	input := strings.Repeat("a", 64)
	art, err := store.Publish(context.Background(), "eval", input, strings.Repeat("b", 64), func(dir string) error {
		if e := os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{}`), 0600); e != nil {
			return e
		}
		return os.WriteFile(filepath.Join(dir, gapInventoryFile), []byte("[]"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	run := stage.Run{Country: "vn", Rel: "20990101_1", Snapshot: stage.Snapshot{GapPolicy: &stage.GapPolicy{}}}
	item := stage.Item{Key: "vn/20990101_1", InputHash: input}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = New(Config{}).Resolve(ctx, stage.Env{Artifacts: store}, run, item, art); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Resolve: %v", err)
	}
	dir := store.Abs(art.Path)
	path := filepath.Join(dir, "report.json")
	if err = os.Truncate(path, gapInventoryLimit+1); err != nil {
		t.Fatal(err)
	}
	if _, err = New(Config{}).Resolve(context.Background(), stage.Env{Artifacts: store}, run, item, art); err == nil {
		t.Fatal("Resolve accepted oversized report")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("MANIFEST.sha256", path); err != nil {
		t.Fatal(err)
	}
	if _, err = New(Config{}).Resolve(context.Background(), stage.Env{Artifacts: store}, run, item, art); err == nil {
		t.Fatal("Resolve accepted symlink report")
	}
}

func TestReadVerifiedMember_RejectsInvalidManifestEntries(t *testing.T) {
	otherDigest := fmt.Sprintf("%x", sha256.Sum256([]byte("other")))
	for _, tc := range []struct {
		name, digest, member string
		valid                bool
	}{
		{"valid", otherDigest, "other.json", true},
		{"uppercase digest", strings.ToUpper(otherDigest), "other.json", false},
		{"nonlocal member", otherDigest, "../outside", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := realTempDir(t)
			data := []byte(`{}`)
			if err := os.WriteFile(filepath.Join(dir, "report.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "other.json"), []byte("other"), 0600); err != nil {
				t.Fatal(err)
			}
			lines := []string{fmt.Sprintf("%x  report.json", sha256.Sum256(data)), tc.digest + "  " + tc.member}
			slices.Sort(lines)
			manifest := []byte(strings.Join(lines, "\n") + "\n")
			if err := os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), manifest, 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadVerifiedMemberContext(context.Background(), dir, fmt.Sprintf("%x", sha256.Sum256(manifest)), "report.json")
			if tc.valid {
				if err != nil || string(got) != string(data) {
					t.Fatalf("valid control data=%q err=%v", got, err)
				}
			} else if err == nil || !strings.Contains(strings.ToLower(err.Error()), "manifest") {
				t.Fatalf("want manifest validation failure, got %v", err)
			}
		})
	}
}

func TestReadVerifiedEvalInputs_RejectsOversizeProof(t *testing.T) {
	for _, name := range []string{"report.json", gapInventoryFile, "MANIFEST.sha256"} {
		t.Run(name, func(t *testing.T) {
			store := artifact.Store{Root: realTempDir(t)}
			art, err := store.Publish(context.Background(), "eval", strings.Repeat("a", 64), strings.Repeat("b", 64), func(dir string) error {
				if e := os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{}`), 0600); e != nil {
					return e
				}
				return os.WriteFile(filepath.Join(dir, gapInventoryFile), []byte("[]"), 0600)
			})
			if err != nil {
				t.Fatal(err)
			}
			limit := int64(gapInventoryLimit)
			if name == "MANIFEST.sha256" {
				limit = 1 << 20
			}
			if err = os.Truncate(filepath.Join(store.Abs(art.Path), name), limit+1); err != nil {
				t.Fatal(err)
			}
			if _, _, err = ReadVerifiedEvalInputs(context.Background(), store.Abs(art.Path), art.SHA256); err == nil {
				t.Fatalf("accepted oversized %s", name)
			}
		})
	}
}

func TestReadVerifiedEvalInputs_BoundedAndContextAware(t *testing.T) {
	store := artifact.Store{Root: realTempDir(t)}
	art, err := store.Publish(context.Background(), "eval", strings.Repeat("a", 64), strings.Repeat("b", 64), func(dir string) error {
		if e := os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{"status":"complete"}`), 0600); e != nil {
			return e
		}
		return os.WriteFile(filepath.Join(dir, gapInventoryFile), []byte("[]"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := store.Abs(art.Path)
	report, inventory, err := ReadVerifiedEvalInputs(context.Background(), dir, art.SHA256)
	if err != nil || string(report) != `{"status":"complete"}` || string(inventory) != "[]" {
		t.Fatalf("report=%s inventory=%s err=%v", report, inventory, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err = ReadVerifiedEvalInputs(ctx, dir, art.SHA256); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled error %v", err)
	}
	for _, name := range []string{"report.json", gapInventoryFile} {
		path := filepath.Join(dir, name)
		original, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err = os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err = os.Symlink("MANIFEST.sha256", path); err != nil {
			t.Fatal(err)
		}
		if _, _, err = ReadVerifiedEvalInputs(context.Background(), dir, art.SHA256); err == nil {
			t.Fatalf("accepted symlink %s", name)
		}
		if err = os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, original, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = ReadVerifiedMemberContext(context.Background(), dir, art.SHA256, "../report.json"); err == nil {
		t.Fatal("accepted disallowed name")
	}
	if _, _, err = ReadVerifiedEvalInputs(context.Background(), dir, strings.Repeat("0", 64)); err == nil {
		t.Fatal("accepted wrong manifest digest")
	}
	manifestPath := filepath.Join(dir, "MANIFEST.sha256")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(manifestPath); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("report.json", manifestPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err = ReadVerifiedEvalInputs(context.Background(), dir, art.SHA256); err == nil {
		t.Fatal("accepted symlink manifest")
	}
	if err = os.Remove(manifestPath); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(manifestPath, manifest, 0600); err != nil {
		t.Fatal(err)
	}
}
