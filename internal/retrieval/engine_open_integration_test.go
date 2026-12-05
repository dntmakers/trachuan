//go:build integration

package retrieval

import (
	"context"
	"errors"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type closeBeforeDimensions struct {
	fakeEmbedder
	pool *pgxpool.Pool
}

func (e *closeBeforeDimensions) Recipe(ctx context.Context) (embedding.Recipe, error) {
	e.pool.Close()
	return e.fakeEmbedder.Recipe(ctx)
}

func TestOpen_DatabaseDisappearsBetweenMetadataAndDimensions(t *testing.T) {
	db, _, _ := fixture(t)
	_, err := Open(context.Background(), db, &closeBeforeDimensions{pool: db}, fixtureOptions())
	if !errors.Is(err, ErrReleaseGone) || err.Error() != "read embedding dimensions failed" {
		t.Fatal("opening lost the disappearance between its queries", err)
	}
}

type taxonomyLoadTrace struct {
	loads int
}

func (trace *taxonomyLoadTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.Contains(data.SQL, "FROM taxonomy_node ORDER BY id") {
		trace.loads++
	}
	return ctx
}

func (*taxonomyLoadTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestOpen_LoadsTaxonomyOnceAndSchemaFourSkipsIt(t *testing.T) {
	trace := &taxonomyLoadTrace{}
	db, engine, embedder := fixtureWithTrace(t, trace)
	ctx := context.Background()
	_, err := db.Exec(ctx, `INSERT INTO taxonomy_node(id,country,parent_id,level,code,name,description,origin,status,path,ordinal,provision_count,document_count) VALUES
	 (1,'vn',NULL,1,'1','Root','','phapdien','active','n1',1,1,1),
	 (2,'vn',1,2,'1.1','Family','','phapdien','active','n1.n2',1,1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	trace.loads = 0
	draftRelease := engine.Release()
	draftRelease.RetrievalRecipe.Abstention.Threshold = nil
	draftRelease.RetrievalRecipe.Abstention.CalibrationSHA256 = ""
	opened, err := OpenDraft(ctx, db, embedder, draftRelease, fixtureOptions())
	if err != nil {
		t.Fatal(err)
	}
	if trace.loads != 1 || len(opened.taxonomyAncestors["1.1"]) != 2 {
		t.Fatalf("draft open loads=%d ancestors=%v", trace.loads, opened.taxonomyAncestors)
	}
	trace.loads = 0
	opened, err = Open(ctx, db, embedder, fixtureOptions())
	if err != nil || trace.loads != 1 || len(opened.taxonomyAncestors["1.1"]) != 2 {
		t.Fatalf("open loads=%d ancestors=%v error=%v", trace.loads, opened.taxonomyAncestors, err)
	}
	trace.loads = 0
	for range 2 {
		if _, err = opened.Search(ctx, Request{Query: "ngân hàng", Mode: "exact", Nodes: []string{"1.1"}}); err != nil {
			t.Fatal(err)
		}
	}
	if trace.loads != 0 {
		t.Fatalf("search reloaded taxonomy %d times", trace.loads)
	}
	if _, err = db.Exec(ctx, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check;
	 UPDATE release SET schema_version=4;
	 ALTER TABLE taxonomy_node DROP COLUMN ordinal,DROP COLUMN provision_count,DROP COLUMN document_count`); err != nil {
		t.Fatal(err)
	}
	trace.loads = 0
	legacy, err := Open(ctx, db, embedder, fixtureOptions())
	if err != nil || trace.loads != 0 || len(legacy.taxonomyAncestors) != 0 {
		t.Fatalf("schema four open loads=%d ancestors=%v error=%v", trace.loads, legacy.taxonomyAncestors, err)
	}
}
