//go:build integration

package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReadCommittedComponent_Present(t *testing.T) {
	for _, revision := range []string{stage.ExtractRecordComponents, stage.ExtractRecordComponentsV2} {
		t.Run(revision, func(t *testing.T) { testReadCommittedComponentPresent(t, revision) })
	}
}

func testReadCommittedComponentPresent(t *testing.T, revision string) {
	t.Helper()
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fixture := componentLineageFixture(t, "source_tree", "not_selected", "", "")
	var snapshot stage.Snapshot
	if err = json.Unmarshal([]byte(fixture.snapshot), &snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot.ExtractRecordContract = revision
	snapshot.SourceList = []byte(`{"vbpl":{"selection_version":1}}`)
	snapshot.Recipes["fetch"] = strings.Repeat("b", 64)
	var runID int64
	var generation int
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES('vn','20990107_1','running',$1) RETURNING id,generation`, raw).Scan(&runID, &generation); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: root}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("c", 64), func(dir string) error {
		for name, data := range map[string]string{"detail.json": `{"data":{"id":"1"}}`, "files.json": `[]`} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	input := stage.ComponentPresentInputHash(fetched.SHA256, snapshot.DOCXAppendices.RegistrySHA256)
	extracted, err := artifacts.Publish(ctx, "extract", input, snapshot.Recipes["extract"], func(dir string) error {
		for _, name := range []string{"text.json", "body.json", "provisions.json", "report.json"} {
			data, readErr := os.ReadFile(filepath.Join(fixture.dir, name))
			if readErr != nil {
				return readErr
			}
			if name == "text.json" && revision == stage.ExtractRecordComponentsV2 {
				var text map[string]any
				if readErr = json.Unmarshal(data, &text); readErr != nil {
					return readErr
				}
				text["selected_text_source"] = "source_tree"
				data, readErr = json.Marshal(text)
				if readErr != nil {
					return readErr
				}
			}
			if readErr = os.WriteFile(filepath.Join(dir, name), data, 0600); readErr != nil {
				return readErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct{ name, in, recipe, path, hash string }{{"fetch", fetched.InputHash, snapshot.Recipes["fetch"], fetched.Path, fetched.SHA256}, {"extract", input, snapshot.Recipes["extract"], extracted.Path, extracted.SHA256}} {
		var id int64
		if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES($1,'vn:vbpl:1',$2,$3,$4,$5) RETURNING id`, a.name, a.in, a.recipe, a.path, a.hash).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES($1,$2,'vn:vbpl:1','done',0,$3,$4,$5)`, runID, a.name, id, a.in, a.recipe); err != nil {
			t.Fatal(err)
		}
	}
	q := store.New(db)
	entries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
	for _, phase := range []membership.Phase{membership.Seeds, membership.Final} {
		if err = membership.PublishPhase(ctx, q, runID, phase, entries); err != nil {
			t.Fatal(err)
		}
	}
	origin, err := membership.ReadPhase(ctx, q, runID, membership.Seeds)
	if err != nil {
		t.Fatal(err)
	}
	closeHash, err := membership.FetchCloseInputHash(origin.Hash, []membership.FetchCloseItem{{Key: "vn:vbpl:1", State: "done", SHA256: &fetched.SHA256}})
	if err != nil {
		t.Fatal(err)
	}
	count, err := q.SetFetchCloseInputHash(ctx, store.SetFetchCloseInputHashParams{RunID: runID, FetchCloseInputHash: &closeHash})
	if err != nil || count != 1 {
		t.Fatalf("close=%d err=%v", count, err)
	}
	if revision == stage.ExtractRecordComponentsV2 {
		storePlannedIdentity(t, db, runID, snapshot, "vn:vbpl:1")
	}
	run := stage.Run{ID: runID, Generation: generation, Snapshot: snapshot}
	got, err := ReadCommittedComponent(ctx, stage.Env{DB: db, Artifacts: artifacts}, run, "vn:vbpl:1", extracted.SHA256)
	if err != nil || got.FetchSHA256 != fetched.SHA256 || len(got.Provisions) == 0 {
		t.Fatalf("reader=%+v err=%v", got, err)
	}
	wrongGeneration := run
	wrongGeneration.Generation++
	for _, candidate := range []struct {
		run       stage.Run
		key, hash string
	}{
		{wrongGeneration, "vn:vbpl:1", extracted.SHA256},
		{run, "vn:vbpl:2", extracted.SHA256},
		{run, "vn:vbpl:1", strings.Repeat("d", 64)},
	} {
		if _, err = ReadCommittedComponent(ctx, stage.Env{DB: db, Artifacts: artifacts}, candidate.run, candidate.key, candidate.hash); err == nil {
			t.Fatalf("accepted invalid authority: %+v", candidate)
		}
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='pending' WHERE run_id=$1 AND stage='fetch'`, runID); err != nil {
		t.Fatal(err)
	}
	_, err = ReadCommittedComponent(ctx, stage.Env{DB: db, Artifacts: artifacts}, run, "vn:vbpl:1", extracted.SHA256)
	var retryable *stage.RetryableError
	if !errors.As(err, &retryable) {
		t.Fatalf("pending fetch not retryable: %v", err)
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='done' WHERE run_id=$1 AND stage='fetch'`, runID); err != nil {
		t.Fatal(err)
	}
	if err = membership.ClearPhase(ctx, q, runID, membership.Final); err != nil {
		t.Fatal(err)
	}
	inactive := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "withdrawn"}}
	if err = membership.PublishPhase(ctx, q, runID, membership.Final, inactive); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadCommittedComponent(ctx, stage.Env{DB: db, Artifacts: artifacts}, run, "vn:vbpl:1", extracted.SHA256); err == nil {
		t.Fatal("accepted inactive done fetch")
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='pending' WHERE run_id=$1 AND stage='extract'`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadCommittedComponent(ctx, stage.Env{DB: db, Artifacts: artifacts}, run, "vn:vbpl:1", extracted.SHA256); err == nil {
		t.Fatal("accepted uncommitted extract")
	}
}
