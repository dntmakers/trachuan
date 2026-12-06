//go:build integration

package buildtest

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
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/stage/eval"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/stage/releasechange"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Fixture struct {
	Env        stage.Env
	Run        stage.Run
	Config     build.Config
	EvalConfig eval.Config
	Item       stage.Item
	Artifact   artifact.Result
}

type Hook func(*stage.Run, *build.Config, artifact.Store)

type fakeEmbedder struct{}

func (fakeEmbedder) Recipe(context.Context) (embedding.Recipe, error) {
	return embedding.QueryRecipe1(), nil
}
func (fakeEmbedder) Embed(context.Context, string) (embedding.Vector, error) {
	values := make([]float32, 1024)
	values[0] = 1
	return embedding.Vector{Values: values, TokenCount: 1, RecipeHash: embedding.QueryRecipe1().Hash()}, nil
}

func tool(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func cleanupFixtureDatabase(ctx context.Context, conn *pgx.Conn, name, runKey string) error {
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil {
		return fmt.Errorf("inspect fixture database: %w", err)
	}
	if !exists {
		return nil
	}
	dropped, err := testpg.DropMarkedCorpus(ctx, conn, name, runKey)
	if err != nil {
		return fmt.Errorf("drop fixture database: %w", err)
	}
	if !dropped {
		return fmt.Errorf("fixture database %s has no matching ownership marker", name)
	}
	if err = conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil {
		return fmt.Errorf("verify fixture database removal: %w", err)
	}
	if exists {
		return fmt.Errorf("fixture database %s still exists", name)
	}
	return nil
}

func New(t *testing.T, hook Hook) Fixture {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	builder := testpg.NewBuilder(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := stage.Env{DB: pool, Artifacts: artifact.Store{Root: root}, Now: time.Now}
	rel := testpg.ReleaseSuffixed(t)
	run := stage.Run{Country: "vn", Rel: rel, Generation: 1, Snapshot: stage.Snapshot{SourceListHash: strings.Repeat("a", 64), SourceList: json.RawMessage(`{"country":"vn","status_codes":{},"central_issuers":{"SYN":"SYNTHETIC ISSUER"},"vbpl":{"selection_version":1}}`), WorkerVersion: "synthetic", ExtractRecordContract: stage.ExtractRecordV1, Recipes: map[string]string{"extract": strings.Repeat("a", 64)}}}
	run.Snapshot.SourceListHash = fmt.Sprintf("%x", sha256.Sum256(run.Snapshot.SourceList))
	_, evidenceRecipe, err := detector.GapProfilePins("observe")
	if err != nil {
		t.Fatal(err)
	}
	run.Snapshot.GapPolicy = &stage.GapPolicy{RegistrySHA256: detector.MigrationRegistryHash(), Migrations: []stage.GapMigration{{Name: "knowledge-stale/1", Kind: "knowledge_stale", Mode: "observe"}}}
	run.Snapshot.Recipes[stage.EvidenceStage] = evidenceRecipe
	prior, err := releasechange.VerifyNoPreviousPredecessor("vn", rel)
	if err != nil {
		t.Fatal(err)
	}
	proof, lock := prior.Proof(), prior.LockedPredecessor()
	run.Snapshot.PredecessorProof, run.Snapshot.LockedPredecessor = &proof, &lock
	run.Snapshot.PreviousReport = &stage.PreviousReport{SHA256: "none"}
	if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,generation,snapshot) VALUES('vn',$1,'paused',1,'{}') RETURNING id`, rel).Scan(&run.ID); err != nil {
		t.Fatal(err)
	}
	key := "vn:vbpl:1"
	fetch, err := env.Artifacts.Publish(ctx, "fetch", strings.Repeat("a", 64), strings.Repeat("b", 64), func(dir string) error {
		detail := []byte(`{"data":{"id":"1","docNum":"01/2099/TT","effFrom":"2099-01-01"}}`)
		if e := os.WriteFile(filepath.Join(dir, "detail.json"), detail, 0600); e != nil {
			return e
		}
		return os.WriteFile(filepath.Join(dir, "files.json"), []byte("[]"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	var artifactID int64
	if err = pool.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES('fetch',$1,$2,$3,$4,$5) RETURNING id`, key, fetch.InputHash, strings.Repeat("b", 64), fetch.Path, fetch.SHA256).Scan(&artifactID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash,generation) VALUES($1,'fetch',$2,'done',0,$3,$4,$5,1)`, run.ID, key, artifactID, fetch.InputHash, strings.Repeat("b", 64)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"extract", "relate", "chunk", "embed"} {
		if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation) VALUES($1,$2,$3,'gap',0,1)`, run.ID, name, key); err != nil {
			t.Fatal(err)
		}
	}
	if err = stage.InsertGap(ctx, store.New(pool), store.InsertGapParams{RunID: run.ID, Stage: "extract", ItemKey: key, Kind: "no_text_source", Detail: "synthetic"}); err != nil {
		t.Fatal(err)
	}
	if err = membership.PublishPhase(ctx, store.New(pool), run.ID, membership.Final, []membership.Entry{{DocumentKey: key, Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}); err != nil {
		t.Fatal(err)
	}
	inv, err := build.LoadInventory(ctx, store.New(pool), run, "embed")
	if err != nil {
		t.Fatal(err)
	}
	number := retrieval.NormalizeNumber("01/2099/TT")
	suite := evaluation.Suite{Legacy: []evaluation.Case{{ID: "one", Question: "Quy định tổng hợp", ExpectedCitations: []evaluation.Expectation{{DocNumber: "01/2099/TT"}}}, {ID: "two", Question: "abc", ExpectAbstain: true}, {ID: "three", Question: "def", ExpectAbstain: true}, {ID: "four", Question: "ghi", ExpectAbstain: true}}, Rejections: []string{"two", "three", "four"}, Development: []evaluation.Case{}}
	legacyBytes, err := json.Marshal(suite.Legacy)
	if err != nil {
		t.Fatal(err)
	}
	suite.Hashes.Legacy = fmt.Sprintf("%x", sha256.Sum256(legacyBytes))
	productBytes, err := json.Marshal(map[string]any{"legacy_sha256": suite.Hashes.Legacy, "rejection_ids": suite.Rejections})
	if err != nil {
		t.Fatal(err)
	}
	suite.Hashes.OldProduct = fmt.Sprintf("%x", sha256.Sum256(productBytes))
	developmentBytes, err := json.Marshal(suite.Development)
	if err != nil {
		t.Fatal(err)
	}
	suite.Hashes.Development = fmt.Sprintf("%x", sha256.Sum256(developmentBytes))
	suite.Map = evaluation.IdentityMap{Version: 3, LegacySHA256: suite.Hashes.Legacy, IdentityInventoryHash: inv.IdentityHash(), Entries: []evaluation.MapEntry{{CaseID: "one", CitationIndex: 0, State: "resolved", ExpectedNumber: "01/2099/TT", Reason: "Synthetic document", ReviewedAt: "2099-01-01", Evidence: []evaluation.Evidence{{DocumentKey: key, DocumentNumber: number, FetchSHA256: fetch.SHA256, QuotedSpan: "Synthetic evidence"}}, Alternatives: []evaluation.Alternative{{Country: "vn", DocumentKey: key, DocumentNumber: number, Kind: "document"}}}}}
	suite.WarningBytes = []byte("[]")
	suite.WarningHash = fmt.Sprintf("%x", sha256.Sum256(suite.WarningBytes))
	suite.ValidityBytes, err = json.Marshal([]evaluation.ValidityCase{{Number: "999/2099/TT", IssueDate: "2099-01-01", Current: true, Anchor: "dieu-1", Quote: "Synthetic text."}})
	if err != nil {
		t.Fatal(err)
	}
	suite.Hashes.ValidityCases = fmt.Sprintf("%x", sha256.Sum256(suite.ValidityBytes))
	suite.MapBytes, err = json.Marshal(suite.Map)
	if err != nil {
		t.Fatal(err)
	}
	suite.Hashes.IdentityMap = fmt.Sprintf("%x", sha256.Sum256(suite.MapBytes))
	cfg := build.Config{BuilderURL: builder.URL, Template: builder.Template, PgDump: tool("CORPUS_PG_DUMP", "pg_dump"), PgRestore: tool("CORPUS_PG_RESTORE", "pg_restore"), Suite: suite, Now: time.Now, Embedder: fakeEmbedder{}, DatabaseDiskPath: t.TempDir(), MinFreeBeforeBytes: 1, MinFreeDuringBytes: 1}
	cfg.Versions, err = build.InspectVersions(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if hook != nil {
		hook(&run, &cfg, env.Artifacts)
	}
	buildStage := build.New(cfg)
	evalCfg := eval.Config{Build: cfg, Suite: cfg.Suite, Embedder: cfg.Embedder}
	run.Snapshot.Recipes["build"] = buildStage.Recipe(run.Snapshot)
	run.Snapshot.Recipes["eval"] = eval.New(evalCfg).Recipe(run.Snapshot)
	snapshot, err := json.Marshal(run.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, run.ID, snapshot); err != nil {
		t.Fatal(err)
	}
	items, err := buildStage.Plan(ctx, env, run)
	if err != nil || len(items) != 1 {
		t.Fatalf("build plan %v: %v", items, err)
	}
	item := items[0]
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,generation,attempt,input_hash) VALUES($1,'build',$2,'pending',0,1,1,$3)`, run.ID, item.Key, item.InputHash); err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(ctx, builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	temp := "corpus_tmp_vn_" + item.InputHash[:24]
	final := "corpus_vn_" + rel
	t.Cleanup(func() {
		for _, name := range []string{temp, final} {
			if cleanupErr := cleanupFixtureDatabase(ctx, admin, name, "vn/"+rel); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
	})
	output, err := buildStage.Process(ctx, env, run, item)
	if err != nil || output.Artifact == nil {
		t.Fatalf("build output: %v", err)
	}
	resolution, err := buildStage.Resolve(ctx, env, run, item, *output.Artifact)
	if err != nil {
		t.Fatal(err)
	}
	applied, err := stage.CommitItem(ctx, pool, stage.Commit{RunID: run.ID, Stage: "build", ItemKey: item.Key, Generation: 1, Attempt: 1, RecipeHash: run.Snapshot.Recipes["build"], Artifact: output.Artifact, State: "done", Gaps: resolution.Gaps, RunRows: resolution.RunRows, LockRunExclusive: resolution.LockRunExclusive})
	if err != nil || !applied {
		t.Fatalf("commit build: applied %v err %v", applied, err)
	}
	return Fixture{Env: env, Run: run, Config: cfg, EvalConfig: evalCfg, Item: item, Artifact: *output.Artifact}
}
