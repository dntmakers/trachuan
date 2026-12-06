//go:build integration

package fetch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReadCommittedComponent_AbsentDiagnostic(t *testing.T) {
	for _, revision := range []string{stage.ExtractRecordComponents, stage.ExtractRecordComponentsV2} {
		t.Run(revision, func(t *testing.T) {
			ctx := context.Background()
			db, err := pgxpool.New(ctx, testdb.New(t))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			fixture, members := absentComponentFixture(t)
			var snapshot stage.Snapshot
			if err = json.Unmarshal([]byte(fixture.snapshot), &snapshot); err != nil {
				t.Fatal(err)
			}
			snapshot.ExtractRecordContract = revision
			snapshot.SourceList = []byte(`{"vbpl":{"selection_version":1}}`)
			snapshot.Recipes["fetch"] = snapshot.Recipes["extract"]
			if revision == stage.ExtractRecordComponentsV2 {
				var text map[string]any
				if err = json.Unmarshal([]byte(members["text.json"]), &text); err != nil {
					t.Fatal(err)
				}
				text["selected_text_source"] = "none"
				data, marshalErr := json.Marshal(text)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				members["text.json"] = string(data)
			}
			raw, err := json.Marshal(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			var id int64
			var generation int
			if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES('vn','20990109_1','running',$1) RETURNING id,generation`, raw).Scan(&id, &generation); err != nil {
				t.Fatal(err)
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			artifacts := artifact.Store{Root: root}
			out, err := artifacts.Publish(ctx, "extract", fixture.inputHash, fixture.itemRecipe, func(dir string) error {
				for name, value := range members {
					if writeErr := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); writeErr != nil {
						return writeErr
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			var artifactID int64
			if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES('extract',$1,$2,$3,$4,$5) RETURNING id`, fixture.key, fixture.inputHash, fixture.itemRecipe, out.Path, out.SHA256).Scan(&artifactID); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES($1,'extract',$2,'done',0,$3,$4,$5)`, id, fixture.key, artifactID, fixture.inputHash, fixture.itemRecipe); err != nil {
				t.Fatal(err)
			}
			q := store.New(db)
			for _, phase := range []membership.Phase{membership.Seeds, membership.Final} {
				if err = membership.PublishPhase(ctx, q, id, phase, []membership.Entry{}); err != nil {
					t.Fatal(err)
				}
			}
			origin, err := membership.ReadPhase(ctx, q, id, membership.Seeds)
			if err != nil {
				t.Fatal(err)
			}
			closeHash, err := membership.FetchCloseInputHash(origin.Hash, []membership.FetchCloseItem{})
			if err != nil {
				t.Fatal(err)
			}
			count, err := q.SetFetchCloseInputHash(ctx, store.SetFetchCloseInputHashParams{RunID: id, FetchCloseInputHash: &closeHash})
			if err != nil || count != 1 {
				t.Fatalf("close=%d err=%v", count, err)
			}
			if revision == stage.ExtractRecordComponentsV2 {
				storePlannedIdentity(t, db, id, snapshot, fixture.key)
			}
			got, err := ReadCommittedComponent(ctx, stage.Env{DB: db, Artifacts: artifacts}, stage.Run{ID: id, Generation: generation, Snapshot: snapshot}, fixture.key, out.SHA256)
			if err != nil || !got.Diagnostic || got.Document != nil || got.Text != nil || got.Body != nil || got.Provisions != nil || got.Report != nil || got.FetchSHA256 != "" {
				t.Fatalf("diagnostic=%+v err=%v", got, err)
			}
			for _, phase := range []membership.Phase{membership.Final, membership.Seeds} {
				if err = membership.ClearPhase(ctx, q, id, phase); err != nil {
					t.Fatal(err)
				}
			}
			seed := []membership.Entry{{DocumentKey: fixture.key, Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
			inactive := []membership.Entry{{DocumentKey: fixture.key, Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "withdrawn"}}
			if err = membership.PublishPhase(ctx, q, id, membership.Seeds, seed); err != nil {
				t.Fatal(err)
			}
			if err = membership.PublishPhase(ctx, q, id, membership.Final, seed); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch) VALUES($1,'fetch',$2,'gap',0)`, id, fixture.key); err != nil {
				t.Fatal(err)
			}
			origin, err = membership.ReadPhase(ctx, q, id, membership.Seeds)
			if err != nil {
				t.Fatal(err)
			}
			closeHash, err = membership.FetchCloseInputHash(origin.Hash, []membership.FetchCloseItem{{Key: fixture.key, State: "gap"}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(ctx, `UPDATE run_scope SET fetch_close_input_hash=$2 WHERE run_id=$1`, id, closeHash); err != nil {
				t.Fatal(err)
			}
			got, err = ReadCommittedComponent(ctx, stage.Env{DB: db, Artifacts: artifacts}, stage.Run{ID: id, Generation: generation, Snapshot: snapshot}, fixture.key, out.SHA256)
			if err != nil || !got.Diagnostic || got.Document != nil {
				t.Fatalf("gap diagnostic=%+v err=%v", got, err)
			}
			if err = membership.ClearPhase(ctx, q, id, membership.Final); err != nil {
				t.Fatal(err)
			}
			if err = membership.PublishPhase(ctx, q, id, membership.Final, inactive); err != nil {
				t.Fatal(err)
			}
			var fetchID int64
			hash := snapshot.Recipes["fetch"]
			if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES('fetch',$1,$2,$2,'unused',$2) RETURNING id`, fixture.key, hash).Scan(&fetchID); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(ctx, `UPDATE run_item SET state='done', artifact_id=$3, input_hash=$4, recipe_hash=$4 WHERE run_id=$1 AND stage='fetch' AND item_key=$2`, id, fixture.key, fetchID, hash); err != nil {
				t.Fatal(err)
			}
			origin, err = membership.ReadPhase(ctx, q, id, membership.Seeds)
			if err != nil {
				t.Fatal(err)
			}
			closeHash, err = membership.FetchCloseInputHash(origin.Hash, []membership.FetchCloseItem{{Key: fixture.key, State: "done", SHA256: &hash}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(ctx, `UPDATE run_scope SET fetch_close_input_hash=$2 WHERE run_id=$1`, id, closeHash); err != nil {
				t.Fatal(err)
			}
			if _, err = ReadCommittedComponent(ctx, stage.Env{DB: db, Artifacts: artifacts}, stage.Run{ID: id, Generation: generation, Snapshot: snapshot}, fixture.key, out.SHA256); err == nil {
				t.Fatal("accepted inactive done fetch as absent")
			}
		})
	}
}
