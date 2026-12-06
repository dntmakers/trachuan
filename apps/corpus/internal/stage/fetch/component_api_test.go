package fetch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestComponentAdmission_PublishValidated(t *testing.T) {
	r := componentLineageFixture(t, "source_tree", "not_selected", "", "")
	var snapshot stage.Snapshot
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	selection := VerifiedComponentSelection{Source: r.selection.Source, Detector: r.selection.Detector, InputHash: r.selection.InputHash}
	req := ComponentAdmissionRequest{Key: r.key, Snapshot: snapshot, ItemRecipe: r.itemRecipe, InputHash: r.inputHash, Document: r.document, FetchSHA256: r.fetchHash, Selection: &selection}
	files := make(map[string][]byte)
	for _, name := range []string{"text.json", "body.json", "provisions.json", "report.json"} {
		data, err := os.ReadFile(filepath.Join(r.dir, name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = data
	}
	write := func(dir string) error {
		for name, data := range files {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				return err
			}
		}
		return nil
	}
	validate := func(dir, manifest string) error {
		req.Dir, req.ManifestSHA256 = dir, manifest
		return VerifyComponentArtifact(req)
	}
	store := artifact.Store{Root: t.TempDir()}
	first, err := store.PublishValidated(context.Background(), "extract", r.inputHash, r.itemRecipe, write, validate)
	if err != nil || first.Adopted {
		t.Fatalf("initial publication: %+v %v", first, err)
	}
	second, err := store.PublishValidated(context.Background(), "extract", r.inputHash, r.itemRecipe, write, validate)
	if err != nil || !second.Adopted || first.SHA256 != second.SHA256 {
		t.Fatalf("validated adoption: %+v %v", second, err)
	}
	selection.Source = "none"
	if _, err = store.PublishValidated(context.Background(), "extract", r.inputHash, r.itemRecipe, write, validate); err == nil {
		t.Fatal("publication accepted inconsistent selection")
	}
	if _, err = os.Stat(store.Abs(first.Path)); err != nil {
		t.Fatalf("prior artifact lost: %v", err)
	}
	selection.Source = "source_tree"
	other := artifact.Store{Root: t.TempDir()}
	badWrite := func(dir string) error {
		if err := write(dir); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, "report.json"), []byte(`[{"forged":true}]`), 0600)
	}
	bad, err := other.Publish(context.Background(), "extract", r.inputHash, r.itemRecipe, badWrite)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = other.PublishValidated(context.Background(), "extract", r.inputHash, r.itemRecipe, write, validate); err == nil {
		t.Fatal("adopted invalid existing artifact")
	}
	if _, err = artifact.ReadVerifiedFile(other.Abs(bad.Path), "report.json", bad.SHA256, 1024); err != nil {
		t.Fatalf("invalid existing artifact changed: %v", err)
	}
}

func TestVerifyComponentArtifact_TrustedInputs(t *testing.T) {
	r := componentLineageFixture(t, "source_tree", "not_selected", "", "")
	var snapshot stage.Snapshot
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	selection := VerifiedComponentSelection{Source: r.selection.Source, Detector: r.selection.Detector, InputHash: r.selection.InputHash}
	req := ComponentAdmissionRequest{Dir: r.dir, ManifestSHA256: r.manifestHash, Key: r.key, Snapshot: snapshot, ItemRecipe: r.itemRecipe, InputHash: r.inputHash, Document: r.document, FetchSHA256: r.fetchHash, Selection: &selection}
	if err := VerifyComponentArtifact(req); err != nil {
		t.Fatalf("valid present: %v", err)
	}
	req.Selection = nil
	if err := VerifyComponentArtifact(req); err == nil {
		t.Fatal("accepted missing verified selection")
	}
	a, members := absentComponentFixture(t)
	a.dir, a.manifestHash = componentMemberFixture(t, members)
	if err := json.Unmarshal([]byte(a.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	req = ComponentAdmissionRequest{Dir: a.dir, ManifestSHA256: a.manifestHash, Key: a.key, Snapshot: snapshot, ItemRecipe: a.itemRecipe, InputHash: a.inputHash, InventoryAbsent: true}
	if err := VerifyComponentArtifact(req); err != nil {
		t.Fatalf("valid absent: %v", err)
	}
	req.Document = &Document{Key: a.key}
	if err := VerifyComponentArtifact(req); err == nil {
		t.Fatal("accepted present and absent inputs")
	}
	registered, registeredMembers := presentFailedFixture(t, "unreadable")
	registered.dir, registered.manifestHash = componentMemberFixture(t, registeredMembers)
	if err := json.Unmarshal([]byte(registered.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	req = ComponentAdmissionRequest{Dir: registered.dir, ManifestSHA256: registered.manifestHash, Key: registered.key, Snapshot: snapshot, ItemRecipe: registered.itemRecipe, InputHash: registered.inputHash, Document: registered.document, FetchSHA256: registered.fetchHash, Selection: &selection}
	if err := VerifyComponentArtifact(req); err == nil {
		t.Fatal("accepted registration without production parser authority")
	}
}
