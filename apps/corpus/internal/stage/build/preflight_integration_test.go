//go:build integration

package build

import (
	"context"
	"crypto/sha256"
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
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/releaseverify"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/jackc/pgx/v5/pgxpool"
)

type mutatingPreflightStage struct {
	*Stage
	mutate   func() error
	resolved bool
}

func (s *mutatingPreflightStage) Resolve(ctx context.Context, env stage.Env, run stage.Run, item stage.Item, art artifact.Result) (stage.Resolution, error) {
	s.resolved = true
	return s.Stage.Resolve(ctx, env, run, item, art)
}

func (s *mutatingPreflightStage) PreflightBuildCache(ctx context.Context, env stage.Env, run stage.Run, item stage.Item) error {
	if err := s.Stage.PreflightBuildCache(ctx, env, run, item); err != nil {
		return err
	}
	if s.mutate != nil {
		return s.mutate()
	}
	return nil
}

func syntheticCapsule(t *testing.T, artifacts artifact.Store) (stage.PredecessorProof, stage.LockedPredecessor, stage.PreviousReport) {
	t.Helper()
	recipe := retrieval.Recipe3()
	recipeJSON, err := recipe.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var recipeValue any
	if err = json.Unmarshal(recipeJSON, &recipeValue); err != nil {
		t.Fatal(err)
	}
	report, err := json.Marshal(map[string]any{"version": 4, "scorer": "agent-eval/6", "status": "complete", "country": "vn", "rel": "20990101_1", "retrieval_recipe": recipeValue, "recipes": map[string]string{"retrieval": recipe.Hash()}})
	if err != nil {
		t.Fatal(err)
	}
	reportSHA := fmt.Sprintf("%x", sha256.Sum256(report))
	m := map[string]any{"kind": "trachuan.corpus-release", "version": json.Number("1"), "repository": "dntmakers/trachuan", "commit": strings.Repeat("1", 40), "country": "vn", "rel": "20990101_1", "database": "corpus_vn_20990101_1", "sequence": json.Number("1"), "previous": "20981231", "schema_version": json.Number("9"), "dump": map[string]any{"object": "vn/20990101_1/corpus.dump", "sha256": strings.Repeat("d", 64), "size": json.Number("1")}, "report": map[string]any{"sha256": reportSHA, "quality_pass": true}, "build_artifact_sha256": strings.Repeat("b", 64), "extensions": map[string]any{"vector": "1.0", "ltree": "1.0"}, "recipes": map[string]any{"dense": map[string]any{"query_hash": strings.Repeat("2", 64)}, "chunk": map[string]any{"version": json.Number("1")}, "lexical": map[string]any{"version": json.Number("1")}, "retrieval": recipeValue}}
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	bundle := []byte(`{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json"}`)
	res := &releaseverify.Result{Manifest: releaseverify.Manifest(m), ManifestBytes: manifest, BundleBytes: bundle, SHA256: fmt.Sprintf("%x", sha256.Sum256(manifest))}
	verified, err := releasechange.VerifySignedPredecessor(res, "vn", "20990102_1", report, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := artifacts.PublishContent(context.Background(), "previous-report", releasechange.PredecessorCapsuleRecipeHash(), func(dir string) error {
		for name, data := range map[string][]byte{"report.json": report, "manifest.json": manifest, "manifest.sigstore.json": bundle} {
			if e := os.WriteFile(filepath.Join(dir, name), data, 0600); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if pub.SHA256 != verified.Proof().ArtifactSHA256 {
		t.Fatal("capsule hash mismatch")
	}
	return verified.Proof(), verified.LockedPredecessor(), stage.PreviousReport{SHA256: reportSHA, Path: pub.Path}
}

func TestRunBatch_BuildCapsuleRecheckedAtAdoption(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := stage.Env{DB: pool, Artifacts: artifact.Store{Root: root}}
	proof, lock, previous := syntheticCapsule(t, env.Artifacts)
	policy := &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	run := stage.Run{Country: "vn", Rel: "20990102_1", Generation: 1, Snapshot: stage.Snapshot{GapPolicy: policy, PredecessorProof: &proof, LockedPredecessor: &lock, PreviousReport: &previous}}
	s := &mutatingPreflightStage{Stage: New(Config{})}
	run.Snapshot.Recipes = map[string]string{"build": s.Recipe(run.Snapshot)}
	hash := strings.Repeat("a", 64)
	_, err = env.Artifacts.Publish(ctx, "build", hash, s.Recipe(run.Snapshot), func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "corpus.dump"), []byte("synthetic"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := json.Marshal(run.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES ('vn',$1,'running',1,$2) RETURNING id`, run.Rel, snapshot).Scan(&run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt,input_hash) VALUES($1,'build',$2,'pending',0,1,1,$3)`, run.ID, "vn/"+run.Rel, hash); err != nil {
		t.Fatal(err)
	}
	bundlePath := filepath.Join(env.Artifacts.Abs(previous.Path), "manifest.sigstore.json")
	original, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(bundlePath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	buildDir := filepath.Join(root, "build")
	if err = os.Rename(buildDir, buildDir+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("build", buildDir); err != nil {
		t.Fatal(err)
	}
	if _, err = stage.RunBatch(ctx, env, s, stage.BatchInput{RunID: run.ID, Generation: 1, Stage: "build"}, 1, stage.BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {}); err == nil || !strings.Contains(err.Error(), "predecessor") {
		t.Fatalf("corrupt capsule accepted: %v", err)
	}
	if err = os.Remove(buildDir); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(buildDir+"-saved", buildDir); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(bundlePath, original, 0600); err != nil {
		t.Fatal(err)
	}
	s.mutate = func() error { return os.WriteFile(bundlePath, []byte("{}"), 0600) }
	result, err := stage.RunBatch(ctx, env, s, stage.BatchInput{RunID: run.ID, Generation: 1, Stage: "build"}, 1, stage.BatchConfig{HeartbeatEvery: time.Second, MaxAttempts: 1}, func(...any) {})
	if err != nil || result.Failed != 1 || !s.resolved {
		t.Fatalf("batch=%+v resolved=%v err=%v", result, s.resolved, err)
	}
	var state, message string
	if err = pool.QueryRow(ctx, `SELECT state,message FROM run_item WHERE run_id=$1`, run.ID).Scan(&state, &message); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || !strings.Contains(message, "predecessor") {
		t.Fatalf("state=%s message=%s", state, message)
	}
}
