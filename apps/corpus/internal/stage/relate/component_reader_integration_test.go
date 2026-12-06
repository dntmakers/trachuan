//go:build integration

package relate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"danny.vn/trachuan/apps/corpus/internal/docx"
	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/stage/chunk"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/releasechanges"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestComponentConsumers_CommittedInputs(t *testing.T) {
	for _, revision := range []string{stage.ExtractRecordComponents, stage.ExtractRecordComponentsV2} {
		for _, selection := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s/selection-%d", revision, selection), func(t *testing.T) { testComponentConsumers(t, revision, selection) })
		}
	}
}

func testComponentConsumers(t *testing.T, revision string, selection int) {
	t.Helper()
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const key = "vn:vbpl:1"
	hash := strings.Repeat("a", 64)
	nodes := []any{map[string]any{"node_id": "n1", "parent_node_id": nil, "kind": "dieu", "label": "Article", "heading": "", "ordinal": 1, "path": "dieu-1", "text": "Điều 1. Bãi bỏ Điều 5 của Thông tư 19/2018/TT-NHNN."}}
	detector := map[string]any{"version": 1, "ocr_check": map[string]any{"state": "not_selected"}, "tree_transcription": map[string]any{"state": "no_pair"}}
	inputs := map[string]any{"members": []any{}, "candidates": []any{}, "ocr": nil, "waiver": nil, "mismatch": nil}
	body := map[string]any{"version": 1, "key": key, "recipe_sha256": hash, "inputs": inputs, "text_source": "source_tree", "text_complete": true, "provisions": nodes, "locators": map[string]string{"n1": "loc"}, "gaps": []any{}, "detector_inputs": detector}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := releasechanges.CanonicalPayload(encoded)
	if err != nil {
		t.Fatal(err)
	}
	bodyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))
	appendix := syntheticAppendix(t)
	appendixHash := fmt.Sprintf("%x", sha256.Sum256(appendix))
	registryYAML := "- key: 'vn:vbpl:1'\n  number: '1'\n  id: a\n  file_sha256: '" + appendixHash + "'\n  title: Appendix\n  reviewed: '2099-01-01'\n  body_recipe_sha256: '" + hash + "'\n  body_extract_sha256: '" + bodyHash + "'\n"
	registry := fmt.Sprintf("%x", sha256.Sum256([]byte(registryYAML)))
	snapshot := stage.Snapshot{SourceList: []byte(fmt.Sprintf(`{"vbpl":{"selection_version":%d},"central_issuers":{"NHNN":"NHNN"}}`, selection)), SourceListHash: hash, ExtractRecordContract: revision, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: registryYAML, RegistrySHA256: registry, BodyRecipeSHA256: hash, ParserRecipeSHA256: docx.ParserRecipeSHA256}, Recipes: map[string]string{"extract": hash, "fetch": hash}}
	snapshot.Recipes["chunk"] = chunk.New().Recipe(snapshot)
	snapshot.Recipes["relate"] = New().Recipe(snapshot)
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var runID int64
	var generation int
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES('vn','20990108_1','running',$1) RETURNING id,generation`, raw).Scan(&runID, &generation); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	artifacts := artifact.Store{Root: root}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("b", 64), func(dir string) error {
		files := fmt.Sprintf(`[{"name":"appendix.docx","sha256":%q,"size":%d}]`, appendixHash, len(appendix))
		for name, data := range map[string]string{"detail.json": `{"data":{"id":"1","docNum":"1","references":[{"referenceType":"10","targetDocument":{"id":"42","docNum":"19/2018/TT-NHNN"}}]}}`, "files.json": files, "diagram.json": `{"data":{"references":[]}}`} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); writeErr != nil {
				return writeErr
			}
		}
		if mkdirErr := os.Mkdir(filepath.Join(dir, "files"), 0700); mkdirErr != nil {
			return mkdirErr
		}
		return os.WriteFile(filepath.Join(dir, "files", appendixHash), appendix, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	text := map[string]any{"text_source": "source_tree", "text_complete": true, "detector_inputs": detector, "components": map[string]any{"body": map[string]any{"text_source": "source_tree", "text_complete": true, "recipe_sha256": hash, "extract_sha256": bodyHash, "gap_kinds": []any{}}, "appendices": []any{}, "provisions": map[string]any{"n1": map[string]any{"component": "body", "text_source": "source_tree", "locator": "loc"}}}}
	units, err := docx.ReadAppendix(ctx, bytes.NewReader(appendix), int64(len(appendix)), "a", "Appendix", appendixHash)
	if err != nil {
		t.Fatal(err)
	}
	components := text["components"].(map[string]any)
	components["appendices"] = []any{map[string]any{"id": "a", "file_sha256": appendixHash, "parser_recipe_sha256": docx.ParserRecipeSHA256, "state": "served", "text_complete": true, "unit_count": len(units)}}
	metadata := components["provisions"].(map[string]any)
	for i, unit := range units {
		ordinal := i
		if i == 0 {
			ordinal = 2
		}
		var parent any
		if unit.ParentID != "" {
			parent = unit.ParentID
		}
		nodes = append(nodes, map[string]any{"node_id": unit.ID, "parent_node_id": parent, "kind": "other", "label": unit.Label, "heading": unit.Heading, "ordinal": ordinal, "path": unit.Anchor, "text": unit.Text})
		entry := map[string]any{"component": "a", "text_source": "docx", "locator": unit.Locator}
		if unit.Cells != nil {
			entry["cells"] = unit.Cells
		}
		metadata[unit.ID] = entry
	}
	text["text_source"] = "mixed"
	if revision == stage.ExtractRecordComponentsV2 {
		text["selected_text_source"] = "source_tree"
	}
	textBytes, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	nodeBytes, err := json.Marshal(nodes)
	if err != nil {
		t.Fatal(err)
	}
	input := stage.ComponentPresentInputHash(fetched.SHA256, registry)
	extracted, err := artifacts.Publish(ctx, "extract", input, hash, func(dir string) error {
		for name, data := range map[string][]byte{"body.json": []byte(canonical), "text.json": textBytes, "provisions.json": nodeBytes, "report.json": []byte(`[]`)} {
			if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
				return writeErr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct{ name, in, recipe, path, hash string }{{"fetch", fetched.InputHash, hash, fetched.Path, fetched.SHA256}, {"extract", input, hash, extracted.Path, extracted.SHA256}} {
		var id int64
		if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, a.name, key, a.in, a.recipe, a.path, a.hash).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES($1,$2,$3,'done',0,$4,$5,$6)`, runID, a.name, key, id, a.in, a.recipe); err != nil {
			t.Fatal(err)
		}
	}
	q := store.New(db)
	entries := []membership.Entry{{DocumentKey: key, Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
	for _, p := range []membership.Phase{membership.Seeds, membership.Final} {
		if err = membership.PublishPhase(ctx, q, runID, p, entries); err != nil {
			t.Fatal(err)
		}
	}
	origin, err := membership.ReadPhase(ctx, q, runID, membership.Seeds)
	if err != nil {
		t.Fatal(err)
	}
	closeHash, err := membership.FetchCloseInputHash(origin.Hash, []membership.FetchCloseItem{{Key: key, State: "done", SHA256: &fetched.SHA256}})
	if err != nil {
		t.Fatal(err)
	}
	count, err := q.SetFetchCloseInputHash(ctx, store.SetFetchCloseInputHashParams{RunID: runID, FetchCloseInputHash: &closeHash})
	if err != nil || count != 1 {
		t.Fatalf("close=%d err=%v", count, err)
	}
	if revision == stage.ExtractRecordComponentsV2 {
		authority, readErr := membership.ReadComponentAuthority(ctx, q, runID, snapshot.SourceList, snapshot.Stages, hash)
		if readErr != nil {
			t.Fatal(readErr)
		}
		component, itemErr := authority.Item(key)
		if itemErr != nil {
			t.Fatal(itemErr)
		}
		if _, err = db.Exec(ctx, `UPDATE run_item SET component_action=$3,component_scope_hash=$4,component_fetch_sha256=$5 WHERE run_id=$1 AND stage='extract' AND item_key=$2`, runID, key, component.Action, component.Scope, component.Input.Sha256); err != nil {
			t.Fatal(err)
		}
	}
	env := stage.Env{DB: db, Artifacts: artifacts}
	run := stage.Run{ID: runID, Generation: generation, Snapshot: snapshot}
	for _, planner := range []stage.Stage{chunk.New(), New()} {
		planned, planErr := stage.PlanStage(testwait.Context(t, ctx), env, planner, stage.StageInput{RunID: runID, Generation: generation, Stage: planner.Name()}, nil)
		if planErr != nil || len(planned.Batches) != 1 {
			t.Fatalf("%s PlanStage=%+v err=%v", planner.Name(), planned, planErr)
		}
	}
	chunkItem := stage.Item{Key: key, InputHash: stage.RecipeHash("chunk-input", "1", key, fetched.SHA256, extracted.SHA256)}
	chunkOut, err := chunk.New().Process(ctx, env, run, chunkItem)
	if err != nil {
		t.Fatalf("chunk: %v", err)
	}
	chunkBytes, err := artifact.ReadVerifiedFile(artifacts.Abs(chunkOut.Artifact.Path), "chunks.json", chunkOut.Artifact.SHA256, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var chunkFile chunk.File
	if err = json.Unmarshal(chunkBytes, &chunkFile); err != nil {
		t.Fatal(err)
	}
	if chunkFile.FetchSHA256 != fetched.SHA256 || chunkFile.ExtractSHA256 != extracted.SHA256 || len(chunkFile.Chunks) == 0 || !strings.Contains(chunkFile.Chunks[0].Content, "Bãi bỏ Điều 5") {
		t.Fatalf("unexpected chunks: %+v", chunkFile)
	}
	appendixFound := false
	for _, part := range chunkFile.Chunks {
		if strings.Contains(part.Content, "Synthetic appendix paragraph.") {
			appendixFound = true
		}
	}
	if !appendixFound {
		t.Fatalf("missing appendix chunk: %+v", chunkFile.Chunks)
	}
	relateItem := stage.Item{Key: key, InputHash: PairInputHash(fetched.SHA256, extracted.SHA256)}
	relateOut, err := New().Process(ctx, env, run, relateItem)
	if err != nil {
		t.Fatalf("relate: %v", err)
	}
	relationBytes, err := artifact.ReadVerifiedFile(artifacts.Abs(relateOut.Artifact.Path), "relations.json", relateOut.Artifact.SHA256, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var relationRows []relation
	if err = json.Unmarshal(relationBytes, &relationRows); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range relationRows {
		if row.Method == "text_rule/1" && row.SourceNodeID != nil && *row.SourceNodeID == "n1" && row.TargetVBPLID == "42" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing synthetic text relation: %+v", relationRows)
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='gap', artifact_id=NULL WHERE run_id=$1 AND stage='extract'`, runID); err != nil {
		t.Fatal(err)
	}
	metadataOut, err := New().Process(ctx, env, run, stage.Item{Key: key, InputHash: PairInputHash(fetched.SHA256, "-")})
	if err != nil {
		t.Fatalf("eligible metadata-only relate: %v", err)
	}
	metadataBytes, err := artifact.ReadVerifiedFile(artifacts.Abs(metadataOut.Artifact.Path), "relations.json", metadataOut.Artifact.SHA256, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var metadataRows []relation
	if err = json.Unmarshal(metadataBytes, &metadataRows); err != nil || len(metadataRows) != 1 || metadataRows[0].TargetVBPLID != "42" {
		t.Fatalf("metadata relations=%+v err=%v", metadataRows, err)
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='done', artifact_id=(SELECT id FROM artifact WHERE stage='extract' AND sha256=$2) WHERE run_id=$1 AND stage='extract'`, runID, extracted.SHA256); err != nil {
		t.Fatal(err)
	}
	wrongRun := run
	wrongRun.ID++
	if _, err = chunk.New().Process(ctx, env, wrongRun, chunkItem); err == nil {
		t.Fatal("chunk accepted cross-run extract")
	}
	if _, err = New().Process(ctx, env, wrongRun, relateItem); err == nil {
		t.Fatal("relate accepted cross-run extract")
	}
	wrongChunk := chunkItem
	wrongChunk.Key = "vn:vbpl:2"
	if _, err = chunk.New().Process(ctx, env, run, wrongChunk); err == nil {
		t.Fatal("chunk accepted wrong key")
	}
	wrongRelate := relateItem
	wrongRelate.Key = "vn:vbpl:2"
	if _, err = New().Process(ctx, env, run, wrongRelate); err == nil {
		t.Fatal("relate accepted wrong key")
	}
	wrongChunk = chunkItem
	wrongChunk.InputHash = strings.Repeat("f", 64)
	if _, err = chunk.New().Process(ctx, env, run, wrongChunk); err == nil {
		t.Fatal("chunk accepted wrong input hash")
	}
	wrongRelate = relateItem
	wrongRelate.InputHash = strings.Repeat("f", 64)
	if _, err = New().Process(ctx, env, run, wrongRelate); err == nil {
		t.Fatal("relate accepted wrong input hash")
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='pending' WHERE run_id=$1 AND stage='fetch'`, runID); err != nil {
		t.Fatal(err)
	}
	var retryable *stage.RetryableError
	if _, err = chunk.New().Process(ctx, env, run, chunkItem); !errors.As(err, &retryable) {
		t.Fatalf("chunk pending fetch not retryable: %v", err)
	}
	retryable = nil
	if _, err = New().Process(ctx, env, run, relateItem); !errors.As(err, &retryable) {
		t.Fatalf("relate pending fetch not retryable: %v", err)
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='done' WHERE run_id=$1 AND stage='fetch'`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='pending' WHERE run_id=$1 AND stage='extract'`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err = chunk.New().Process(ctx, env, run, chunkItem); err == nil {
		t.Fatal("chunk accepted pending extract")
	}
	if _, err = New().Process(ctx, env, run, relateItem); err == nil {
		t.Fatal("relate accepted pending extract")
	}
	{
		if _, err = db.Exec(ctx, `UPDATE run_item SET state='done' WHERE run_id=$1 AND stage='extract'`, runID); err != nil {
			t.Fatal(err)
		}
		if selection == 0 {
			if _, err = db.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES($1,'fetch',$2,'withdrawn','')`, runID, key); err != nil {
				t.Fatal(err)
			}
		} else {
			if err = membership.ClearPhase(ctx, q, runID, membership.Final); err != nil {
				t.Fatal(err)
			}
			inactive := []membership.Entry{{DocumentKey: key, Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "withdrawn"}}
			if err = membership.PublishPhase(ctx, q, runID, membership.Final, inactive); err != nil {
				t.Fatal(err)
			}
			count, err = q.SetFetchCloseInputHash(ctx, store.SetFetchCloseInputHashParams{RunID: runID, FetchCloseInputHash: &closeHash})
			if err != nil || count != 1 {
				t.Fatalf("restore close=%d err=%v", count, err)
			}
		}
		planned, planErr := New().Plan(ctx, env, run)
		if planErr != nil || len(planned) != 0 {
			t.Fatalf("relate planned excluded key: %+v %v", planned, planErr)
		}
		chunkPlanned, planErr := chunk.New().Plan(ctx, env, run)
		if planErr != nil || len(chunkPlanned) != 0 {
			t.Fatalf("chunk planned excluded key: %+v %v", chunkPlanned, planErr)
		}
		if _, err = chunk.New().Process(ctx, env, run, chunkItem); err == nil {
			t.Fatal("chunk processed excluded key")
		}
		if _, err = New().Process(ctx, env, run, relateItem); err == nil {
			t.Fatal("relate processed excluded key")
		}
		if _, err = db.Exec(ctx, `UPDATE run_item SET state='gap', artifact_id=NULL WHERE run_id=$1 AND stage='extract'`, runID); err != nil {
			t.Fatal(err)
		}
		planned, planErr = New().Plan(ctx, env, run)
		if planErr != nil || len(planned) != 0 {
			t.Fatalf("relate planned excluded gap: %+v %v", planned, planErr)
		}
		if _, err = New().Process(ctx, env, run, stage.Item{Key: key, InputHash: PairInputHash(fetched.SHA256, "-")}); err == nil {
			t.Fatal("relate emitted metadata for excluded gap")
		}
	}
}
