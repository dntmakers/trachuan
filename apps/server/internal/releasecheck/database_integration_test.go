//go:build integration

package releasecheck

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/releasechanges"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type smokeTransport struct{ calls []string }

func (s *smokeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s.calls = append(s.calls, req.URL.Path)
	query := embedding.QueryRecipe1()
	var result any = embedding.Report{ProtocolVersion: 1, RecipeHash: query.Hash(), Recipe: query}
	if req.URL.Path == "/v1/embed" {
		vector := make([]float32, query.Dimensions)
		vector[0] = 1
		result = map[string]any{"recipe_hash": query.Hash(), "dimensions": query.Dimensions, "data": []any{map[string]any{"index": 0, "token_count": 4, "embedding": vector}}}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw))}, nil
}

func TestCheckDatabase_UsesReadOnlyRoleAndRealSearchAndRead(t *testing.T) {
	ctx := context.Background()
	admin, base, err := testpg.OpenAdministrator(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	reader := testpg.NewBuilder(t)
	name, runKey, err := testpg.CreateCorpus(ctx, admin, t.Name())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, admin, name, runKey) })
	base.Path = "/" + name
	db, err := pgxpool.New(ctx, base.String())
	if err != nil {
		t.Fatal("connect fixture corpus")
	}
	t.Cleanup(db.Close)
	if _, err = db.Exec(ctx, `CREATE EXTENSION vector; CREATE EXTENSION ltree;`); err != nil {
		t.Fatal(err)
	}
	if err = corpusdb.Apply(ctx, db, 1024); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	if _, err = db.Exec(ctx, `INSERT INTO document (id,country,key,number,number_norm,title,doc_type,issuer,class,source,validity_conflict,raw_issue_date,raw_eff_from,raw_eff_to,status_code,status_name,status_class,status_basis,is_current,is_consolidated,content_state,fetch_sha256,text_source,text_complete) VALUES (1,'vn','vn:synthetic','1','1','Quyền và nghĩa vụ','law','synthetic','primary','vbpl',false,'','','','','','in_force','source_status',true,false,'indexed',$1,'source_tree',true)`, hash); err != nil {
		t.Fatal(err)
	}
	query, document := embedding.QueryRecipe1(), embedding.DocumentRecipe1()
	if _, err = db.Exec(ctx, `INSERT INTO provision (id,document_id,node_id,kind,label,heading,ordinal,preorder,path,text,anchor) VALUES (1,1,'dieu-1','dieu','Điều 1','Quyền và nghĩa vụ',1,1,'law.article','Quyền và nghĩa vụ','dieu-1')`); err != nil {
		t.Fatal(err)
	}
	vector := make([]float32, query.Dimensions)
	vector[0] = 1
	vectorJSON, err := json.Marshal(vector)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO chunk (id,document_id,provision_id,ordinal,context_prefix,content,spans,input_sha256,token_count,embedding,sparse) VALUES (1,1,1,0,'','Quyền và nghĩa vụ','[]',$1,4,$2::vector,'{1:1}/1048576'::sparsevec)`, hash, string(vectorJSON)); err != nil {
		t.Fatal(err)
	}
	dense := retrieval.DenseRecipe{Version: 1, Model: query.Model, Dimensions: query.Dimensions, Query: query, QueryHash: query.Hash(), Document: document, DocumentHash: document.Hash()}
	recipe := retrieval.Recipe3()
	threshold := 0.1
	recipe.Abstention.Threshold, recipe.Abstention.CalibrationSHA256 = &threshold, hash
	stats := lexical.StatsSummary{Version: 1, N: 1, TotalTokens: 4, AvgDL: 4, DistinctTerms: 1, OccupiedDimensions: 1, VocabularySHA256: hash, DFSHA256: hash}
	marshal := func(v any) []byte {
		t.Helper()
		raw, marshalErr := json.Marshal(v)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		return raw
	}
	if _, err = db.Exec(ctx, `INSERT INTO release VALUES(true,'vn',$1,$2,'v1',$3,'{}',$4,$5,$6,$7,$7,$7,'{}',now())`, strings.TrimPrefix(name, "corpus_vn_"), corpusdb.SchemaVersion, marshal(dense), marshal(lexical.Recipe1()), marshal(recipe), marshal(stats), hash); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "GRANT USAGE ON SCHEMA public TO "+pgx.Identifier{reader.Role}.Sanitize()+"; GRANT SELECT ON ALL TABLES IN SCHEMA public TO "+pgx.Identifier{reader.Role}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(strings.Replace(reader.URL, "/postgres", "/"+name, 1))
	if err != nil {
		t.Fatal("parse synthetic reader configuration")
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	readOnly, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("connect synthetic reader")
	}
	t.Cleanup(readOnly.Close)
	transport := &smokeTransport{}
	client := embedding.NewClient("http://embedder", &http.Client{Transport: transport})
	previous := "20990101"
	rel := strings.TrimPrefix(name, "corpus_vn_")
	header := releasechanges.Header{Version: releasechanges.Version, Country: "vn", Release: rel, Predecessor: &previous, Baseline: true}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	written, err := corpusdb.WriteReleaseChangesStream(ctx, tx, header, func(func(releasechanges.Row) error) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	expected := &ProjectionExpected{Version: releasechanges.Version, SHA256: written.Digest, Release: rel, Previous: previous}
	projection, err := checkTarget(ctx, readOnly, name, client, expected)
	if err != nil || projection == nil || !projection.Baseline || projection.Counts["document_added"] != 0 {
		t.Fatalf("target projection: %v", err)
	}
	if len(transport.calls) != 2 || transport.calls[0] != "/v1/recipe" || transport.calls[1] != "/v1/embed" {
		t.Fatalf("smoke embedder calls: %v", transport.calls)
	}
	recipe2Stats := stats
	recipe2Stats.Version = 2
	if _, err = db.Exec(ctx, `UPDATE release SET lexical_recipe=$1, lexical_stats=$2`, marshal(lexical.Recipe2()), marshal(recipe2Stats)); err != nil {
		t.Fatal(err)
	}
	if _, err = checkTarget(ctx, readOnly, name, client, expected); err == nil || err.Error() != "target lexical recipe is not in the legacy response" {
		t.Fatalf("legacy check of lexical recipe 2: %v", err)
	}
	served, err := retrieval.Open(ctx, readOnly, embedding.Query{Client: client, RecipeHash: query.Hash(), ExpectedRecipe: &query}, retrieval.Options{Now: time.Now, Profile: "evaluation"})
	if err != nil || served.Release().LexicalRecipe != lexical.Recipe2() {
		t.Fatalf("reader refused lexical recipe 2: %v", err)
	}
	served.Retire()
	if projection, err = checkSupportedTarget(ctx, readOnly, name, client, expected); err != nil || projection == nil || !projection.Baseline {
		t.Fatalf("version-2 check of lexical recipe 2: %v", err)
	}
	unknown := lexical.Recipe2()
	unknown.Version = 3
	if _, err = db.Exec(ctx, `UPDATE release SET lexical_recipe=$1`, marshal(unknown)); err != nil {
		t.Fatal(err)
	}
	if _, err = checkSupportedTarget(ctx, readOnly, name, client, expected); err == nil || err.Error() != "target lexical recipe is not in the version-2 response" {
		t.Fatalf("version-2 check of an unknown lexical recipe: %v", err)
	}
	if _, err = db.Exec(ctx, `UPDATE release SET lexical_recipe=$1, lexical_stats=$2`, marshal(lexical.Recipe1()), marshal(stats)); err != nil {
		t.Fatal(err)
	}
	if _, err = checkTarget(ctx, readOnly, name, client, expected); err != nil {
		t.Fatalf("legacy check of lexical recipe 1: %v", err)
	}
	if _, err = checkSupportedTarget(ctx, readOnly, name, client, expected); err != nil {
		t.Fatalf("version-2 check of lexical recipe 1: %v", err)
	}
	development := func(r retrieval.Recipe) retrieval.Recipe {
		r.Abstention.Status = retrieval.StatusOldProductDevelopment
		return r
	}
	for _, tc := range []struct {
		name   string
		recipe retrieval.Recipe
		legacy bool
	}{
		{"recipe 2", retrieval.Recipe2(), true},
		{"recipe 3", retrieval.Recipe3(), true},
		{"recipe 4", retrieval.Recipe4(), true},
		{"recipe 5", retrieval.Recipe5(), false},
		{"recipe 4 with the development label", development(retrieval.Recipe4()), false},
		{"recipe 5 with the development label", development(retrieval.Recipe5()), false},
	} {
		policy := tc.recipe
		policy.Abstention.Threshold, policy.Abstention.CalibrationSHA256 = &threshold, hash
		if _, err = db.Exec(ctx, `UPDATE release SET retrieval_recipe=$1`, marshal(policy)); err != nil {
			t.Fatal(err)
		}
		_, legacyErr := checkTarget(ctx, readOnly, name, client, expected)
		if tc.legacy != (legacyErr == nil) || (!tc.legacy && legacyErr.Error() != "target retrieval policy is not in the legacy response") {
			t.Fatalf("legacy check of %s: %v", tc.name, legacyErr)
		}
		if _, err = checkSupportedTarget(ctx, readOnly, name, client, expected); err != nil {
			t.Fatalf("version-2 check of %s: %v", tc.name, err)
		}
	}
	if _, err = db.Exec(ctx, `UPDATE release SET retrieval_recipe=$1`, marshal(recipe)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=8`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "REVOKE SELECT ON release_change_set, release_change FROM "+pgx.Identifier{reader.Role}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	if _, err = checkTarget(ctx, readOnly, name, client, expected); err == nil || err.Error() != "projection arguments forbidden" {
		t.Fatalf("schema 8 arguments: %v", err)
	}
	oldProjection, err := checkTarget(ctx, readOnly, name, client, nil)
	if err != nil || oldProjection != nil {
		t.Fatalf("schema 8: %v", err)
	}
	if _, err = db.Exec(ctx, `UPDATE release SET schema_version=9`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "GRANT SELECT ON release_change_set, release_change TO "+pgx.Identifier{reader.Role}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	if _, err = checkTarget(ctx, readOnly, name, client, nil); err == nil || err.Error() != "projection arguments required" {
		t.Fatalf("schema 9 arguments: %v", err)
	}
	if _, err = readOnly.Exec(ctx, `DELETE FROM document`); err == nil {
		t.Fatal("reader wrote to the corpus")
	}
	if _, err = db.Exec(ctx, `DELETE FROM chunk; DELETE FROM provision; DELETE FROM document;`); err != nil {
		t.Fatal(err)
	}
	if _, err = checkTarget(ctx, readOnly, name, client, expected); err == nil || err.Error() != "target smoke check failed" {
		t.Fatalf("smoke read accepted an empty corpus: %v", err)
	}
}
