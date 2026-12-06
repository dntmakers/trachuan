//go:build integration

package stage

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCommitItem_ComponentActionRequiredAndFailureFenced(t *testing.T) {
	ctx := context.Background()
	pool, commit := inactiveReplayFixture(t)
	var scope, fetch string
	if err := pool.QueryRow(ctx, `SELECT component_scope_hash,component_fetch_sha256 FROM run_item WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey).Scan(&scope, &fetch); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE run_item SET component_action=NULL,component_scope_hash=NULL,component_fetch_sha256=NULL WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey); err != nil {
		t.Fatal(err)
	}
	if applied, err := CommitItem(ctx, pool, commit); err == nil || applied {
		t.Fatalf("accepted missing action: %v %v", applied, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE run_item SET component_action='inactive',component_scope_hash=$3,component_fetch_sha256=$4 WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey, scope, fetch); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE run_item SET artifact_id=NULL WHERE run_id=$1 AND stage='fetch' AND item_key=$2`, commit.RunID, commit.ItemKey); err != nil {
		t.Fatal(err)
	}
	failure := commit
	failure.State, failure.Gaps, failure.Message = "failed", nil, "integrity error"
	forged := failure
	forged.Gaps = commit.Gaps
	if applied, err := CommitItem(ctx, pool, forged); err == nil || applied {
		t.Fatalf("accepted failure with gaps: %v %v", applied, err)
	}
	if applied, err := CommitItem(ctx, pool, failure); err != nil || !applied {
		t.Fatalf("failure=%v err=%v", applied, err)
	}
}

func TestCommitItem_InactiveActionChangesAreRejected(t *testing.T) {
	for _, change := range []string{"active", "missing"} {
		t.Run(change, func(t *testing.T) {
			ctx := context.Background()
			pool, commit := inactiveReplayFixture(t)
			q := store.New(pool)
			if change == "active" {
				if err := membership.ClearPhase(ctx, q, commit.RunID, membership.Final); err != nil {
					t.Fatal(err)
				}
				entries := []membership.Entry{{DocumentKey: commit.ItemKey, Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
				if err := membership.PublishPhase(ctx, q, commit.RunID, membership.Final, entries); err != nil {
					t.Fatal(err)
				}
			} else {
				if _, err := pool.Exec(ctx, `UPDATE run_item SET state='gap',artifact_id=NULL WHERE run_id=$1 AND stage='fetch' AND item_key=$2`, commit.RunID, commit.ItemKey); err != nil {
					t.Fatal(err)
				}
				origin, err := membership.ReadPhase(ctx, q, commit.RunID, membership.Seeds)
				if err != nil {
					t.Fatal(err)
				}
				hash, err := membership.FetchCloseInputHash(origin.Hash, []membership.FetchCloseItem{{Key: commit.ItemKey, State: "gap"}})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = pool.Exec(ctx, `UPDATE run_scope SET fetch_close_input_hash=$2 WHERE run_id=$1`, commit.RunID, hash); err != nil {
					t.Fatal(err)
				}
			}
			if applied, err := CommitItem(ctx, pool, commit); err == nil || applied {
				t.Fatalf("accepted changed action: %v %v", applied, err)
			}
			failure := commit
			failure.State, failure.Gaps, failure.Message = "failed", nil, "integrity error"
			if applied, err := CommitItem(ctx, pool, failure); err != nil || !applied {
				t.Fatalf("failure=%v err=%v", applied, err)
			}
		})
	}
}

func TestCommitItem_InactiveGapsRollBackTogether(t *testing.T) {
	ctx := context.Background()
	pool, commit := inactiveReplayFixture(t)
	_, err := pool.Exec(ctx, `CREATE FUNCTION fail_second_component_gap() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.detail = 'appendix:b:inactive membership' THEN RAISE EXCEPTION 'synthetic failure'; END IF; RETURN NEW; END $$`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `CREATE TRIGGER fail_second_component_gap BEFORE INSERT ON gap FOR EACH ROW EXECUTE FUNCTION fail_second_component_gap()`); err != nil {
		t.Fatal(err)
	}
	if applied, commitErr := CommitItem(ctx, pool, commit); commitErr == nil || applied {
		t.Fatalf("commit=%v err=%v", applied, commitErr)
	}
	var state string
	var count int
	if err = pool.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM gap WHERE run_id=$1 AND stage='extract' AND item_key=$2) FROM run_item WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey).Scan(&state, &count); err != nil || state != "pending" || count != 0 {
		t.Fatalf("state=%s gaps=%d err=%v", state, count, err)
	}
}

