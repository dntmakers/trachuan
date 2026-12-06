//go:build integration

package extract

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/docx"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestComponentProcess_ServedAppendix(t *testing.T) {
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var runID int64
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990104','running','{}') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	data := syntheticComponentDOCX(t)
	fileHash := fmt.Sprintf("%x", sha256.Sum256(data))
	tree := `{"success":true,"data":[{"id":"n1","level":"Article","title":"Điều 1","content":{"content":"Điều 1<br>Nội dung"}}]}`
	bundle := headingBundle(t, tree, false)
	if err = os.Mkdir(filepath.Join(bundle, "files"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(bundle, "files", fileHash), data, 0600); err != nil {
		t.Fatal(err)
	}
	files := fmt.Sprintf(`[{"name":"a.docx","sha256":"%s","size":%d}]`, fileHash, len(data))
	if err = os.WriteFile(filepath.Join(bundle, "files.json"), []byte(files), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(bundle, "detail.json"), []byte(`{"data":{"id":"1","docNum":"1"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: componentTestDir(t)}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error { return os.CopyFS(dir, os.DirFS(bundle)) })
	if err != nil {
		t.Fatal(err)
	}
	var artifactID int64
	if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch','vn:vbpl:1',$1,$2,$3,$4) RETURNING id`, fetched.InputHash, strings.Repeat("a", 64), fetched.Path, fetched.SHA256).Scan(&artifactID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES ($1,'fetch','vn:vbpl:1','done',0,$2,$3,$4)`, runID, artifactID, fetched.InputHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	fetchDir := artifacts.Abs(fetched.Path)
	selected, nodes, err := choose(ctx, fetchDir, "vn:vbpl:1")
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	detector, err := deriveDetectorInputsV1(selected, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows, gaps, record, err := s.renderSelection(ctx, "vn:vbpl:1", selected, nodes, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := verifiedFetchMembers(fetchDir, fetched.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := bodyInputsForSelection("vn:vbpl:1", selected, verified, nil)
	if err != nil {
		t.Fatal(err)
	}
	body := bodyExtract{Version: 1, Key: "vn:vbpl:1", RecipeSHA256: s.BodyRecipeHashV2(), Inputs: inputs, TextSource: selected.source, TextComplete: stage.BodyTextComplete(len(rows), gaps), Provisions: rows, Locators: componentBodyLocators(record), Gaps: gaps, DetectorInputs: detector}
	_, bodyHash, err := body.encode()
	if err != nil {
		t.Fatal(err)
	}
	registry := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: a\n  file_sha256: '" + fileHash + "'\n  title: Title\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + s.BodyRecipeHashV2() + "'\n  body_extract_sha256: '" + bodyHash + "'\n"
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	snapshot := stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":0}}`), ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHashV2(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	snapshot.Recipes = map[string]string{"extract": s.Recipe(snapshot), "fetch": strings.Repeat("a", 64)}
	entries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
	setComponentTestAuthority(t, db, runID, &snapshot, entries, entries)
	run := stage.Run{ID: runID, Snapshot: snapshot}
	env := stage.Env{DB: db, Artifacts: artifacts}
	planComponentTestRun(t, env, s, run)
	items, err := s.Plan(ctx, env, run)
	if err != nil || len(items) != 1 {
		t.Fatalf("plan=%+v err=%v", items, err)
	}
	out, err := s.Process(ctx, env, run, items[0])
	if err != nil || out.Artifact == nil {
		t.Fatalf("process=%+v err=%v", out, err)
	}
	if err = s.VerifyReuse(ctx, env, run, items[0], *out.Artifact); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(artifacts.Abs(out.Artifact.Path), "text.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), `"state":"served"`) || !strings.Contains(string(text), `"text_source":"mixed"`) {
		t.Fatalf("unexpected component metadata: %s", text)
	}
}

func TestComponentProcess_ZeroNodeSelection(t *testing.T) {
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var runID int64
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990103','running','{}') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	html := []byte(strings.Repeat("<div>", 65) + strings.Repeat("x", 300))
	htmlHash := fmt.Sprintf("%x", sha256.Sum256(html))
	artifacts := artifact.Store{Root: componentTestDir(t)}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error {
		if mkdirErr := os.Mkdir(filepath.Join(dir, "files"), 0700); mkdirErr != nil {
			return mkdirErr
		}
		for name, data := range map[string][]byte{"tree.json": []byte(`{"success":true,"data":[]}`), "detail.json": []byte(`{"data":{"id":"1"}}`), "files.json": []byte(fmt.Sprintf(`[{"name":"1_content.html","sha256":"%s","size":%d}]`, htmlHash, len(html))), filepath.Join("files", htmlHash): html} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var artifactID int64
	if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch','vn:vbpl:1',$1,$2,$3,$4) RETURNING id`, fetched.InputHash, strings.Repeat("a", 64), fetched.Path, fetched.SHA256).Scan(&artifactID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES ($1,'fetch','vn:vbpl:1','done',0,$2,$3,$4)`, runID, artifactID, fetched.InputHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	s := New()
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte("[]")))
	snapshot := stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":0}}`), ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: "[]", RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHashV2(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	snapshot.Recipes = map[string]string{"extract": s.Recipe(snapshot), "fetch": strings.Repeat("a", 64)}
	entries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
	setComponentTestAuthority(t, db, runID, &snapshot, entries, entries)
	run := stage.Run{ID: runID, Snapshot: snapshot}
	env := stage.Env{DB: db, Artifacts: artifacts}
	planComponentTestRun(t, env, s, run)
	items, err := s.Plan(ctx, env, run)
	if err != nil || len(items) != 1 {
		t.Fatalf("plan=%+v err=%v", items, err)
	}
	out, err := s.Process(ctx, env, run, items[0])
	if err != nil || out.Artifact == nil {
		t.Fatalf("zero-node result=%+v err=%v", out, err)
	}
	if err = s.VerifyReuse(ctx, env, run, items[0], *out.Artifact); err != nil {
		t.Fatalf("reuse zero-node result: %v", err)
	}
}

func TestComponentProcess_PublishReuseAndAdoption(t *testing.T) {
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var runID int64
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990102','running','{}') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	tree := `{"success":true,"data":[{"id":"n1","level":"Article","title":"Điều 1","content":{"content":"Điều 1<br>Nội dung"}}]}`
	bundle := headingBundle(t, tree, false)
	artifacts := artifact.Store{Root: componentTestDir(t)}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error { return os.CopyFS(dir, os.DirFS(bundle)) })
	if err != nil {
		t.Fatal(err)
	}
	fetched.Path = artifacts.Abs(fetched.Path)
	var artifactID int64
	if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch','vn:vbpl:1',$1,$2,$3,$4) RETURNING id`, fetched.InputHash, strings.Repeat("a", 64), fetched.Path, fetched.SHA256).Scan(&artifactID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES ($1,'fetch','vn:vbpl:1','done',0,$2,$3,$4)`, runID, artifactID, fetched.InputHash, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("b", 64)
	registration := func(key string) string {
		return "- key: '" + key + "'\n  number: '1'\n  id: a\n  file_sha256: '" + hash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hash + "'\n  body_extract_sha256: '" + hash + "'\n"
	}
	registry := registration("vn:vbpl:1") + registration("vn:vbpl:2")
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	s := New()
	snapshot := stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":0}}`), ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHashV2(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	snapshot.Recipes = map[string]string{"extract": s.Recipe(snapshot), "fetch": strings.Repeat("a", 64)}
	entries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
	setComponentTestAuthority(t, db, runID, &snapshot, entries, entries)
	run := stage.Run{ID: runID, Snapshot: snapshot}
	env := stage.Env{DB: db, Artifacts: artifacts}
	planComponentTestRun(t, env, s, run)
	items, err := s.Plan(ctx, env, run)
	if err != nil || len(items) != 2 {
		t.Fatalf("plan=%+v err=%v", items, err)
	}
	var presentArtifact, absentArtifact artifact.Result
	for _, item := range items {
		out, processErr := s.Process(ctx, env, run, item)
		if processErr != nil || out.Artifact == nil {
			t.Fatalf("process %s: %+v %v", item.Key, out, processErr)
		}
		if item.Key == "vn:vbpl:1" {
			presentArtifact = *out.Artifact
		} else {
			absentArtifact = *out.Artifact
		}
		if err = s.VerifyReuse(ctx, env, run, item, *out.Artifact); err != nil {
			t.Fatalf("reuse %s: %v", item.Key, err)
		}
		resolution, resolveErr := s.Resolve(ctx, env, run, item, *out.Artifact)
		if resolveErr != nil || len(resolution.Gaps) != 1 || resolution.Gaps[0].Kind != "appendix_registration_stale" {
			t.Fatalf("report %s: %+v %v", item.Key, resolution, resolveErr)
		}
		adopted, adoptErr := s.Process(ctx, env, run, item)
		if adoptErr != nil || adopted.Artifact == nil || !adopted.Artifact.Adopted {
			t.Fatalf("adopt %s: %+v %v", item.Key, adopted, adoptErr)
		}
	}
	encodedSnapshot, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, runID, encodedSnapshot); err != nil {
		t.Fatal(err)
	}
	planned, err := stage.PlanStage(ctx, env, s, stage.StageInput{RunID: runID, Stage: "extract"}, snapshot.Recipes)
	if err != nil || len(planned.Batches) != 1 {
		t.Fatalf("stage plan=%+v err=%v", planned, err)
	}
	batch, err := stage.RunBatch(ctx, env, s, stage.BatchInput{RunID: runID, Stage: "extract", Batch: planned.Batches[0]}, 1, stage.BatchConfig{HeartbeatEvery: time.Hour, MaxAttempts: 1}, func(...any) {})
	if err != nil || batch.Done != 2 || batch.Failed != 0 {
		t.Fatalf("stage batch=%+v err=%v", batch, err)
	}
	if _, err = db.Exec(ctx, `UPDATE run SET generation=1 WHERE id=$1`, runID); err != nil {
		t.Fatal(err)
	}
	if out, processErr := s.Process(ctx, env, run, items[0]); !errors.Is(processErr, stage.ErrSuperseded) || out.Artifact != nil {
		t.Fatalf("stale generation process: %+v %v", out, processErr)
	}
	if err = s.VerifyReuse(ctx, env, run, items[0], presentArtifact); !errors.Is(err, stage.ErrSuperseded) {
		t.Fatalf("stale generation reuse: %v", err)
	}
	if _, err = db.Exec(ctx, `UPDATE run SET generation=0 WHERE id=$1`, runID); err != nil {
		t.Fatal(err)
	}
	badItem := items[0]
	badItem.InputHash = strings.Repeat("0", 64)
	if out, processErr := s.Process(ctx, env, run, badItem); processErr == nil || out.Artifact != nil {
		t.Fatal("accepted changed planned input")
	}
	other := artifact.Store{Root: componentTestDir(t)}
	bad, err := other.Publish(ctx, "extract", items[0].InputHash, snapshot.Recipes["extract"], func(dir string) error { return os.WriteFile(filepath.Join(dir, "text.json"), []byte(`{}`), 0600) })
	if err != nil {
		t.Fatal(err)
	}
	otherEnv := stage.Env{DB: db, Artifacts: other}
	if out, processErr := s.Process(ctx, otherEnv, run, items[0]); processErr == nil || out.Artifact != nil {
		t.Fatal("adopted invalid competing artifact")
	}
	if _, err = artifact.ReadVerifiedFile(other.Abs(bad.Path), "text.json", bad.SHA256, 1024); err != nil {
		t.Fatalf("competing artifact changed: %v", err)
	}
	if _, err = db.Exec(ctx, `UPDATE artifact SET recipe_hash=$2 WHERE id=$1`, artifactID, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Plan(ctx, env, run); err == nil {
		t.Fatal("planned with foreign fetch recipe")
	}
	if out, processErr := s.Process(ctx, env, run, items[0]); processErr == nil || out.Artifact != nil {
		t.Fatal("processed foreign fetch recipe")
	}
	if err = s.VerifyReuse(ctx, env, run, items[0], presentArtifact); err == nil {
		t.Fatal("reused foreign fetch recipe")
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET recipe_hash=$2 WHERE run_id=$1 AND stage='fetch' AND item_key='vn:vbpl:1'`, runID, strings.Repeat("c", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Plan(ctx, env, run); err == nil {
		t.Fatal("accepted fetch recipe changed in both bindings")
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET recipe_hash=$2 WHERE run_id=$1 AND stage='fetch' AND item_key='vn:vbpl:1'`, runID, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE artifact SET recipe_hash=$2 WHERE id=$1`, artifactID, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	inactiveEntries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "withdrawn"}, {DocumentKey: "vn:vbpl:2", Source: "vbpl", SourceID: "2", Class: "primary", Disposition: "withdrawn"}}
	setComponentTestAuthority(t, db, runID, &snapshot, entries, inactiveEntries)
	inactiveRun := run
	if out, processErr := s.Process(ctx, env, inactiveRun, items[0]); processErr == nil || out.Artifact != nil {
		t.Fatal("processed inactive registered fetch")
	}
	if err = s.VerifyReuse(ctx, env, inactiveRun, items[0], presentArtifact); err == nil {
		t.Fatal("reused inactive registered fetch")
	}
	if out, processErr := s.Process(ctx, env, inactiveRun, items[1]); processErr != nil || out.Artifact == nil {
		t.Fatalf("inactive absent diagnostic: %+v %v", out, processErr)
	}
	setComponentTestAuthority(t, db, runID, &snapshot, entries, entries)
	if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch) VALUES ($1,'fetch','vn:vbpl:2','done',0)`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Plan(ctx, env, run); err == nil {
		t.Fatal("planned absent after invalid done fetch")
	}
	if out, processErr := s.Process(ctx, env, run, items[1]); processErr == nil || out.Artifact != nil {
		t.Fatal("processed absent after invalid done fetch")
	}
	if err = s.VerifyReuse(ctx, env, run, items[1], absentArtifact); err == nil {
		t.Fatal("reused absent after invalid done fetch")
	}
	for _, state := range []string{"pending", "failed"} {
		if _, err = db.Exec(ctx, `UPDATE run_item SET state=$2 WHERE run_id=$1 AND stage='fetch' AND item_key='vn:vbpl:2'`, runID, state); err != nil {
			t.Fatal(err)
		}
		if _, err = s.Plan(ctx, env, run); err == nil {
			t.Fatalf("planned absent with fetch %s", state)
		}
		if out, processErr := s.Process(ctx, env, run, items[1]); processErr == nil || out.Artifact != nil {
			t.Fatalf("processed absent with fetch %s", state)
		}
		if err = s.VerifyReuse(ctx, env, run, items[1], absentArtifact); err == nil {
			t.Fatalf("reused absent with fetch %s", state)
		}
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='gap' WHERE run_id=$1 AND stage='fetch' AND item_key='vn:vbpl:2'`, runID); err != nil {
		t.Fatal(err)
	}
	if out, processErr := s.Process(ctx, env, run, items[1]); processErr == nil || out.Artifact != nil {
		t.Fatal("accepted fetch gap outside frozen inventory")
	}
	if _, err = db.Exec(ctx, `DELETE FROM run_item WHERE run_id=$1 AND stage='fetch' AND item_key='vn:vbpl:2'`, runID); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(fetched.Path, "tree.json")); err != nil {
		t.Fatal(err)
	}
	out, processErr := s.Process(ctx, env, run, items[0])
	var retry *stage.RetryableError
	if processErr == nil || out.Artifact != nil || !errors.As(processErr, &retry) {
		t.Fatalf("missing committed fetch: %+v %v", out, processErr)
	}
}

func TestComponentPlan_UnionAndInputDigests(t *testing.T) {
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var runID int64
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990101','running','{}') RETURNING id`).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: componentTestDir(t)}
	fetchHashes := map[string]string{}
	for _, id := range []string{"1", "3"} {
		art, publishErr := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error {
			for name, data := range map[string]string{"tree.json": `{"success":true,"data":[{"id":"n","level":"Article","title":"Điều 1","content":{"content":"Điều 1<br>Nội dung"}}]}`, "detail.json": fmt.Sprintf(`{"data":{"id":"%s"}}`, id), "files.json": `[]`} {
				if writeErr := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); writeErr != nil {
					return writeErr
				}
			}
			return nil
		})
		if publishErr != nil {
			t.Fatal(publishErr)
		}
		key := "vn:vbpl:" + id
		fetchHashes[key] = art.SHA256
		var artifactID int64
		if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch',$1,$2,$3,$4,$5) RETURNING id`, key, art.InputHash, strings.Repeat("a", 64), art.Path, art.SHA256).Scan(&artifactID); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES ($1,'fetch',$2,'done',0,$3,$4,$5)`, runID, key, artifactID, art.InputHash, strings.Repeat("a", 64)); err != nil {
			t.Fatal(err)
		}
	}
	hashA, hashB := strings.Repeat("a", 64), strings.Repeat("b", 64)
	registration := func(key, id, fileHash string) string {
		return "- key: '" + key + "'\n  number: '1'\n  id: " + id + "\n  file_sha256: '" + fileHash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hashA + "'\n  body_extract_sha256: '" + hashA + "'\n"
	}
	registry := registration("vn:vbpl:1", "a", hashA) + registration("vn:vbpl:1", "b", hashB) + registration("vn:vbpl:2", "a", hashA)
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte(registry)))
	s := New()
	snapshot := stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":0}}`), ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registry, RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHashV2(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	snapshot.Recipes = map[string]string{"extract": s.Recipe(snapshot), "fetch": strings.Repeat("a", 64)}
	legacyData, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, runID, legacyData); err != nil {
		t.Fatal(err)
	}
	seeds := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}, {DocumentKey: "vn:vbpl:3", Source: "vbpl", SourceID: "3", Class: "primary", Disposition: "active"}}
	setComponentTestAuthority(t, db, runID, &snapshot, seeds, seeds)
	items, err := s.Plan(ctx, stage.Env{DB: db, Artifacts: artifacts}, stage.Run{ID: runID, Snapshot: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	want := []stage.Item{{Key: "vn:vbpl:1", InputHash: stage.RecipeHash("extract-components-input", "1", fetchHashes["vn:vbpl:1"], registryHash)}, {Key: "vn:vbpl:2", InputHash: stage.RecipeHash("extract-components-absent-input", "1", "vn:vbpl:2", registryHash)}, {Key: "vn:vbpl:3", InputHash: stage.RecipeHash("extract-components-input", "1", fetchHashes["vn:vbpl:3"], registryHash)}}
	if len(items) != len(want) {
		t.Fatalf("items=%+v", items)
	}
	for i := range want {
		if items[i].Key != want[i].Key || items[i].InputHash != want[i].InputHash {
			t.Fatalf("items=%+v want=%+v", items, want)
		}
	}
	duplicates := append(append([]membership.Entry{}, seeds...), seeds[0])
	setComponentTestAuthority(t, db, runID, &snapshot, seeds, duplicates)
	if _, err = s.Plan(ctx, stage.Env{DB: db, Artifacts: artifacts}, stage.Run{ID: runID, Snapshot: snapshot}); err == nil {
		t.Fatal("accepted duplicate final membership")
	}
	entries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}, {DocumentKey: "vn:vbpl:2", Source: "vbpl", SourceID: "2", Class: "primary", Disposition: "withdrawn"}, {DocumentKey: "vn:vbpl:3", Source: "vbpl", SourceID: "3", Class: "primary", Disposition: "withdrawn"}}
	setComponentTestAuthority(t, db, runID, &snapshot, seeds, entries)
	items, err = s.Plan(ctx, stage.Env{DB: db, Artifacts: artifacts}, stage.Run{ID: runID, Snapshot: snapshot})
	if err != nil || len(items) != 2 || items[0].Key != "vn:vbpl:1" || items[1].Key != "vn:vbpl:2" || items[1].InputHash != want[1].InputHash {
		t.Fatalf("eligible union=%+v err=%v", items, err)
	}
	entries[0].Disposition = "withdrawn"
	setComponentTestAuthority(t, db, runID, &snapshot, seeds, entries)
	items, err = s.Plan(ctx, stage.Env{DB: db, Artifacts: artifacts}, stage.Run{ID: runID, Snapshot: snapshot})
	if err != nil || len(items) != 2 {
		t.Fatalf("inactive plan=%+v err=%v", items, err)
	}
	authority, err := componentRunAuthority(ctx, store.New(db), stage.Run{ID: runID, Snapshot: snapshot})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := authority.MembershipIdentity("vn:vbpl:1")
	if err != nil {
		t.Fatal(err)
	}
	if items[0].InputHash != stage.ComponentInactiveInputHash("vn:vbpl:1", identity, fetchHashes["vn:vbpl:1"], registryHash) {
		t.Fatalf("inactive input=%s", items[0].InputHash)
	}
	run := stage.Run{ID: runID, Snapshot: snapshot}
	env := stage.Env{DB: db, Artifacts: artifacts}
	planComponentTestRun(t, env, s, run)
	out, err := s.Process(ctx, env, run, items[0])
	if err != nil || out.State != "gap" || out.Artifact != nil || len(out.Gaps) != 2 || out.Gaps[0].Detail != "appendix:a:inactive membership" || out.Gaps[1].Detail != "appendix:b:inactive membership" {
		t.Fatalf("inactive diagnostic=%+v err=%v", out, err)
	}
	if _, err = db.Exec(ctx, `UPDATE run SET generation=1 WHERE id=$1`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='failed',generation=0 WHERE run_id=$1 AND stage='extract' AND item_key=$2`, runID, items[0].Key); err != nil {
		t.Fatal(err)
	}
	if _, err = stage.PlanStage(ctx, env, s, stage.StageInput{RunID: runID, Generation: 1, Stage: "extract"}, snapshot.Recipes); err != nil {
		t.Fatalf("reset replan: %v", err)
	}
	entries[0].Disposition = "active"
	setComponentTestAuthority(t, db, runID, &snapshot, seeds, entries)
	if _, err = stage.PlanStage(ctx, env, s, stage.StageInput{RunID: runID, Generation: 1, Stage: "extract"}, snapshot.Recipes); err == nil {
		t.Fatal("replan changed the frozen component action")
	}
	var action, state, input string
	if err = db.QueryRow(ctx, `SELECT component_action,state,input_hash FROM run_item WHERE run_id=$1 AND stage='extract' AND item_key=$2`, runID, items[0].Key).Scan(&action, &state, &input); err != nil || action != "inactive" || state != "pending" || input != items[0].InputHash {
		t.Fatalf("planned action=%s state=%s input=%s err=%v", action, state, input, err)
	}
}
