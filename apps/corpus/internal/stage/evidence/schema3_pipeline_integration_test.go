//go:build integration

package evidence

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/buildtest"
	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/internal/releaseverify"
)

func installPipelinePredecessor(t *testing.T, run *stage.Run, artifacts artifact.Store, baseline []byte) {
	t.Helper()
	var reportObject map[string]any
	dec := json.NewDecoder(bytes.NewReader(baseline))
	dec.UseNumber()
	if err := dec.Decode(&reportObject); err != nil {
		t.Fatal(err)
	}
	rel := run.Rel[:8]
	date, err := time.Parse("20060102", rel)
	if err != nil {
		t.Fatal(err)
	}
	reportObject["rel"] = rel
	recipeObject := reportObject["retrieval_recipe"]
	report, err := json.Marshal(reportObject)
	if err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{"kind": "trachuan.corpus-release", "version": 1, "country": "vn", "rel": rel, "database": "corpus_vn_" + rel, "previous": date.AddDate(0, 0, -1).Format("20060102"), "dump": map[string]any{"sha256": strings.Repeat("a", 64), "object": "vn/" + rel + "/corpus.dump", "size": 1}, "report": map[string]any{"sha256": bareSHA256(report), "quality_pass": true}, "build_artifact_sha256": strings.Repeat("b", 64), "recipes": map[string]any{"retrieval": recipeObject, "dense": map[string]any{"query_hash": strings.Repeat("2", 64)}, "lexical": map[string]any{"version": 1}, "chunk": map[string]any{"version": 1}}, "repository": "dntmakers/trachuan", "commit": strings.Repeat("1", 40), "sequence": 1, "schema_version": 8, "extensions": map[string]any{"vector": "1.0", "ltree": "1.0"}, "heading_evidence": map[string]any{"projection": 1, "scan_sha256": strings.Repeat("a", 64), "exclusions_sha256": strings.Repeat("a", 64)}}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	bundle := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)
	verified, err := releasechange.VerifySignedPredecessor(&releaseverify.Result{Manifest: releaseverify.Manifest(manifest), ManifestBytes: manifestBytes, BundleBytes: bundle, SHA256: bareSHA256(manifestBytes)}, run.Country, run.Rel, report, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	members := map[string][]byte{stage.PreviousReportFile: report, releasechange.PredecessorManifestFile: manifestBytes, releasechange.PredecessorBundleFile: bundle}
	published, err := artifacts.PublishContent(context.Background(), "previous-report", releasechange.PredecessorCapsuleRecipeHash(), func(dir string) error {
		for name, data := range members {
			if e := os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil || published.SHA256 != verified.ArtifactSHA256 {
		t.Fatalf("capsule: %v", err)
	}
	proof, lock := verified.Proof(), verified.LockedPredecessor()
	run.Snapshot.PredecessorProof, run.Snapshot.LockedPredecessor = &proof, &lock
	run.Snapshot.PreviousReport = &stage.PreviousReport{SHA256: bareSHA256(report), Path: published.Path}
}

func TestSchema3PrivatePipelineRealBuildAndEval(t *testing.T) {
	ctx := context.Background()
	var baseline []byte
	t.Run("baseline", func(t *testing.T) {
		fixture := buildtest.New(t, nil)
		_, _, result := buildtest.CommitEval(t, &fixture)
		var err error
		baseline, err = eval.ReadVerifiedMember(fixture.Env.Artifacts.Abs(result.Path), result.SHA256, "report.json")
		if err != nil {
			t.Fatal(err)
		}
	})
	if len(baseline) == 0 {
		t.Fatal("baseline report unavailable")
	}
	f := buildtest.New(t, func(run *stage.Run, _ *build.Config, art artifact.Store) {
		installPipelinePredecessor(t, run, art, baseline)
	})
	run, _, evalArtifact := buildtest.CommitEval(t, &f)
	s := New(Config{Build: f.Config, Detectors: CrossSignal()})
	previous, err := releasechange.LoadVerifiedPredecessor(ctx, f.Env.Artifacts, run)
	if err != nil {
		t.Fatal(err)
	}
	authorities, err := s.prepareSchema3Authorities(ctx, f.Env, run)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := schema3InputHash(authorities, &previous)
	if err != nil {
		t.Fatal(err)
	}
	item := stage.Item{Key: itemKey(run), InputHash: hash}
	out, err := s.processSchema3(ctx, f.Env, run, item)
	if err != nil || out.Artifact == nil {
		t.Fatalf("private process: %v", err)
	}
	if _, err = s.resolveSchema3(ctx, f.Env, run, item, *out.Artifact); err != nil {
		t.Fatalf("private resolve: %v", err)
	}
	for _, mode := range []string{"mutate", "replace"} {
		t.Run("after-read-"+mode, func(t *testing.T) {
			dir := f.Env.Artifacts.Abs(out.Artifact.Path)
			path := filepath.Join(dir, findingsFile)
			original, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			changed := bytes.Replace(original, []byte(`"schema": 3`), []byte(`"schema": 2`), 1)
			if bytes.Equal(changed, original) || len(changed) != len(original) {
				t.Fatal("same-size mutation missing")
			}
			called := false
			s.schema3AfterMember = func(name string) error {
				if name != findingsFile || called {
					return nil
				}
				called = true
				if mode == "mutate" {
					return os.WriteFile(path, changed, 0600)
				}
				temporary := filepath.Join(dir, "replacement.tmp")
				if writeErr := os.WriteFile(temporary, changed, 0600); writeErr != nil {
					return writeErr
				}
				return os.Rename(temporary, path)
			}
			t.Cleanup(func() {
				s.schema3AfterMember = nil
				if restoreErr := os.WriteFile(path, original, 0600); restoreErr != nil {
					t.Error(restoreErr)
				}
			})
			result, resolveErr := s.resolveSchema3(ctx, f.Env, run, item, *out.Artifact)
			if !called || resolveErr == nil || result.RunRows != nil {
				t.Fatalf("post-read %s accepted: called=%v err=%v", mode, called, resolveErr)
			}
		})
	}
	t.Run("bounded-adoption", func(t *testing.T) {
		adopted, processErr := s.processSchema3(ctx, f.Env, run, item)
		if processErr != nil || adopted.Artifact == nil || !adopted.Artifact.Adopted {
			t.Fatalf("valid winner not adopted: %v", processErr)
		}
		dir := f.Env.Artifacts.Abs(out.Artifact.Path)
		findingsPath, manifestPath := filepath.Join(dir, findingsFile), filepath.Join(dir, manifestFile)
		original, readErr := os.ReadFile(findingsPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		manifest, readErr := os.ReadFile(manifestPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		changed := bytes.Replace(original, []byte(`"schema": 3`), []byte(`"schema": 2`), 1)
		if bytes.Equal(changed, original) {
			t.Fatal("schema mutation missing")
		}
		updated := bytes.Replace(manifest, []byte(bareSHA256(original)), []byte(bareSHA256(changed)), 1)
		if bytes.Equal(updated, manifest) {
			t.Fatal("manifest mutation missing")
		}
		if writeErr := os.WriteFile(findingsPath, changed, 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		if writeErr := os.WriteFile(manifestPath, updated, 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		t.Cleanup(func() {
			if e := os.WriteFile(findingsPath, original, 0600); e != nil {
				t.Error(e)
			}
			if e := os.WriteFile(manifestPath, manifest, 0600); e != nil {
				t.Error(e)
			}
		})
		if result, processErr := s.processSchema3(ctx, f.Env, run, item); processErr == nil || result.Artifact != nil {
			t.Fatal("invalid winner accepted")
		}
		retained, readErr := os.ReadFile(findingsPath)
		if readErr != nil || !bytes.Equal(retained, changed) {
			t.Fatalf("invalid winner replaced: %v", readErr)
		}
	})
	t.Run("noncanonical-manifest", func(t *testing.T) {
		path := filepath.Join(f.Env.Artifacts.Abs(out.Artifact.Path), manifestFile)
		original, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		changed := append(bytes.Clone(original), '\n')
		if writeErr := os.WriteFile(path, changed, 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		t.Cleanup(func() {
			if restoreErr := os.WriteFile(path, original, 0600); restoreErr != nil {
				t.Error(restoreErr)
			}
		})
		candidate := *out.Artifact
		candidate.SHA256 = bareSHA256(changed)
		if _, resolveErr := s.resolveSchema3(ctx, f.Env, run, item, candidate); resolveErr == nil || !strings.Contains(resolveErr.Error(), "manifest exceeds limit") {
			t.Fatalf("noncanonical manifest refusal: %v", resolveErr)
		}
	})
	t.Run("unlisted-member", func(t *testing.T) {
		path := filepath.Join(f.Env.Artifacts.Abs(out.Artifact.Path), "unexpected.txt")
		if writeErr := os.WriteFile(path, []byte("synthetic"), 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		t.Cleanup(func() {
			if removeErr := os.Remove(path); removeErr != nil {
				t.Error(removeErr)
			}
		})
		if _, resolveErr := s.resolveSchema3(ctx, f.Env, run, item, *out.Artifact); resolveErr == nil || !strings.Contains(resolveErr.Error(), "unlisted artifact member") {
			t.Fatalf("unlisted member refusal: %v", resolveErr)
		}
	})
	t.Run("out-of-order-manifest", func(t *testing.T) {
		path := filepath.Join(f.Env.Artifacts.Abs(out.Artifact.Path), manifestFile)
		original, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatal(readErr)
		}
		lines := strings.SplitAfter(string(original), "\n")
		if len(lines) != 4 || lines[3] != "" {
			t.Fatal("unexpected evidence manifest")
		}
		lines[0], lines[1] = lines[1], lines[0]
		changed := []byte(strings.Join(lines, ""))
		if writeErr := os.WriteFile(path, changed, 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		t.Cleanup(func() {
			if restoreErr := os.WriteFile(path, original, 0600); restoreErr != nil {
				t.Error(restoreErr)
			}
		})
		candidate := *out.Artifact
		candidate.SHA256 = bareSHA256(changed)
		if _, resolveErr := s.resolveSchema3(ctx, f.Env, run, item, candidate); resolveErr == nil || !strings.Contains(resolveErr.Error(), "noncanonical artifact manifest") {
			t.Fatalf("manifest order refusal: %v", resolveErr)
		}
	})
	resolution, err := s.resolveSchema3(ctx, f.Env, run, item, *out.Artifact)
	if err != nil {
		t.Fatalf("private resolve: %v", err)
	}
	if _, err = f.Env.DB.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt,input_hash) VALUES($1,'evidence',$2,'pending',0,1,1,$3)`, run.ID, item.Key, item.InputHash); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Env.DB.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES($1,'fetch','vn:vbpl:changed','not_found','')`, run.ID); err != nil {
		t.Fatal(err)
	}
	applied, err := stage.CommitItem(ctx, f.Env.DB, stage.Commit{RunID: run.ID, Stage: "evidence", ItemKey: item.Key, Generation: 1, Attempt: 1, RecipeHash: s.Recipe(run.Snapshot), Artifact: out.Artifact, State: "done", RunRows: resolution.RunRows, LockRunExclusive: resolution.LockRunExclusive})
	if err == nil || applied {
		t.Fatalf("changed inventory committed: applied=%v err=%v", applied, err)
	}
	var committed int
	if err = f.Env.DB.QueryRow(ctx, `SELECT count(*) FROM artifact WHERE stage='evidence' AND input_hash=$1`, item.InputHash).Scan(&committed); err != nil || committed != 0 {
		t.Fatalf("rollback left artifact row: count=%d err=%v", committed, err)
	}
	if _, err = f.Env.DB.Exec(ctx, `DELETE FROM gap WHERE run_id=$1 AND stage='fetch' AND item_key='vn:vbpl:changed'`, run.ID); err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct{ dir, name string }{
		{f.Env.Artifacts.Abs(f.Artifact.Path), "build.json"},
		{f.Env.Artifacts.Abs(evalArtifact.Path), "report.json"},
		{f.Env.Artifacts.Abs(evalArtifact.Path), "gap-inventory.json"},
		{f.Env.Artifacts.Abs(run.Snapshot.PreviousReport.Path), releasechange.PredecessorManifestFile},
	} {
		t.Run("input-"+target.name, func(t *testing.T) {
			path := filepath.Join(target.dir, target.name)
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if writeErr := os.WriteFile(path, append(data, ' '), 0600); writeErr != nil {
				t.Fatal(writeErr)
			}
			t.Cleanup(func() {
				if restoreErr := os.WriteFile(path, data, 0600); restoreErr != nil {
					t.Error(restoreErr)
				}
			})
			if output, processErr := s.processSchema3(ctx, f.Env, run, item); processErr == nil || output.Artifact != nil {
				t.Fatal("tampered input published")
			}
			if _, resolveErr := s.resolveSchema3(ctx, f.Env, run, item, *out.Artifact); resolveErr == nil {
				t.Fatal("tampered input resolved")
			}
			var count int
			if queryErr := f.Env.DB.QueryRow(ctx, `SELECT count(*) FROM run_item WHERE run_id=$1 AND stage='evidence' AND state='done'`, run.ID).Scan(&count); queryErr != nil || count != 0 {
				t.Fatalf("unexpected evidence commit: count=%d err=%v", count, queryErr)
			}
		})
	}
	for _, name := range []string{identityFile, changesFile, findingsFile} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(f.Env.Artifacts.Abs(out.Artifact.Path), name)
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if writeErr := os.WriteFile(path, append(data, ' '), 0600); writeErr != nil {
				t.Fatal(writeErr)
			}
			if _, resolveErr := s.resolveSchema3(ctx, f.Env, run, item, *out.Artifact); resolveErr == nil {
				t.Fatal("tampered output accepted")
			}
			if writeErr := os.WriteFile(path, data, 0600); writeErr != nil {
				t.Fatal(writeErr)
			}
		})
	}
	applied, err = stage.CommitItem(ctx, f.Env.DB, stage.Commit{RunID: run.ID, Stage: "evidence", ItemKey: item.Key, Generation: 1, Attempt: 1, RecipeHash: s.Recipe(run.Snapshot), Artifact: out.Artifact, State: "done", RunRows: resolution.RunRows, LockRunExclusive: resolution.LockRunExclusive})
	if err != nil || !applied {
		t.Fatalf("unchanged inventory did not commit: applied=%v err=%v", applied, err)
	}
}
