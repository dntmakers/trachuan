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
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestComponentPlanStage_FrozenOCRSelection(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := New()
	registryHash := fmt.Sprintf("%x", sha256.Sum256([]byte("[]")))
	snapshot := stage.Snapshot{SourceList: []byte(`{"vbpl":{"selection_version":0}}`), ExtractRecordContract: stage.ExtractRecordComponentsV2, DOCXAppendices: &stage.DOCXAppendixDeclaration{RegistryYAML: "[]", RegistrySHA256: registryHash, BodyRecipeSHA256: s.BodyRecipeHashV2(), ParserRecipeSHA256: docx.ParserRecipeSHA256}}
	snapshot.Recipes = map[string]string{"extract": s.Recipe(snapshot), "fetch": strings.Repeat("a", 64)}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var runID int64
	if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990105','running',$1) RETURNING id`, encoded).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	pdf := []byte("synthetic pdf")
	pdfHash := fmt.Sprintf("%x", sha256.Sum256(pdf))
	artifacts := artifact.Store{Root: componentTestDir(t)}
	fetched, err := artifacts.PublishContent(ctx, "fetch", strings.Repeat("a", 64), func(dir string) error {
		if mkdirErr := os.Mkdir(filepath.Join(dir, "files"), 0700); mkdirErr != nil {
			return mkdirErr
		}
		for name, data := range map[string][]byte{"tree.json": []byte(`{"success":true,"data":[]}`), "detail.json": []byte(`{"data":{"id":"1"}}`), "files.json": []byte(fmt.Sprintf(`[{"name":"scan.pdf","sha256":"%s","size":%d}]`, pdfHash, len(pdf))), filepath.Join("files", pdfHash): pdf} {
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
	entries := []membership.Entry{{DocumentKey: "vn:vbpl:1", Source: "vbpl", SourceID: "1", Class: "primary", Disposition: "active"}}
	setComponentTestAuthority(t, db, runID, &snapshot, entries, entries)
	planned, err := stage.PlanStage(ctx, stage.Env{DB: db, Artifacts: artifacts}, s, stage.StageInput{RunID: runID, Stage: "extract"}, snapshot.Recipes)
	if err != nil || len(planned.Batches) != 1 {
		t.Fatalf("plan=%+v err=%v", planned, err)
	}
	var count int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM run_ocr_selection WHERE run_id=$1 AND item_key='vn:vbpl:1'`, runID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("frozen selections=%d err=%v", count, err)
	}
}
