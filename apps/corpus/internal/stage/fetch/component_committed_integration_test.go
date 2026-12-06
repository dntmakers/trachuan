//go:build integration

package fetch

import (
	"context"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/stage"
	"danny.vn/trachuan/apps/corpus/internal/testdb"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestCommittedExtractAuthority_CurrentRun(t *testing.T) {
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hash := strings.Repeat("a", 64)
	var run1, run2, artifact int64
	for i, rel := range []string{"20990101_1", "20990101_2"} {
		var id int64
		if err = db.QueryRow(ctx, `INSERT INTO run(country,rel,state,snapshot) VALUES ('vn',$1,'running','{}') RETURNING id`, rel).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			run1 = id
		} else {
			run2 = id
		}
	}
	if err = db.QueryRow(ctx, `INSERT INTO artifact(stage,item_key,input_hash,recipe_hash,path,sha256) VALUES ('extract','vn:vbpl:1',$1,$1,'extract/path',$1) RETURNING id`, hash).Scan(&artifact); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO run_item(run_id,stage,item_key,input_hash,recipe_hash,state,batch,artifact_id) VALUES ($1,'extract','vn:vbpl:1',$2,$2,'done',0,$3)`, run1, hash, artifact); err != nil {
		t.Fatal(err)
	}
	if _, err = committedExtractAuthority(ctx, db, run1, "vn:vbpl:1", hash, hash); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		run         int64
		key, digest string
	}{{run2, "vn:vbpl:1", hash}, {run1, "vn:vbpl:2", hash}, {run1, "vn:vbpl:1", strings.Repeat("b", 64)}} {
		if _, err = committedExtractAuthority(ctx, db, tc.run, tc.key, tc.digest, hash); err == nil {
			t.Fatalf("accepted %+v", tc)
		}
	}
	if _, err = db.Exec(ctx, `UPDATE run_item SET state='pending' WHERE run_id=$1 AND stage='extract'`, run1); err != nil {
		t.Fatal(err)
	}
	if _, err = committedExtractAuthority(ctx, db, run1, "vn:vbpl:1", hash, hash); err == nil {
		t.Fatal("accepted uncommitted item")
	}
	_, err = ReadCommittedComponent(ctx, stage.Env{DB: db}, stage.Run{ID: run1}, "vn:vbpl:1", hash)
	if err == nil {
		t.Fatal("reader accepted uncommitted item")
	}
}
