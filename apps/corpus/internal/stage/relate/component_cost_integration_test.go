//go:build integration

package relate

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
	"danny.vn/trachuan/apps/corpus/internal/stage/chunk"
	"danny.vn/trachuan/apps/corpus/internal/stage/membership"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"danny.vn/trachuan/internal/releasechanges"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5/pgxpool"
)

type consumerItem struct {
	key, fetchSHA, extractSHA string
}

type consumerFixture struct {
	env   stage.Env
	run   stage.Run
	items []consumerItem
}

func newConsumerFixture(t *testing.T, db *pgxpool.Pool, n int, planned bool) consumerFixture {
	t.Helper()
	ctx := context.Background()
	hash := strings.Repeat("a", 64)
	registry := fmt.Sprintf("%x", sha256.Sum256([]byte("[]")))
	snapshot := stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":1},"central_issuers":{"NHNN":"NHNN"}}`), SourceListHash: hash, ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: "[]", RegistrySHA256: registry, BodyRecipeSHA256: hash, ParserRecipeSHA256: docx.ParserRecipeSHA256}, Recipes: map[string]string{"extract": hash, "fetch": hash}}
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
	f := consumerFixture{env: stage.Env{DB: db, Artifacts: artifacts}, run: stage.Run{ID: runID, Generation: generation, Snapshot: snapshot}}
	var entries []membership.Entry
	var closeItems []membership.FetchCloseItem
	for i := 1; i <= n; i++ {
		id := fmt.Sprint(i)
		key := "vn:vbpl:" + id
		fetched, publishErr := artifacts.PublishContent(ctx, "fetch", fmt.Sprintf("%x", sha256.Sum256([]byte("fetch-"+id))), func(dir string) error {
			for name, data := range map[string]string{"detail.json": fmt.Sprintf(`{"data":{"id":"%s","docNum":"%s","references":[{"referenceType":"10","targetDocument":{"id":"42","docNum":"19/2018/TT-NHNN"}}]}}`, id, id), "files.json": `[]`, "diagram.json": `{"data":{"references":[]}}`} {
				if writeErr := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); writeErr != nil {
					return writeErr
				}
			}
			return nil
		})
		if publishErr != nil {
			t.Fatal(publishErr)
		}
		nodes := []any{map[string]any{"node_id": "n1", "parent_node_id": nil, "kind": "dieu", "label": "Article", "heading": "", "ordinal": 1, "path": "dieu-1", "text": "Điều 1. Bãi bỏ Điều 5 của Thông tư 19/2018/TT-NHNN."}}
		detector := map[string]any{"version": 1, "ocr_check": map[string]any{"state": "not_selected"}, "tree_transcription": map[string]any{"state": "no_pair"}}
		body := map[string]any{"version": 1, "key": key, "recipe_sha256": hash, "inputs": map[string]any{"members": []any{}, "candidates": []any{}, "ocr": nil, "waiver": nil, "mismatch": nil}, "text_source": "source_tree", "text_complete": true, "provisions": nodes, "locators": map[string]string{"n1": "loc"}, "gaps": []any{}, "detector_inputs": detector}
		encoded, marshalErr := json.Marshal(body)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		canonical, canonicalErr := releasechanges.CanonicalPayload(encoded)
		if canonicalErr != nil {
			t.Fatal(canonicalErr)
		}
		bodyHash := fmt.Sprintf("%x", sha256.Sum256([]byte(canonical)))
		text := map[string]any{"text_source": "source_tree", "selected_text_source": "source_tree", "text_complete": true, "detector_inputs": detector, "components": map[string]any{"body": map[string]any{"text_source": "source_tree", "text_complete": true, "recipe_sha256": hash, "extract_sha256": bodyHash, "gap_kinds": []any{}}, "appendices": []any{}, "provisions": map[string]any{"n1": map[string]any{"component": "body", "text_source": "source_tree", "locator": "loc"}}}}
		textBytes, _ := json.Marshal(text)
		nodeBytes, _ := json.Marshal(nodes)
		input := stage.ComponentPresentInputHash(fetched.SHA256, registry)
		extracted, publishErr := artifacts.Publish(ctx, "extract", input, hash, func(dir string) error {
			for name, data := range map[string][]byte{"body.json": []byte(canonical), "text.json": textBytes, "provisions.json": nodeBytes, "report.json": []byte(`[]`)} {
				if writeErr := os.WriteFile(filepath.Join(dir, name), data, 0600); writeErr != nil {
					return writeErr
				}
			}
			return nil
		})
		if publishErr != nil {
			t.Fatal(publishErr)
		}
		for _, a := range []struct{ name, in, path, sum string }{{"fetch", fetched.InputHash, fetched.Path, fetched.SHA256}, {"extract", input, extracted.Path, extracted.SHA256}} {
			var artifactID int64
			if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, a.name, key, a.in, hash, a.path, a.sum).Scan(&artifactID); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES($1,$2,$3,'done',0,$4,$5,$6)`, runID, a.name, key, artifactID, a.in, hash); err != nil {
				t.Fatal(err)
			}
		}
		entries = append(entries, membership.Entry{DocumentKey: key, Source: "vbpl", SourceID: id, Class: "primary", Disposition: "active"})
		closeItems = append(closeItems, membership.FetchCloseItem{Key: key, State: "done", SHA256: &fetched.SHA256})
		f.items = append(f.items, consumerItem{key: key, fetchSHA: fetched.SHA256, extractSHA: extracted.SHA256})
	}
	q := store.New(db)
	for _, p := range []membership.Phase{membership.Seeds, membership.Final} {
		if err = membership.PublishPhase(ctx, q, runID, p, entries); err != nil {
			t.Fatal(err)
		}
	}
	origin, err := membership.ReadPhase(ctx, q, runID, membership.Seeds)
	if err != nil {
		t.Fatal(err)
	}
	closeHash, err := membership.FetchCloseInputHash(origin.Hash, closeItems)
	if err != nil {
		t.Fatal(err)
	}
	if count, closeErr := q.SetFetchCloseInputHash(ctx, store.SetFetchCloseInputHashParams{RunID: runID, FetchCloseInputHash: &closeHash}); closeErr != nil || count != 1 {
		t.Fatalf("close=%d err=%v", count, closeErr)
	}
	if planned {
		authority, readErr := membership.ReadComponentAuthority(ctx, q, runID, snapshot.SourceList, snapshot.Stages, hash)
		if readErr != nil {
			t.Fatal(readErr)
		}
		for _, it := range f.items {
			component, itemErr := authority.Item(it.key)
			if itemErr != nil {
				t.Fatal(itemErr)
			}
			if _, err = db.Exec(ctx, `UPDATE run_item SET component_action=$3,component_scope_hash=$4,component_fetch_sha256=$5 WHERE run_id=$1 AND stage='extract' AND item_key=$2`, runID, it.key, component.Action, component.Scope, component.Input.Sha256); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, planner := range []stage.Stage{chunk.New(), New()} {
		if _, err = stage.PlanStage(testwait.Context(t, ctx), f.env, planner, stage.StageInput{RunID: runID, Generation: generation, Stage: planner.Name()}, nil); err != nil {
			t.Fatalf("%s PlanStage: %v", planner.Name(), err)
		}
	}
	return f
}

func TestComponentConsumers_AuthorityCostPerItemIsConstant(t *testing.T) {
	ctx := context.Background()
	totals := map[string]map[int]int{"chunk": {}, "relate": {}}
	for _, n := range []int{2, 4, 6} {
		t.Run(fmt.Sprintf("items_%d", n), func(t *testing.T) {
			db, counter := testdb.OpenCounted(t)
			f := newConsumerFixture(t, db, n, true)
			for _, consumer := range []string{"chunk", "relate"} {
				counter.Reset()
				for _, it := range f.items {
					var err error
					if consumer == "chunk" {
						_, err = chunk.New().Process(ctx, f.env, f.run, stage.Item{Key: it.key, InputHash: stage.RecipeHash("chunk-input", "1", it.key, it.fetchSHA, it.extractSHA)})
					} else {
						_, err = New().Process(ctx, f.env, f.run, stage.Item{Key: it.key, InputHash: PairInputHash(it.fetchSHA, it.extractSHA)})
					}
					if err != nil {
						t.Fatalf("%s %s: %v", consumer, it.key, err)
					}
				}
				if reads := counter.Count("ListComponentFetchInventory"); reads != 0 {
					t.Fatalf("%s inventory reads=%d", consumer, reads)
				}
				if reads := counter.Count("final_snapshot"); reads != 0 {
					t.Fatalf("%s snapshot reads=%d", consumer, reads)
				}
				totals[consumer][n] = counter.Total()
			}
		})
	}
	for consumer, byN := range totals {
		if byN[4]-byN[2] != byN[6]-byN[4] || byN[4] <= byN[2] {
			t.Fatalf("%s queries are not linear in run size: %v", consumer, byN)
		}
	}
}
