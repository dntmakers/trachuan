//go:build integration

package membership

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/store"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func TestLegacyComponentAuthority_UsesFrozenInventory(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	var id int64
	if err = tx.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn','20990101','paused','{}') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	sourceList := []byte(`{"vbpl":{"selection_version":0}}`)
	sourceHash := fmt.Sprintf("%x", sha256.Sum256([]byte(" { \"vbpl\": {\"selection_version\":0} }\n")))
	recipe := strings.Repeat("a", 64)
	snapshot, err := json.Marshal(map[string]any{"SourceList": json.RawMessage(sourceList), "SourceListHash": sourceHash, "Recipes": map[string]string{"fetch": recipe}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, id, snapshot); err != nil {
		t.Fatal(err)
	}
	var artifactID int64
	if err = tx.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('fetch','vn:vbpl:1',$1,$1,'synthetic',$1) RETURNING id`, recipe).Scan(&artifactID); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,state,batch,artifact_id,input_hash,recipe_hash) VALUES ($1,'fetch','vn:vbpl:1','done',0,$2,$3,$3),($1,'fetch','vn:vbpl:2','gap',0,NULL,NULL,NULL)`, id, artifactID, recipe); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO gap(run_id,stage,item_key,kind,detail) VALUES ($1,'fetch','vn:vbpl:1','withdrawn','')`, id); err != nil {
		t.Fatal(err)
	}
	q := store.New(tx)
	a, err := ReadComponentAuthority(ctx, q, id, sourceList, nil, recipe)
	if err != nil {
		t.Fatal(err)
	}
	if a.Active == nil || a.Active["vn:vbpl:1"] || !a.Active["vn:vbpl:2"] || a.Active["vn:vbpl:3"] {
		t.Fatalf("wrong legacy active keys: %v", a.Active)
	}
	if _, ok := a.Inputs["vn:vbpl:1"]; !ok {
		t.Fatal("missing retained done input")
	}
	if _, ok := a.Inputs["vn:vbpl:2"]; ok {
		t.Fatal("gap supplied fetch input")
	}
	identity, err := a.MembershipIdentity("vn:vbpl:1")
	if err != nil || identity != legacyComponentHash("extract-components-legacy-membership", "1", "vn:vbpl:1", sourceHash, "expected", `["withdrawn"]`) {
		t.Fatalf("wrong identity: %s %v", identity, err)
	}
	if _, err = tx.Exec(ctx, `UPDATE run SET snapshot=jsonb_set(snapshot,'{SourceListHash}','"bad"') WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadComponentAuthority(ctx, q, id, sourceList, nil, recipe); err == nil {
		t.Fatal("accepted mismatched frozen source hash")
	}
	if _, err = tx.Exec(ctx, `UPDATE run SET snapshot=$2 WHERE id=$1`, id, snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE run_item SET state='pending' WHERE run_id=$1 AND item_key='vn:vbpl:2'`, id); err != nil {
		t.Fatal(err)
	}
	_, err = ReadComponentAuthority(ctx, q, id, sourceList, nil, recipe)
	var pending *PendingFetchError
	if !errors.As(err, &pending) || pending.Key != "vn:vbpl:2" {
		t.Fatalf("pending authority: %v", err)
	}
}
