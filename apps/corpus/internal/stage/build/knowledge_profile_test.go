package build

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
)

func verifyKnowledgeProfileWire(dir string, profile *releasechange.GapProfileBinding, opted bool) error {
	data, err := readKnowledgeBounded(filepath.Join(dir, "build.json"), 16<<20)
	if err != nil {
		return err
	}
	return validateKnowledgeProfileWire(data, profile, opted)
}

func TestVerifyBuildArtifact_RefusesMissingPredecessorBeforeArtifact(t *testing.T) {
	run := stage.Run{Country: "vn", Rel: "20990101_1", Snapshot: stage.Snapshot{GapPolicy: &stage.GapPolicy{}}}
	_, _, err := verifyBuildArtifact(artifact.Store{}, artifact.Result{}, run, Config{})
	if err == nil || !strings.Contains(err.Error(), "predecessor") {
		t.Fatalf("error %v", err)
	}
	raw, err := json.Marshal(map[string]any{"items": []any{map[string]any{"stage": "build", "item_key": "vn/20990101_1", "state": "done", "path": "missing", "input_hash": "x", "recipe_hash": "x", "artifact_sha256": "x"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = VerifyForRun(context.Background(), Config{}, inventoryQueryStub{raw: raw}, artifact.Store{}, run); err == nil || !strings.Contains(err.Error(), "predecessor") {
		t.Fatalf("VerifyForRun error %v", err)
	}
}

func TestVerifyForRun_RejectsOversizedManifest(t *testing.T) {
	prior, err := releasechange.VerifyNoPreviousPredecessor("vn", "20990101_1")
	if err != nil {
		t.Fatal(err)
	}
	proof, lock := prior.Proof(), prior.LockedPredecessor()
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	run := stage.Run{Country: "vn", Rel: "20990101_1", Snapshot: stage.Snapshot{GapPolicy: policy, PredecessorProof: &proof, LockedPredecessor: &lock, PreviousReport: &stage.PreviousReport{SHA256: "none"}}}
	root := realTempDir(t)
	dir := filepath.Join(root, "build")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "MANIFEST.sha256"), make([]byte, (1<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"items": []any{map[string]any{"stage": "build", "item_key": "vn/20990101_1", "state": "done", "path": "build", "input_hash": "x", "recipe_hash": "x", "artifact_sha256": strings.Repeat("a", 64)}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = VerifyForRun(context.Background(), Config{}, inventoryQueryStub{raw: raw}, artifact.Store{Root: root}, run)
	if err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("error %v", err)
	}
}

func TestKnowledgeProfile_RequiresPinnedSnapshotAndExactBinding(t *testing.T) {
	registry, recipe, err := detector.GapProfilePins("observe")
	if err != nil {
		t.Fatal(err)
	}
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	snapshot := stage.Snapshot{GapPolicy: policy, ExtractRecordContract: stage.ExtractRecordV1, Recipes: map[string]string{stage.EvidenceStage: recipe}}
	profile, err := knowledgeProfile(snapshot, "", "")
	if err != nil || profile.DetectorRegistrySHA256 != registry || profile.KnowledgeSHA256 != "none" || profile.KnowledgeReportSHA256 != "none" {
		t.Fatalf("profile %+v error %v", profile, err)
	}
	if withGapInput("base", snapshot) == "base" || withGapRecipe("base", snapshot) == "base" {
		t.Fatal("opt-in did not change identities")
	}
	if err = verifyKnowledgeProfile(snapshot, profile, "", ""); err != nil {
		t.Fatal(err)
	}
	if err = verifyKnowledgeProfile(snapshot, profile, strings.Repeat("a", 64), ""); err == nil {
		t.Fatal("accepted mismatch")
	}
	dir := realTempDir(t)
	data, err := json.Marshal(map[string]any{"gap_contract": profile})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "build.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = verifyKnowledgeProfileWire(dir, profile, true); err != nil {
		t.Fatal(err)
	}
	if err = verifyKnowledgeProfileWire(dir, nil, false); err == nil {
		t.Fatal("accepted unsolicited profile")
	}
	altered := strings.Replace(string(data), `"version":1`, `"version":1,"extra":1`, 1)
	if err = os.WriteFile(filepath.Join(dir, "build.json"), []byte(altered), 0600); err != nil {
		t.Fatal(err)
	}
	if err = verifyKnowledgeProfileWire(dir, profile, true); err == nil {
		t.Fatal("accepted extra profile field")
	}
	snapshot.Recipes[stage.EvidenceStage] = strings.Repeat("0", 64)
	if _, err = knowledgeProfile(snapshot, "", ""); err == nil {
		t.Fatal("accepted wrong evidence recipe")
	}
}

func TestKnowledgeProfile_RefusesEmptyMigrationList(t *testing.T) {
	_, recipe, err := detector.GapProfilePins("observe")
	if err != nil {
		t.Fatal(err)
	}
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{}}
	snapshot := stage.Snapshot{GapPolicy: policy, ExtractRecordContract: stage.ExtractRecordV1, Recipes: map[string]string{stage.EvidenceStage: recipe}}
	if _, err = knowledgeProfile(snapshot, "", ""); err == nil {
		t.Fatal("empty migration list accepted")
	}
}
