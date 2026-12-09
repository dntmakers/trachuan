//go:build integration

package reports

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/internal/corpusdb"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5/pgxpool"
)

type numberEmbedder struct{}

func (numberEmbedder) Recipe(context.Context) (embedding.Recipe, error) {
	return embedding.QueryRecipe1(), nil
}

func (numberEmbedder) Embed(context.Context, string) (embedding.Vector, error) {
	return embedding.Vector{}, nil
}

func numberCorpus(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	db, err := pgxpool.New(ctx, testpg.NewDatabase(t, "vector", "ltree"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = corpusdb.Apply(ctx, db, embedding.QueryRecipe1().Dimensions); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a", 64)
	for id, number := range map[int]string{1: "50/2024/TT NHNN", 2: "60/2024/TT-NHNN"} {
		if _, err = db.Exec(ctx, `INSERT INTO document(id,country,key,number,number_norm,title,doc_type,issuer,class,source,validity_conflict,eff_from,raw_issue_date,raw_eff_from,raw_eff_to,status_code,status_name,status_class,status_basis,is_current,is_consolidated,content_state,fetch_sha256,text_source,text_complete) VALUES($1,'vn',$4,$2,$2,'title','law','issuer','primary','vbpl',false,'2020-01-01','','','','','','in_force','source_status',true,false,'indexed',$3,'source_tree',true)`, id, number, hash, "vn:"+strconv.Itoa(id)); err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, `INSERT INTO provision(id,document_id,node_id,kind,label,heading,ordinal,preorder,path,text,anchor) VALUES($1,$1,'dieu-1','dieu','Điều 1','',1,1,'dieu_1','Nội dung.','dieu-1')`, id); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func openNumberEngine(t *testing.T, db *pgxpool.Pool, recipe retrieval.Recipe) *retrieval.Engine {
	t.Helper()
	ctx := context.Background()
	hash := strings.Repeat("a", 64)
	threshold := 0.1
	recipe.Abstention.Threshold, recipe.Abstention.CalibrationSHA256 = &threshold, hash
	q, d := embedding.QueryRecipe1(), embedding.DocumentRecipe1()
	dense := retrieval.DenseRecipe{Version: 1, Model: q.Model, Dimensions: q.Dimensions, Query: q, QueryHash: q.Hash(), Document: d, DocumentHash: d.Hash()}
	stats := lexical.StatsSummary{Version: 1, N: 1, TotalTokens: 1, AvgDL: 1, DistinctTerms: 1, OccupiedDimensions: 1, VocabularySHA256: hash, DFSHA256: hash}
	values := make([]string, 0, 4)
	for _, value := range []any{dense, lexical.Recipe1(), recipe, stats} {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		values = append(values, string(raw))
	}
	if _, err := db.Exec(ctx, `DELETE FROM release`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO release VALUES(true,'vn','20991111',$1,'v1',$2::jsonb,'{}',$3::jsonb,$4::jsonb,$5::jsonb,$6,$6,$6,'{}',now())`, corpusdb.SchemaVersion, values[0], values[1], values[2], values[3], hash); err != nil {
		t.Fatal(err)
	}
	engine, err := retrieval.Open(ctx, db, numberEmbedder{}, retrieval.Options{Now: time.Now, Profile: "evaluation"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Retire)
	return engine
}

func TestValidate_ReportNumbersFollowTheServedNumberRule(t *testing.T) {
	db := numberCorpus(t)
	ctx := context.Background()
	values := []string{"50/2024/TT NHNN", "50/2024/TT  NHNN", "50/2024/TT NHNN", " 60 / 2024 / tt - nhnn ", "60/2024/TT  -NHNN"}
	for _, recipe := range retrieval.SupportedRecipes() {
		if recipe.Abstention.Status != retrieval.StatusProvisionalOldProduct {
			continue
		}
		engine := openNumberEngine(t, db, recipe)
		corpus := EngineCorpus{Engine: engine}
		for _, value := range values {
			read, err := engine.Read(ctx, retrieval.ReadRequest{Release: "20991111", Items: []retrieval.ReadItem{{Number: value}}})
			if err != nil {
				t.Fatal(err)
			}
			found := read.Items[0].Error == ""
			in := validInput("broken_citation")
			in.Handle = "vn:1#dieu-1"
			in.Suggestion = suggestion(map[string]string{"document_number": value})
			report, err := Validate(ctx, corpus, in, testNow())
			if (err == nil) != found || (found && report.Target != engine.NormalizeNumber(value)) {
				t.Errorf("recipe %d %q: read-by-number found %t, report %+v error %v", recipe.Version, value, found, report, err)
			}
			if recipe.Version != 5 && engine.NormalizeNumber(value) != retrieval.NormalizeNumber(value) {
				t.Errorf("recipe %d %q: number rule changed", recipe.Version, value)
			}
			if wantFound := recipe.Version == 5 || !strings.Contains(value, "TT  NHNN") && !strings.Contains(value, " "); found != wantFound {
				t.Errorf("recipe %d %q: found %t, want %t", recipe.Version, value, found, wantFound)
			}
		}
		missing := validInput("missing_document")
		missing.Suggestion = suggestion(map[string]string{"document_number": "1/2025/TT  NHNN"})
		if _, err := Validate(ctx, corpus, missing, testNow()); (err == nil) != (recipe.Version == 5) {
			t.Errorf("recipe %d: missing document segments: %v", recipe.Version, err)
		}
	}
}
