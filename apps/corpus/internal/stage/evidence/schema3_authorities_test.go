package evidence

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/internal/knowledge"
)

func schema3AuthorityFixture(t *testing.T) (*fixture, schema3Input) {
	t.Helper()
	f := newFixture(t, noneDecision())
	f.stage.evalCheck = func(ctx context.Context, env stage.Env, _ stage.Run, _ stage.Item, art artifact.Result) ([]byte, []byte, error) {
		return eval.ReadVerifiedEvalInputs(ctx, env.Artifacts.Abs(art.Path), art.SHA256)
	}
	registry, recipe, err := detector.GapProfilePins("observe")
	if err != nil {
		t.Fatal(err)
	}
	specs, err := detector.CheckedGapProfile("observe", registry, recipe)
	if err != nil {
		t.Fatal(err)
	}
	policy := stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	profile := releasechange.GapProfileBinding{Version: 1, ObservationContract: "knowledge-stale-observation/1", GapPolicy: policy,
		DetectorRegistrySHA256: registry, EvidenceRecipeSHA256: recipe, Detectors: specs, KnowledgeSHA256: "none", KnowledgeReportSHA256: "none"}
	evalRecipe := strings.Repeat("9", 64)
	buildRecipe := strings.Repeat("3", 64)
	f.run.Snapshot.GapPolicy = &policy
	f.run.Snapshot.ExtractRecordContract = stage.ExtractRecordV1
	f.run.Snapshot.Recipes = map[string]string{"eval": evalRecipe, "build": buildRecipe, "extract": strings.Repeat("8", 64), stage.EvidenceStage: recipe}
	f.run.Snapshot.LockedPredecessor = &stage.LockedPredecessor{ReportSHA256: "none", Release: "none", IdentitySHA256: "none"}
	verified, err := releasechange.VerifyNoPreviousPredecessor("vn", testRel)
	if err != nil {
		t.Fatal(err)
	}
	proof := verified.Proof()
	f.run.Snapshot.PredecessorProof = &proof
	buildData, err := json.Marshal(map[string]any{"version": 1, "country": "vn", "rel": testRel, "schema_version": 8, "build_input_hash": buildRecipe, "build_recipe_hash": buildRecipe, "gap_contract": profile,
		"dump": map[string]any{"sha256": strings.Repeat("d", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	f.build = f.publish("build", strings.Repeat("3", 64), map[string]string{"build.json": buildRecipeFixture(t, string(buildData))})
	f.report["build_artifact_sha256"] = f.build.SHA256
	f.report["dump_sha256"] = strings.Repeat("d", 64)
	report, err := json.Marshal(f.report)
	if err != nil {
		t.Fatal(err)
	}
	evalArt := f.publish("eval", evalRecipe, map[string]string{"report.json": string(report), "gap-inventory.json": "[]"})
	buildItem, evalItem := inventoryItemFor("build", itemKey(f.run), f.build), inventoryItemFor("eval", itemKey(f.run), evalArt)
	buildItem.InputHash, buildItem.RecipeHash = &f.build.InputHash, &buildRecipe
	evalItem.InputHash, evalItem.RecipeHash = &evalArt.InputHash, &evalRecipe
	f.queries.inventories[f.run.ID] = inventoryJSON(t, nil, buildItem, evalItem)
	return f, schema3Input{Country: "vn", Rel: testRel, Profile: profile, SelectedPredecessor: "none"}
}

func refreshAuthorityEval(t *testing.T, f *fixture, inventory string) {
	t.Helper()
	report, err := json.Marshal(f.report)
	if err != nil {
		t.Fatal(err)
	}
	recipe := f.run.Snapshot.Recipes["eval"]
	evalArt, err := f.env.Artifacts.Publish(context.Background(), "eval", bareSHA256(report), recipe, func(dir string) error {
		if writeErr := os.WriteFile(filepath.Join(dir, "report.json"), report, 0600); writeErr != nil {
			return writeErr
		}
		return os.WriteFile(filepath.Join(dir, "gap-inventory.json"), []byte(inventory), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	buildItem := inventoryItemFor("build", itemKey(f.run), f.build)
	buildRecipe := f.run.Snapshot.Recipes["build"]
	buildItem.InputHash, buildItem.RecipeHash = &f.build.InputHash, &buildRecipe
	evalItem := inventoryItemFor("eval", itemKey(f.run), evalArt)
	evalItem.InputHash, evalItem.RecipeHash = &evalArt.InputHash, &recipe
	f.queries.inventories[f.run.ID] = inventoryJSON(t, f.gaps, buildItem, evalItem)
}

func TestSchema3PublicEntryPointsRemainGuarded(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	s := New(Config{})
	item := stage.Item{Key: itemKey(f.run)}
	if _, err := s.Process(context.Background(), f.env, f.run, item); err == nil || !strings.Contains(err.Error(), "gap policy verification not supported yet") {
		t.Fatalf("public Process accepted opt-in: %v", err)
	}
	if _, err := s.Resolve(context.Background(), f.env, f.run, item, artifact.Result{}); err == nil || !strings.Contains(err.Error(), "gap policy verification not supported yet") {
		t.Fatalf("public Resolve accepted opt-in: %v", err)
	}
}

func TestSchema3FindingPredecessorAuthority(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	previous, err := releasechange.LoadVerifiedPredecessor(context.Background(), f.env.Artifacts, f.run)
	if err != nil {
		t.Fatal(err)
	}
	if err = checkSchema3FindingPredecessor(&previous, "none"); err != nil {
		t.Fatalf("verified no-previous finding authority: %v", err)
	}
	for _, candidate := range []*releasechange.VerifiedPredecessor{nil, {State: "no_previous", Rel: "none"}} {
		if err = checkSchema3FindingPredecessor(candidate, "none"); err == nil {
			t.Fatal("unverified finding predecessor accepted")
		}
	}
	if err = checkSchema3FindingPredecessor(&previous, previousRel); err == nil {
		t.Fatal("wrong predecessor release accepted")
	}
}

func TestSchema3AuthoritiesBuildManifestLimit(t *testing.T) {
	for _, size := range []int{1024 * 1024, 1024*1024 + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			f, _ := schema3AuthorityFixture(t)
			path := filepath.Join(f.env.Artifacts.Abs(f.build.Path), "MANIFEST.sha256")
			manifest, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			manifest = append(manifest, bytes.Repeat([]byte{'\n'}, size-len(manifest))...)
			if err = os.WriteFile(path, manifest, 0600); err != nil {
				t.Fatal(err)
			}
			f.build.SHA256 = bareSHA256(manifest)
			f.report["build_artifact_sha256"] = f.build.SHA256
			refreshAuthorityEval(t, f, "[]")
			calls := 0
			f.stage.lookup = func(context.Context, stage.Env, store.Querier, stage.Run) (artifact.Result, error) {
				calls++
				return f.build, nil
			}
			_, err = f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
			if (err == nil) != (size == 1024*1024) {
				t.Fatalf("manifest size %d error %v", size, err)
			}
			if size > 1024*1024 && calls != 0 {
				t.Fatalf("over-limit manifest reached build verifier %d times", calls)
			}
		})
	}
}

func TestSchema3PlanChecksPredecessorBeforeBuild(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	f.run.Snapshot.PredecessorProof = nil
	calls := 0
	f.stage.lookup = func(context.Context, stage.Env, store.Querier, stage.Run) (artifact.Result, error) {
		calls++
		return f.build, nil
	}
	_, proofErr := releasechange.LoadVerifiedPredecessor(context.Background(), f.env.Artifacts, f.run)
	if proofErr == nil {
		t.Fatal("missing proof accepted")
	}
	items, err := f.stage.Plan(context.Background(), f.env, f.run)
	if err != nil || calls != 0 || len(items) != 1 || items[0].InputHash != stage.RecipeHash("evidence-input-refused", "1", proofErr.Error()) {
		t.Fatalf("missing proof reached build verifier: calls=%d items=%v err=%v", calls, items, err)
	}
}

func TestSchema3AuthoritiesUsesVerifiedBuildRecord(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	f.stage.lookup = func(_ context.Context, env stage.Env, _ store.Querier, _ stage.Run) (artifact.Result, error) {
		path := filepath.Join(env.Artifacts.Abs(f.build.Path), "build.json")
		if err := os.Chmod(path, 0600); err != nil {
			return artifact.Result{}, err
		}
		if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
			return artifact.Result{}, err
		}
		return f.build, nil
	}
	if _, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run); err != nil {
		t.Fatal(err)
	}
}

func TestSchema3AuthoritiesUsesResolvedReportBytes(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	original := f.stage.evalCheck
	f.stage.evalCheck = func(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) ([]byte, []byte, error) {
		report, inventory, err := original(ctx, env, run, item, art)
		if err != nil {
			return nil, nil, err
		}
		path := filepath.Join(env.Artifacts.Abs(art.Path), "report.json")
		if err = os.Chmod(path, 0600); err != nil {
			return nil, nil, err
		}
		if err = os.WriteFile(path, []byte(`{}`), 0600); err != nil {
			return nil, nil, err
		}
		return report, inventory, nil
	}
	if _, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run); err != nil {
		t.Fatal(err)
	}
}

func TestSchema3AuthoritiesRequireEvalResolve(t *testing.T) {
	f, _ := schema3AuthorityFixture(t)
	calls := 0
	f.stage.evalCheck = func(context.Context, stage.Env, stage.Run, stage.Item, artifact.Result) ([]byte, []byte, error) {
		calls++
		return nil, nil, fmt.Errorf("synthetic eval mismatch")
	}
	if _, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run); err == nil || !strings.Contains(err.Error(), "synthetic eval mismatch") || calls != 1 {
		t.Fatalf("eval verification not enforced: calls=%d err=%v", calls, err)
	}
}

func TestSchema3AuthoritiesUseCommittedMembersAndRefuseMissingPredecessor(t *testing.T) {
	f, expected := schema3AuthorityFixture(t)
	authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
	if err != nil {
		t.Fatal(err)
	}
	if authorities.Country != expected.Country || authorities.Rel != expected.Rel || authorities.SelectedPredecessor != "none" || string(authorities.Inventory) != "[]" || authorities.KnowledgeReport != nil {
		t.Fatalf("unexpected authorities: %+v", authorities)
	}
	if _, err = f.stage.composeSchema3Input(context.Background(), f.env, f.run, authorities, nil); err == nil {
		t.Fatal("missing signed predecessor accepted")
	}
	forged := &releasechange.VerifiedPredecessor{State: "signed", Country: "vn", Rel: "none"}
	if _, err = f.stage.composeSchema3Input(context.Background(), f.env, f.run, authorities, forged); err == nil {
		t.Fatal("forged predecessor value accepted")
	}
	items, err := f.stage.Plan(context.Background(), f.env, f.run)
	if err != nil || len(items) != 1 {
		t.Fatalf("plan: %v %v", items, err)
	}
	if _, err = f.stage.Process(context.Background(), f.env, f.run, items[0]); err == nil || !strings.Contains(err.Error(), "gap policy verification not supported yet") {
		t.Fatalf("production guard: %v", err)
	}
}

func configureAuthorityKnowledge(t *testing.T, f *fixture, profile releasechange.GapProfileBinding, omitReport bool, wrongIdentity bool) []byte {
	t.Helper()
	knowledgeBytes := []byte(fmt.Sprintf("- id: decision-1\n  kind: review_decision\n  target: { finding: \"sha256:%s\" }\n  claim: { reason_code: false_positive, reason: \"Synthetic review reason.\" }\n  depends: { fingerprint: \"sha256:%s\", semantics: 1, first_rel: \"20981230\" }\n  reviewed: { date: \"2098-12-30\", by: primary, method: human }\n", strings.Repeat("a", 64), strings.Repeat("b", 64)))
	if _, err := knowledge.ParseOptIn("vn", knowledgeBytes); err != nil {
		t.Fatalf("synthetic knowledge invalid: %v", err)
	}
	profile.KnowledgeSHA256 = bareSHA256(knowledgeBytes)
	rel := testRel
	if wrongIdentity {
		rel = "20990103_1"
	}
	report, err := json.Marshal(map[string]any{"schema": 2, "country": "vn", "rel": rel, "knowledge_sha256": profile.KnowledgeSHA256,
		"records": []any{}, "decisions": [][]any{{"decision-1", "sha256:" + strings.Repeat("a", 64), "sha256:" + strings.Repeat("b", 64), 1, "20981230"}}})
	if err != nil {
		t.Fatal(err)
	}
	profile.KnowledgeReportSHA256 = bareSHA256(report)
	buildRecipe := strings.Repeat("4", 64)
	f.run.Snapshot.Recipes["build"] = buildRecipe
	buildData, err := json.Marshal(map[string]any{"version": 1, "country": "vn", "rel": testRel, "schema_version": 8, "build_input_hash": buildRecipe, "build_recipe_hash": buildRecipe, "gap_contract": profile,
		"dump": map[string]any{"sha256": strings.Repeat("d", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	members := map[string]string{"build.json": buildRecipeFixture(t, string(buildData)), "knowledge.yaml": string(knowledgeBytes)}
	if !omitReport {
		members["knowledge-report.json"] = string(report)
	}
	f.build = f.publish("build", buildRecipe, members)
	f.report["build_artifact_sha256"] = f.build.SHA256
	refreshAuthorityEval(t, f, "[]")
	return report
}

func TestSchema3AuthoritiesKnowledgePair(t *testing.T) {
	f, expected := schema3AuthorityFixture(t)
	report := configureAuthorityKnowledge(t, f, expected.Profile, false, false)
	authorities, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run)
	if err != nil || !bytes.Equal(authorities.KnowledgeReport, report) {
		t.Fatalf("verified report mismatch: %v", err)
	}
	for _, name := range []string{"knowledge.yaml", "knowledge-report.json"} {
		t.Run(name, func(t *testing.T) {
			f, expected := schema3AuthorityFixture(t)
			configureAuthorityKnowledge(t, f, expected.Profile, false, false)
			path := filepath.Join(f.env.Artifacts.Abs(f.build.Path), name)
			if err := os.WriteFile(path, []byte("tampered"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run); err == nil {
				t.Fatal("tampered knowledge member accepted")
			}
		})
	}
	for _, tc := range []struct {
		name                      string
		omitReport, wrongIdentity bool
	}{{"missing report", true, false}, {"wrong report identity", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			f, expected := schema3AuthorityFixture(t)
			configureAuthorityKnowledge(t, f, expected.Profile, tc.omitReport, tc.wrongIdentity)
			if _, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run); err == nil {
				t.Fatal("invalid knowledge pair accepted")
			}
		})
	}
}

func TestSchema3AuthoritiesRejectSwappedOrIncompleteEval(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*testing.T, *fixture)
	}{
		{"wrong build binding", func(t *testing.T, f *fixture) {
			f.report["build_artifact_sha256"] = strings.Repeat("0", 64)
			refreshAuthorityEval(t, f, "[]")
		}},
		{"wrong dump binding", func(t *testing.T, f *fixture) {
			f.report["dump_sha256"] = strings.Repeat("0", 64)
			refreshAuthorityEval(t, f, "[]")
		}},
		{"wrong selected release", func(t *testing.T, f *fixture) { f.report["rel"] = "20990103_1"; refreshAuthorityEval(t, f, "[]") }},
		{"wrong selected country", func(t *testing.T, f *fixture) { f.report["country"] = "us"; refreshAuthorityEval(t, f, "[]") }},
		{"report eligible", func(t *testing.T, f *fixture) { f.report["release_eligible"] = true; refreshAuthorityEval(t, f, "[]") }},
		{"wrong predecessor", func(t *testing.T, f *fixture) {
			f.report["previous_diff"] = map[string]any{"previous": map[string]string{"country": "vn", "rel": "20990101_1", "report_sha256": strings.Repeat("a", 64)}}
			refreshAuthorityEval(t, f, "[]")
		}},
		{"wrong gap inventory", func(t *testing.T, f *fixture) {
			f.gaps = []gapRow{{Stage: "fetch", ItemKey: "vn:vbpl:1", Kind: "not_found"}}
			refreshAuthorityEval(t, f, "[]")
		}},
		{"wrong eval recipe", func(t *testing.T, f *fixture) {
			var inv inventory
			if err := json.Unmarshal(f.queries.inventories[f.run.ID], &inv); err != nil {
				t.Fatal(err)
			}
			bad := strings.Repeat("0", 64)
			inv.Items[1].RecipeHash = &bad
			f.queries.inventories[f.run.ID] = inventoryJSON(t, inv.Gaps, inv.Items...)
		}},
		{"missing eval item", func(t *testing.T, f *fixture) {
			var inv inventory
			if err := json.Unmarshal(f.queries.inventories[f.run.ID], &inv); err != nil {
				t.Fatal(err)
			}
			f.queries.inventories[f.run.ID] = inventoryJSON(t, inv.Gaps, inv.Items[0])
		}},
		{"duplicate eval item", func(t *testing.T, f *fixture) {
			var inv inventory
			if err := json.Unmarshal(f.queries.inventories[f.run.ID], &inv); err != nil {
				t.Fatal(err)
			}
			inv.Items = append(inv.Items, inv.Items[1])
			f.queries.inventories[f.run.ID] = inventoryJSON(t, inv.Gaps, inv.Items...)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := schema3AuthorityFixture(t)
			tc.change(t, f)
			if _, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run); err == nil {
				t.Fatal("invalid selected evaluation accepted")
			}
		})
	}
}

func TestSchema3AuthoritiesRejectTamperedMembers(t *testing.T) {
	for _, name := range []string{"build.json", "report.json", "gap-inventory.json"} {
		t.Run(name, func(t *testing.T) {
			f, _ := schema3AuthorityFixture(t)
			var inv inventory
			if err := json.Unmarshal(f.queries.inventories[f.run.ID], &inv); err != nil {
				t.Fatal(err)
			}
			path := *inv.Items[1].Path
			if name == "build.json" {
				path = f.build.Path
			}
			if err := os.WriteFile(filepath.Join(f.env.Artifacts.Abs(path), name), []byte("tampered"), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := f.stage.prepareSchema3Authorities(context.Background(), f.env, f.run); err == nil {
				t.Fatal("tampered artifact accepted")
			}
		})
	}
}
