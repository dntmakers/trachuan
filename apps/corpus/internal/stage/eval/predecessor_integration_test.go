//go:build integration

package eval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPlan_RejectsSchema9BuildWithoutLock(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	const input = "e7f5f903994b0b047e2dc5f7ec00dcf282e8a0be9e4a8f12fcf8ee1a8931359d"
	const recipe = "6cbccde49cfa2db17700202e8058a7c82c81c5b9676c7dba01d37d3479413849"
	artifacts := artifact.Store{Root: t.TempDir()}
	art, err := artifacts.Publish(ctx, "build", input, recipe, func(dir string) error {
		fixture := filepath.Join("..", "build", "testdata", "schema9-knowledge")
		entries, readErr := os.ReadDir(fixture)
		if readErr != nil {
			return readErr
		}
		for _, entry := range entries {
			data, fileErr := os.ReadFile(filepath.Join(fixture, entry.Name()))
			if fileErr != nil {
				return fileErr
			}
			if entry.Name() == "build.json" {
				var fields map[string]json.RawMessage
				if fileErr = json.Unmarshal(data, &fields); fileErr != nil {
					return fileErr
				}
				doc, query := embedding.DocumentRecipe1(), embedding.QueryRecipe1()
				fields["dense_recipe"], fileErr = json.Marshal(retrieval.DenseRecipe{Version: 1, Model: doc.Model, Dimensions: doc.Dimensions, Document: doc, DocumentHash: doc.Hash(), Query: query, QueryHash: query.Hash()})
				if fileErr != nil {
					return fileErr
				}
				fields["lexical_recipe"], fileErr = lexical.Recipe1().JSON()
				if fileErr != nil {
					return fileErr
				}
				fields["chunk_recipe"] = json.RawMessage(`{"version":2}`)
				data, fileErr = json.Marshal(fields)
				if fileErr != nil {
					return fileErr
				}
			}
			if fileErr = os.WriteFile(filepath.Join(dir, entry.Name()), data, 0600); fileErr != nil {
				return fileErr
			}
		}
		return os.WriteFile(filepath.Join(dir, "corpus.dump"), []byte("synthetic dump"), 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err = pool.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES('vn','20990101','running','{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	var artifactID int64
	if err = pool.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES('build','vn/20990101',$1,$2,$3,$4) RETURNING id`, input, recipe, art.Path, art.SHA256).Scan(&artifactID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,input_hash,recipe_hash,artifact_id) VALUES($1,'build','vn/20990101','done',0,$2,$3,$4)`, id, input, recipe, artifactID); err != nil {
		t.Fatal(err)
	}
	run := stage.Run{ID: id, Country: "vn", Rel: "20990101", Snapshot: stage.Snapshot{SourceListHash: "sources", SourceList: []byte(`{"country":"vn","status_codes":{}}`), WorkerVersion: "worker", LockedPredecessor: &stage.LockedPredecessor{ReportSHA256: "none", Release: "none", IdentitySHA256: "none"}}}
	cfg := Config{Build: build.Config{Suite: evaluation.Suite{Hashes: evaluation.FixtureHashes{IdentityMap: "map", Development: "current-fixture"}}}}
	env := stage.Env{DB: pool, Artifacts: artifacts}
	if _, err = New(cfg).Plan(ctx, env, run); err != nil {
		t.Fatalf("valid locked build: %v", err)
	}
	run.Snapshot.LockedPredecessor = nil
	_, err = New(cfg).Plan(ctx, env, run)
	if err == nil || !strings.Contains(err.Error(), "predecessor") {
		t.Fatalf("plan error = %v", err)
	}
}
