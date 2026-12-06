//go:build integration

package extract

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
	"danny.vn/trachuan/apps/corpus/internal/docx"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fixtureKey struct {
	ID       string
	Detail   string
	Active   bool
	Absent   bool
	Register bool
	PDF      bool
}

type componentFixture struct {
	t         *testing.T
	db        *pgxpool.Pool
	env       stage.Env
	s         *Stage
	run       stage.Run
	artifacts artifact.Store
	fetched   map[string]artifact.Result
	keys      []fixtureKey
	registry  string
}

func openFixturePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	db, _ := testdb.OpenCounted(t)
	return db
}

func newComponentFixture(t *testing.T, db *pgxpool.Pool, keys ...fixtureKey) *componentFixture {
	t.Helper()
	ctx := context.Background()
	f := &componentFixture{t: t, db: db, s: New(), artifacts: artifact.Store{Root: componentTestDir(t)}, fetched: map[string]artifact.Result{}, keys: keys}
	f.env = stage.Env{DB: db, Artifacts: f.artifacts}
	hash := strings.Repeat("b", 64)
	for _, k := range keys {
		if k.Register {
			f.registry += "- key: 'vn:vbpl:" + k.ID + "'\n  number: '1'\n  id: a" + k.ID + "\n  file_sha256: '" + hash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hash + "'\n  body_extract_sha256: '" + hash + "'\n"
		}
	}
	if f.registry == "" {
		f.registry = "[]"
	}
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(f.registry)))
	snapshot := stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":1}}`), ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: f.registry, RegistrySHA256: registryHash, BodyRecipeSHA256: f.s.BodyRecipeHashV2(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	snapshot.Recipes = map[string]string{"extract": f.s.Recipe(snapshot), "fetch": strings.Repeat("a", 64)}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var runID int64
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990106','running',$1) RETURNING id`, encoded).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	f.run = stage.Run{ID: runID, Snapshot: snapshot}
	for _, k := range keys {
		if k.Absent {
			continue
		}
		detail := k.Detail
		if detail == "" {
			detail = fmt.Sprintf(`{"data":{"id":"%s"}}`, k.ID)
		}
		tree := `{"success":true,"data":[{"id":"n","level":"Article","title":"Điều 1","content":{"content":"Điều 1<br>Nội dung"}}]}`
		files := map[string][]byte{"detail.json": []byte(detail), "files.json": []byte(`[]`)}
		if k.PDF {
			pdf := []byte("synthetic pdf " + k.ID)
			pdfHash := fmt.Sprintf("%x", sha256.Sum256(pdf))
			tree = `{"success":true,"data":[]}`
			files["files.json"] = []byte(fmt.Sprintf(`[{"name":"scan.pdf","sha256":"%s","size":%d}]`, pdfHash, len(pdf)))
			files[filepath.Join("files", pdfHash)] = pdf
		}
		files["tree.json"] = []byte(tree)
		art, publishErr := f.artifacts.PublishContent(ctx, "fetch", fmt.Sprintf("%x", sha256.Sum256([]byte("fetch-"+k.ID))), func(dir string) error {
			if k.PDF {
				if mkdirErr := os.Mkdir(filepath.Join(dir, "files"), 0700); mkdirErr != nil {
					return mkdirErr
				}
			}
			for name, data := range files {
				if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
					return writeErr
				}
			}
			return nil
		})
		if publishErr != nil {
			t.Fatal(publishErr)
		}
		key := "vn:vbpl:" + k.ID
		f.fetched[key] = art
		var artifactID int64
		if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch',$1,$2,$3,$4,$5) RETURNING id`, key, art.InputHash, strings.Repeat("a", 64), art.Path, art.SHA256).Scan(&artifactID); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES ($1,'fetch',$2,'done',0,$3,$4,$5)`, runID, key, artifactID, art.InputHash, strings.Repeat("a", 64)); err != nil {
			t.Fatal(err)
		}
	}
	f.publish(func(k fixtureKey) bool { return k.Active })
	return f
}

func (f *componentFixture) publish(active func(fixtureKey) bool) {
	f.t.Helper()
	var seeds, final []membership.Entry
	for _, k := range f.keys {
		if k.Absent {
			continue
		}
		key := "vn:vbpl:" + k.ID
		seeds = append(seeds, membership.Entry{DocumentKey: key, Source: "vbpl", SourceID: k.ID, Class: "primary", Disposition: "active"})
		disposition := "withdrawn"
		if active(k) {
			disposition = "active"
		}
		final = append(final, membership.Entry{DocumentKey: key, Source: "vbpl", SourceID: k.ID, Class: "primary", Disposition: disposition})
	}
	setComponentTestAuthority(f.t, f.db, f.run.ID, &f.run.Snapshot, seeds, final)
}

func (f *componentFixture) plan() stage.PlanResult {
	f.t.Helper()
	result, err := stage.PlanStage(context.Background(), f.env, f.s, stage.StageInput{RunID: f.run.ID, Stage: "extract"}, f.run.Snapshot.Recipes)
	if err != nil {
		f.t.Fatalf("plan stage: %v", err)
	}
	return result
}

func (f *componentFixture) item(key string) stage.Item {
	f.t.Helper()
	var input string
	if err := f.db.QueryRow(context.Background(), `SELECT input_hash FROM run_item WHERE run_id=$1 AND stage='extract' AND item_key=$2`, f.run.ID, key).Scan(&input); err != nil {
		f.t.Fatal(err)
	}
	return stage.Item{Key: key, InputHash: input}
}
