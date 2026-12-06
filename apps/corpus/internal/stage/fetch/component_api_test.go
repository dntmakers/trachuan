package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func TestVerifyComponentArtifact_RegisteredBodyNestingLimit(t *testing.T) {
	r, members := presentFailedFixture(t, "stale")
	members["body.json"] = `{"x":` + strings.Repeat("[", 64) + `0` + strings.Repeat("]", 64) + `}`
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	var snapshot stage.Snapshot
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	selection := VerifiedComponentSelection{Source: r.selection.Source, Detector: r.selection.Detector, InputHash: r.selection.InputHash, BodyInputsSHA256: r.selection.BodyInputsSHA256}
	req := ComponentAdmissionRequest{Dir: r.dir, ManifestSHA256: r.manifestHash, Key: r.key, Snapshot: snapshot, ItemRecipe: r.itemRecipe, InputHash: r.inputHash, Document: r.document, FetchSHA256: r.fetchHash, Selection: &selection}
	err := VerifyComponentArtifact(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "nesting limit") {
		t.Fatalf("expected nesting limit, got %v", err)
	}
}

func TestComponentAdmission_PublishValidated(t *testing.T) {
	r := componentLineageFixture(t, "source_tree", "not_selected", "", "")
	var snapshot stage.Snapshot
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	selection := VerifiedComponentSelection{Source: r.selection.Source, Detector: r.selection.Detector, InputHash: r.selection.InputHash, BodyInputsSHA256: r.selection.BodyInputsSHA256}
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
		return VerifyComponentArtifact(context.Background(), req)
	}
	store := artifact.Store{Root: componentTempDir(t)}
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
	other := artifact.Store{Root: componentTempDir(t)}
	badWrite := func(dir string) error {
		if writeErr := write(dir); writeErr != nil {
			return writeErr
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

func TestVerifyComponentArtifact_MissingNameIsNotHashEvidence(t *testing.T) {
	r, members := presentFailedFixture(t, "unavailable")
	store := artifact.Store{Root: componentTempDir(t)}
	fetchArt, err := store.PublishContent(context.Background(), "fetch", strings.Repeat("c", 64), func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{"missing":["unrelated.docx"],"too_large":[]}`), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	var snapshot stage.Snapshot
	if err = json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	selection := VerifiedComponentSelection{Source: "source_tree", Detector: r.selection.Detector, InputHash: fetchArt.SHA256, BodyInputsSHA256: r.selection.BodyInputsSHA256}
	r.inputHash = stage.RecipeHash("extract-components-input", "1", fetchArt.SHA256, snapshot.DOCXAppendices.RegistrySHA256)
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	req := ComponentAdmissionRequest{Dir: r.dir, ManifestSHA256: r.manifestHash, Key: r.key, Snapshot: snapshot, ItemRecipe: r.itemRecipe, InputHash: r.inputHash, Document: r.document, FetchSHA256: fetchArt.SHA256, FetchDir: store.Abs(fetchArt.Path), Selection: &selection}
	if err = VerifyComponentArtifact(context.Background(), req); err == nil {
		t.Fatal("unrelated missing name proved unavailability")
	}
	members["text.json"] = strings.Replace(members["text.json"], `"state":"unavailable"`, `"state":"stale"`, 1)
	members["report.json"] = strings.Replace(members["report.json"], "appendix_unavailable", "appendix_registration_stale", 1)
	req.Dir, req.ManifestSHA256 = componentMemberFixture(t, members)
	if err = VerifyComponentArtifact(context.Background(), req); err != nil {
		t.Fatalf("missing digest did not produce stale: %v", err)
	}
}

func TestVerifyComponentArtifact_StaleRegistration(t *testing.T) {
	r, members := presentFailedFixture(t, "stale")
	r.dir, r.manifestHash = componentMemberFixture(t, members)
	var snapshot stage.Snapshot
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	selection := VerifiedComponentSelection{Source: r.selection.Source, Detector: r.selection.Detector, InputHash: r.selection.InputHash, BodyInputsSHA256: r.selection.BodyInputsSHA256}
	req := ComponentAdmissionRequest{Dir: r.dir, ManifestSHA256: r.manifestHash, Key: r.key, Snapshot: snapshot, ItemRecipe: r.itemRecipe, InputHash: r.inputHash, Document: r.document, FetchSHA256: r.fetchHash, Selection: &selection}
	if err := VerifyComponentArtifact(context.Background(), req); err != nil {
		t.Fatalf("verified stale registration: %v", err)
	}
	oldDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(members["body.json"])))
	members["body.json"] = strings.Replace(members["body.json"], `"ordinal":1`, `"ordinal":2147483647`, 1)
	newDigest := fmt.Sprintf("%x", sha256.Sum256([]byte(members["body.json"])))
	members["provisions.json"] = strings.Replace(members["provisions.json"], `"ordinal":1`, `"ordinal":2147483647`, 1)
	members["text.json"] = strings.Replace(members["text.json"], oldDigest, newDigest, 1)
	req.Dir, req.ManifestSHA256 = componentMemberFixture(t, members)
	if err := VerifyComponentArtifact(context.Background(), req); err != nil {
		t.Fatalf("max body ordinal without served appendix: %v", err)
	}
}

func TestVerifyComponentArtifact_TrustedInputs(t *testing.T) {
	r := componentLineageFixture(t, "source_tree", "not_selected", "", "")
	var snapshot stage.Snapshot
	if err := json.Unmarshal([]byte(r.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	selection := VerifiedComponentSelection{Source: r.selection.Source, Detector: r.selection.Detector, InputHash: r.selection.InputHash, BodyInputsSHA256: r.selection.BodyInputsSHA256}
	req := ComponentAdmissionRequest{Dir: r.dir, ManifestSHA256: r.manifestHash, Key: r.key, Snapshot: snapshot, ItemRecipe: r.itemRecipe, InputHash: r.inputHash, Document: r.document, FetchSHA256: r.fetchHash, Selection: &selection}
	if err := VerifyComponentArtifact(context.Background(), req); err != nil {
		t.Fatalf("valid present: %v", err)
	}
	req.Selection = nil
	if err := VerifyComponentArtifact(context.Background(), req); err == nil {
		t.Fatal("accepted missing verified selection")
	}
	a, members := absentComponentFixture(t)
	a.dir, a.manifestHash = componentMemberFixture(t, members)
	if err := json.Unmarshal([]byte(a.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	req = ComponentAdmissionRequest{Dir: a.dir, ManifestSHA256: a.manifestHash, Key: a.key, Snapshot: snapshot, ItemRecipe: a.itemRecipe, InputHash: a.inputHash, InventoryAbsent: true}
	if err := VerifyComponentArtifact(context.Background(), req); err != nil {
		t.Fatalf("valid absent: %v", err)
	}
	req.Document = &Document{Key: a.key}
	if err := VerifyComponentArtifact(context.Background(), req); err == nil {
		t.Fatal("accepted present and absent inputs")
	}
	registered, registeredMembers := presentFailedFixture(t, "unreadable")
	registered.dir, registered.manifestHash = componentMemberFixture(t, registeredMembers)
	if err := json.Unmarshal([]byte(registered.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	req = ComponentAdmissionRequest{Dir: registered.dir, ManifestSHA256: registered.manifestHash, Key: registered.key, Snapshot: snapshot, ItemRecipe: registered.itemRecipe, InputHash: registered.inputHash, Document: registered.document, FetchSHA256: registered.fetchHash, Selection: &selection}
	if err := VerifyComponentArtifact(context.Background(), req); err == nil {
		t.Fatal("accepted registration without production parser authority")
	}
}
