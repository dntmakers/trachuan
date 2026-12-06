package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/store"
)

func TestReleaseGapEffectiveCount(t *testing.T) {
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "enforce"}}}
	gaps := []store.Gap{{Kind: "knowledge_stale"}, {Kind: "not_found"}}
	got, err := releaseEffectiveGaps(gaps, policy)
	if err != nil || got != 1 {
		t.Fatalf("effective gaps = %d, error %v", got, err)
	}
	now := time.Now()
	gaps[0].AcceptedAt = &now
	if _, err = releaseEffectiveGaps(gaps, policy); err == nil {
		t.Fatal("accepted migrated gap accepted")
	}
	policy.Migrations[0].Mode = "observe"
	if got, err = releaseEffectiveGaps(gaps, policy); err != nil || got != 1 {
		t.Fatalf("observe effective gaps = %d, error %v", got, err)
	}
}

func TestReleaseGapInventoryBindings(t *testing.T) {
	artifacts := artifact.Store{Root: realTempDir(t)}
	hash := strings.Repeat("b", 64)
	evalArt, err := artifacts.Publish(context.Background(), "eval", hash, hash, func(dir string) error {
		if e := os.WriteFile(filepath.Join(dir, "report.json"), []byte("report"), 0600); e != nil {
			return e
		}
		return os.WriteFile(filepath.Join(dir, "gap-inventory.json"), []byte("[]"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	findings := fmt.Sprintf(`{"schema":3,"bindings":{"rel":"20990101_1","dump_sha256":"sha256:%[1]s","build_artifact_sha256":"sha256:%[1]s","report_sha256":"sha256:%[2]s","detector_registry_sha256":"sha256:%[1]s","predecessor_rel":"20990100","predecessor_findings_sha256":"none","stage_gaps_sha256":"sha256:%[3]s","evidence_recipe_sha256":"sha256:%[1]s"},"detectors":{"knowledge_stale":{"complete":true,"severity":"review","observed":0,"not_observable":0,"excluded":0}},"findings":[],"new":[],"gone":[],"carried":[],"unmatched":[],"gap_policy":{"registry_sha256":%[4]q,"migrations":[{"name":"knowledge-stale/1","kind":"knowledge_stale","mode":"observe"}]},"stage_gaps":[]}`, hash, sha256Hex([]byte("report")), sha256Hex([]byte("[]")), detector.MigrationRegistryHash())
	evidenceArt, err := artifacts.Publish(context.Background(), "evidence", hash, hash, func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "findings.json"), []byte(findings), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	items := []releaseItem{{Stage: "eval", Key: "vn/20990101_1", State: "done", RecipeHash: hash, Path: evalArt.Path, ArtifactHash: evalArt.SHA256}, {Stage: "evidence", Key: "vn/20990101_1", State: "done", RecipeHash: hash, Path: evidenceArt.Path, ArtifactHash: evidenceArt.SHA256}}
	recipes := map[string]string{"eval": hash, "evidence": hash}
	if _, err = verifyReleaseGapInventory(artifacts, items, nil, "vn/20990101_1", hash, policy, recipes); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyReleaseGapInventory(artifacts, items, []store.Gap{{Stage: "fetch", ItemKey: "vn:x", Kind: "not_found"}}, "vn/20990101_1", hash, policy, recipes); err == nil {
		t.Fatal("changed workshop gaps accepted")
	}
	if _, err = verifyReleaseGapInventory(artifacts, items[:1], nil, "vn/20990101_1", hash, policy, recipes); err == nil {
		t.Fatal("missing evidence accepted")
	}
	if _, err = verifyReleaseGapInventory(artifacts, items, nil, "vn/20990101_1", hash, policy, map[string]string{"eval": hash, "evidence": strings.Repeat("f", 64)}); err == nil {
		t.Fatal("rebound evidence recipe accepted")
	}
	vectorsRaw, err := os.ReadFile("../../../../deploy/github/testdata/gap-policy/inventory-bindings.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Name, Change string
		Accept       bool
	}
	if err = json.Unmarshal(vectorsRaw, &vectors); err != nil {
		t.Fatal(err)
	}
	for index, vector := range vectors {
		t.Run(vector.Name, func(t *testing.T) {
			var object map[string]any
			if decodeErr := json.Unmarshal([]byte(findings), &object); decodeErr != nil {
				t.Fatal(decodeErr)
			}
			bindings := object["bindings"].(map[string]any)
			switch vector.Change {
			case "missing_findings":
				delete(bindings, "stage_gaps_sha256")
			case "rebound_findings":
				bindings["stage_gaps_sha256"] = "sha256:" + strings.Repeat("0", 64)
			}
			data, encodeErr := json.Marshal(object)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			fixture, publishErr := artifacts.Publish(context.Background(), "evidence", fmt.Sprintf("%064x", index+1), hash, func(dir string) error { return os.WriteFile(filepath.Join(dir, "findings.json"), data, 0600) })
			if publishErr != nil {
				t.Fatal(publishErr)
			}
			candidate := append([]releaseItem(nil), items...)
			candidate[1].Path, candidate[1].ArtifactHash = fixture.Path, fixture.SHA256
			candidate[1].RecipeHash = hash
			digest, verifyErr := verifyReleaseGapInventory(artifacts, candidate, nil, "vn/20990101_1", hash, policy, recipes)
			row := releaseRun{StageGapsSHA256: digest}
			switch vector.Change {
			case "missing_release":
				row.StageGapsSHA256 = ""
			case "rebound_release":
				row.StageGapsSHA256 = strings.Repeat("0", 64)
			}
			accepted := verifyErr == nil && row.StageGapsSHA256 == sha256Hex([]byte("[]"))
			if accepted != vector.Accept {
				t.Fatalf("accepted %v, error %v", accepted, verifyErr)
			}
		})
	}
}

func TestReleaseEffectiveGapsRefusesEmptyMigrationList(t *testing.T) {
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{}}
	if _, err := releaseEffectiveGaps(nil, policy); err == nil {
		t.Fatal("empty migration list accepted")
	}
}