func TestCommitItem_InactiveGapReplayUsesExactItemSet(t *testing.T) {
	ctx := context.Background()
	pool, commit := inactiveReplayFixture(t)
	duplicate := commit
	duplicate.Gaps = []Gap{commit.Gaps[0], commit.Gaps[0]}
	if applied, err := CommitItem(ctx, pool, duplicate); err == nil || applied {
		t.Fatal("accepted duplicate initial gap")
	}
	var state string
	var count int
	if err := pool.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM gap WHERE run_id=$1 AND stage='extract' AND item_key=$2) FROM run_item WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey).Scan(&state, &count); err != nil || state != "pending" || count != 0 {
		t.Fatalf("state=%s gaps=%d err=%v", state, count, err)
	}
	commit.SourceRead = true
	if applied, err := CommitItem(ctx, pool, commit); err != nil || !applied {
		t.Fatalf("first commit applied=%v err=%v", applied, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES ($1,'extract','other','appendix_registration_stale','appendix:other:inactive membership')`, commit.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE gap SET accepted_at=now(),note='reviewed' WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey); err != nil {
		t.Fatal(err)
	}
	original := append([]Gap{}, commit.Gaps...)
	commit.Gaps = []Gap{original[1], original[0]}
	if applied, err := CommitItem(ctx, pool, commit); err != nil || applied {
		t.Fatalf("reordered replay applied=%v err=%v", applied, err)
	}
	for _, tc := range []struct {
		name  string
		gaps  []Gap
		state string
		art   *artifact.Result
	}{
		{"missing", original[:1], "gap", nil},
		{"extra", append(append([]Gap{}, original...), Gap{Kind: "appendix_registration_stale", Detail: "appendix:c:inactive membership"}), "gap", nil},
		{"same count changed", []Gap{original[0], {Kind: "appendix_registration_stale", Detail: "appendix:c:inactive membership"}}, "gap", nil},
		{"same identity changed field", []Gap{{Kind: original[0].Kind, Detail: original[0].Detail, Source: "other"}, original[1]}, "gap", nil},
		{"duplicate", []Gap{original[0], original[0]}, "gap", nil},
		{"payload downgrade", nil, "done", &artifact.Result{Path: "forged", SHA256: "forged", InputHash: "forged"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := commit
			changed.Gaps, changed.State, changed.Artifact = tc.gaps, tc.state, tc.art
			if applied, err := CommitItem(ctx, pool, changed); err == nil || applied {
				t.Fatalf("accepted replay applied=%v err=%v", applied, err)
			}
		})
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM gap WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey).Scan(&count); err != nil || count != 2 {
		t.Fatalf("gaps=%d err=%v", count, err)
	}
}

func TestCommitItem_LegacyReplayIgnoresLateGapChanges(t *testing.T) {
	ctx := context.Background()
	pool, runID := setup(t)
	if _, err := pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch) VALUES ($1,'extract','item','pending',0)`, runID); err != nil {
		t.Fatal(err)
	}
	commit := Commit{RunID: runID, Stage: "extract", ItemKey: "item", Generation: 2, Attempt: 1, RecipeHash: "recipe", State: "gap", Gaps: []Gap{{Kind: "no_tree", Detail: "before"}}}
	if applied, err := CommitItem(ctx, pool, commit); err != nil || !applied {
		t.Fatalf("initial=%v %v", applied, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE gap SET detail='after' WHERE run_id=$1 AND stage='extract' AND item_key='item'`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES ($1,'extract','item','no_text','late')`, runID); err != nil {
		t.Fatal(err)
	}
	if applied, err := CommitItem(ctx, pool, commit); err != nil || applied {
		t.Fatalf("legacy replay=%v %v", applied, err)
	}
}

func inactiveReplayFixture(t *testing.T) (*pgxpool.Pool, Commit) {
	t.Helper()
	ctx := context.Background()
	pool, runID := setup(t)
	if _, err := pool.Exec(ctx, `DELETE FROM run_item WHERE run_id=$1 AND stage='fetch'`, runID); err != nil {
		t.Fatal(err)
	}
	hashA, hashB := strings.Repeat("a", 64), strings.Repeat("b", 64)
	row := func(id, fileHash string) string {
		return "- key: 'vn:vbpl:1'\n  number: '1'\n  id: " + id + "\n  file_sha256: '" + fileHash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hashA + "'\n  body_extract_sha256: '" + hashA + "'\n"
	}
	registry := row("a", hashA) + row("b", hashB)
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	snapshot := Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":1}}`), ExtractRecordContract: ExtractRecordComponentsV2, DOCXAppendices: &DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: hashA, ParserRecipeSHA256: hashA}, Recipes: map[string]string{"extract": hashB, "fetch": hashA}}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, runID, data); err != nil {
		t.Fatal(err)
	}
	var artifactID int64
	if err = pool.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch','vn:vbpl:1',$1,$1,'fetch/path',$2) RETURNING id`, hashA, hashB).Scan(&artifactID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES ($1,'fetch','vn:vbpl:1','done',0,$2,$3,$3)`, runID, artifactID, hashA); err != nil {
		t.Fatal(err)
	}
	q := store.New(pool)
	seeds := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
	final := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "withdrawn"}}
	if err = membership.PublishPhase(ctx, q, runID, membership.Seeds, seeds); err != nil {
		t.Fatal(err)
	}
	if err = membership.PublishPhase(ctx, q, runID, membership.Final, final); err != nil {
		t.Fatal(err)
	}
	origin, err := membership.ReadPhase(ctx, q, runID, membership.Seeds)
	if err != nil {
		t.Fatal(err)
	}
	finalPhase, err := membership.ReadPhase(ctx, q, runID, membership.Final)
	if err != nil {
		t.Fatal(err)
	}
	closeHash, err := membership.FetchCloseInputHash(origin.Hash, []membership.FetchCloseItem{{Key: "vn:vbpl:1", State: "done", SHA256: &hashB}})
	if err != nil {
		t.Fatal(err)
	}
	if n, setErr := q.SetFetchCloseInputHash(ctx, store.SetFetchCloseInputHashParams{RunID: runID, FetchCloseInputHash: &closeHash}); setErr != nil || n != 1 {
		t.Fatalf("close=%d err=%v", n, setErr)
	}
	input := ComponentInactiveInputHash("vn:vbpl:1", finalPhase.Hash, hashB, registryHash)
	scope := membership.ComponentScopeHash(finalPhase.Hash, closeHash, "vn:vbpl:1", "inactive")
	if _, err = pool.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,input_hash,recipe_hash,component_action,component_scope_hash,component_fetch_sha256) VALUES ($1,'extract','vn:vbpl:1','pending',0,$2,$3,'inactive',$4,$5)`, runID, input, hashB, scope, hashB); err != nil {
		t.Fatal(err)
	}
	return pool, Commit{RunID: runID, Stage: "extract", ItemKey: "vn:vbpl:1", Generation: 2, Attempt: 1, RecipeHash: hashB, State: "gap", Gaps: []Gap{{Kind: "appendix_registration_stale", Detail: "appendix:a:inactive membership"}, {Kind: "appendix_registration_stale", Detail: "appendix:b:inactive membership"}}}
}

func TestCommitItem_ComponentFailureShapesAreFenced(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action string
		mutate func(*Commit)
		ok     bool
	}{
		{"inactive decode error gap", "inactive", func(c *Commit) {}, true},
		{"absent decode error gap", "absent", func(c *Commit) {}, true},
		{"present decode error gap", "present", func(c *Commit) {}, true},
		{"plain failure", "inactive", func(c *Commit) { c.State, c.Gaps = "failed", nil }, true},
		{"altered detail", "present", func(c *Commit) { c.Gaps[0].Detail = "other" }, false},
		{"two gaps", "present", func(c *Commit) { c.Gaps = append(c.Gaps, Gap{Kind: "invalid_source_data", Detail: c.Message}) }, false},
		{"success gap kind", "present", func(c *Commit) { c.Gaps[0].Kind = "tree_too_large" }, false},
		{"artifact attached", "present", func(c *Commit) { c.Artifact = &artifact.Result{Path: "p", SHA256: "s", InputHash: "i"} }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			pool, commit := inactiveReplayFixture(t)
			if tc.action != "inactive" {
				if _, err := pool.Exec(ctx, `UPDATE run_item SET component_action=$3,component_fetch_sha256=CASE WHEN $3='absent' THEN NULL ELSE component_fetch_sha256 END WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey, tc.action); err != nil {
					t.Fatal(err)
				}
			}
			commit.Message = "decode detail: unexpected end of JSON input"
			commit.Gaps = []Gap{{Kind: "invalid_source_data", Detail: commit.Message, Origin: OriginSourceData}}
			tc.mutate(&commit)
			applied, err := CommitItem(ctx, pool, commit)
			if tc.ok && (err != nil || !applied) {
				t.Fatalf("rejected ordinary failure: applied=%v err=%v", applied, err)
			}
			if !tc.ok && (err == nil || applied) {
				t.Fatalf("accepted forged failure: applied=%v err=%v", applied, err)
			}
			if tc.action == "inactive" && tc.ok {
				var state string
				var gaps int
				if err = pool.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM gap WHERE run_id=$1 AND stage='extract' AND item_key=$2) FROM run_item WHERE run_id=$1 AND stage='extract' AND item_key=$2`, commit.RunID, commit.ItemKey).Scan(&state, &gaps); err != nil || state != "failed" || gaps != 0 {
					t.Fatalf("inactive failure state=%s gaps=%d err=%v", state, gaps, err)
				}
			}
		})
	}
}
