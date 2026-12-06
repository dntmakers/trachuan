//go:build integration

package extract

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func commitFor(t *testing.T, f *componentFixture, key string, out stage.Output) stage.Commit {
	t.Helper()
	var generation int
	if err := f.db.QueryRow(context.Background(), `SELECT generation FROM run WHERE id=$1`, f.run.ID).Scan(&generation); err != nil {
		t.Fatal(err)
	}
	return stage.Commit{RunID: f.run.ID, Stage: "extract", ItemKey: key, Generation: generation, Attempt: 1, RecipeHash: f.run.Snapshot.Recipes["extract"], Artifact: out.Artifact, Gaps: out.Gaps, State: out.State}
}

func TestComponentCommit_PresentFetchDigestMustMatchPlan(t *testing.T) {
	for _, replace := range []bool{false, true} {
		name := "unchanged"
		if replace {
			name = "replaced fetch"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := newComponentFixture(t, openFixturePool(t), fixtureKey{ID: "1", Active: true})
			f.plan()
			item := f.item("vn:vbpl:1")
			out, err := f.s.Process(ctx, f.env, f.run, item)
			if err != nil || out.Artifact == nil {
				t.Fatalf("process=%+v err=%v", out, err)
			}
			if out.State == "" {
				out.State = "done"
			}
			if replace {
				replacement, publishErr := f.artifacts.PublishContent(ctx, "fetch", f.fetched["vn:vbpl:1"].InputHash, func(dir string) error {
					for name, data := range map[string]string{"tree.json": `{"success":true,"data":[{"id":"n","level":"Article","title":"Điều 2","content":{"content":"Điều 2<br>Khác"}}]}`, "detail.json": `{"data":{"id":"1"}}`, "files.json": `[]`} {
						if writeErr := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); writeErr != nil {
							return writeErr
						}
					}
					return nil
				})
				if publishErr != nil {
					t.Fatal(publishErr)
				}
				if _, err = f.db.Exec(ctx, `UPDATE artifact SET path=$1,sha256=$2 WHERE stage='fetch' AND item_key='vn:vbpl:1'`, replacement.Path, replacement.SHA256); err != nil {
					t.Fatal(err)
				}
				f.publish(func(k fixtureKey) bool { return k.Active })
			}
			applied, err := stage.CommitItem(ctx, f.db, commitFor(t, f, "vn:vbpl:1", out))
			if replace && (err == nil || applied) {
				t.Fatalf("accepted a commit built from a replaced fetch: applied=%v err=%v", applied, err)
			}
			if !replace && (err != nil || !applied) {
				t.Fatalf("commit applied=%v err=%v", applied, err)
			}
		})
	}
}

func TestComponentCommit_TerminalReplayIgnoresLiveAuthority(t *testing.T) {
	ctx := context.Background()
	f := newComponentFixture(t, openFixturePool(t), fixtureKey{ID: "1", Register: true})
	f.plan()
	item := f.item("vn:vbpl:1")
	out, err := f.s.Process(ctx, f.env, f.run, item)
	if err != nil || out.State != "gap" {
		t.Fatalf("process=%+v err=%v", out, err)
	}
	commit := commitFor(t, f, "vn:vbpl:1", out)
	if applied, commitErr := stage.CommitItem(ctx, f.db, commit); commitErr != nil || !applied {
		t.Fatalf("first commit applied=%v err=%v", applied, commitErr)
	}
	if _, err = f.db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch) VALUES ($1,'fetch','vn:vbpl:9','pending',0)`, f.run.ID); err != nil {
		t.Fatal(err)
	}
	if applied, replayErr := stage.CommitItem(ctx, f.db, commit); replayErr != nil || applied {
		t.Fatalf("replay applied=%v err=%v", applied, replayErr)
	}
}
