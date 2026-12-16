//go:build integration

package lawreview

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/knowledge"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

func TestReadDocument_WithCatalogOnlySearchPath(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testpg.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	_, err = conn.Exec(ctx, `CREATE TABLE public.document(id bigint,key text,number_norm text,text_source text,text_complete boolean,status_class text,status_basis text,is_current boolean,validity_conflict boolean,eff_from date,eff_to date); INSERT INTO public.document VALUES(1,'vn:vbpl:1','1','source_tree',true,'in_force','source_status',true,false,NULL,NULL); CREATE TABLE public.coverage_gap(stage text,kind text,item_key text); CREATE TABLE public.provision(id bigint,parent_id bigint,kind text,label text,heading text,ordinal integer,preorder integer,text text,anchor text,node_id text,locator text,document_id bigint); INSERT INTO public.provision VALUES(1,NULL,'dieu','','',1,1,'A duty.','dieu-1','a',NULL,1); SET search_path=pg_catalog`)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	doc, err := readDocument(ctx, tx, "vn", "vn:vbpl:1")
	if err != nil || !doc.Present || len(doc.Nodes) != 1 {
		t.Fatalf("catalog-only search path: %+v %v", doc, err)
	}
}

func TestSnapshotReleaseQuery_BoundsRows(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testpg.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	_, err = conn.Exec(ctx, `CREATE TABLE public.release(country text,rel text,schema_version integer,dense_recipe jsonb,chunk_recipe jsonb,lexical_recipe jsonb,retrieval_recipe jsonb); INSERT INTO public.release SELECT 'vn','20990101',9,'{}','{}','{}','{}' FROM generate_series(1,20)`)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err = conn.QueryRow(ctx, `EXPLAIN (ANALYZE, FORMAT JSON) `+snapshotReleaseSQL, "vn", "20990101", 9).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var plan []struct {
		Plan struct {
			ActualRows float64 `json:"Actual Rows"`
		} `json:"Plan"`
	}
	if err = json.Unmarshal(raw, &plan); err != nil || len(plan) != 1 {
		t.Fatalf("invalid plan: %v", err)
	}
	if plan[0].Plan.ActualRows > 2 {
		t.Fatalf("query returned %g rows", plan[0].Plan.ActualRows)
	}
}

func TestSnapshot_RejectsMultipleReleaseRowsBeforeTargets(t *testing.T) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, testpg.NewDatabase(t, "vector", "ltree"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	_, err = conn.Exec(ctx, `CREATE TABLE public.release(country text,rel text,schema_version integer,dense_recipe jsonb,chunk_recipe jsonb,lexical_recipe jsonb,retrieval_recipe jsonb); INSERT INTO public.release SELECT 'vn','20990101',9,'{"a":1}'::jsonb,'{"b":2}'::jsonb,'{"c":3}'::jsonb,'{"d":4}'::jsonb FROM generate_series(1,2)`)
	if err != nil {
		t.Fatal(err)
	}
	var database string
	if err = conn.QueryRow(ctx, `SELECT current_database()`).Scan(&database); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, `REVOKE ALL ON DATABASE `+pgx.Identifier{database}.Sanitize()+` FROM PUBLIC`); err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	rows, err := conn.Query(ctx, `SELECT extname,extversion FROM pg_extension WHERE extname IN ('vector','ltree')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name, version string
		if err = rows.Scan(&name, &version); err != nil {
			t.Fatal(err)
		}
		versions[name] = version
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	r := Release{Extensions: versions, Country: "vn", Rel: "20990101", SchemaVersion: 9, Recipes: Recipes{Dense: []byte(`{"a":1}`), Chunk: []byte(`{"b":2}`), Lexical: []byte(`{"c":3}`), Retrieval: []byte(`{"d":4}`)}}
	_, err = snapshot(ctx, conn, r, []knowledge.ControlLawLink{{TargetKey: "vn:vbpl:1"}}, "1; 1259 1 TABLE public release owner\n")
	if err == nil || err.Error() != "restored release identity mismatch" {
		t.Fatalf("expected row-count refusal before reading targets: %v", err)
	}
	if _, err = conn.Exec(ctx, `DELETE FROM public.release WHERE ctid IN (SELECT ctid FROM public.release LIMIT 1)`); err != nil {
		t.Fatal(err)
	}
	bad := `{"a":1.` + strings.Repeat("0", 400) + `}`
	if _, err = conn.Exec(ctx, `UPDATE public.release SET dense_recipe=$1::jsonb`, bad); err != nil {
		t.Fatal(err)
	}
	r.Recipes.Dense = []byte(bad)
	_, err = snapshot(ctx, conn, r, nil, "1; 1259 1 TABLE public release owner\n")
	if err == nil || err.Error() != "restored release identity mismatch" {
		t.Fatalf("expected inadmissible recipe refusal: %v", err)
	}
}
