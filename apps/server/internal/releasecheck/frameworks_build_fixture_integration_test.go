//go:build integration

package releasecheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/testframeworks"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type builtFrameworks struct{ conn *pgx.Conn }

func (d builtFrameworks) Build(ctx context.Context, r build.DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	if err := load(ctx, d.conn); err != nil {
		return err
	}
	return os.WriteFile(r.DumpPath, []byte("invented build dump"), 0600)
}

func (d builtFrameworks) Evaluate(ctx context.Context, req build.EvaluationRequest) (build.EvaluationResult, error) {
	if req.InspectRestored != nil {
		if err := req.InspectRestored(ctx, d.conn); err != nil {
			return build.EvaluationResult{}, err
		}
	}
	return build.EvaluationResult{RetrievalRecipeStatus: "placeholder"}, nil
}

type builtFrameworksEmbedder struct{}

func (builtFrameworksEmbedder) Recipe() string              { return "invented-frameworks/1" }
func (builtFrameworksEmbedder) Check(context.Context) error { return nil }

func (builtFrameworksEmbedder) Build(_ context.Context, _ string, chunks []build.Chunk, _ string) (build.EmbedResult, error) {
	rows := make([]build.Vector, 0, len(chunks))
	var vectors []byte
	for _, c := range chunks {
		hash := sha256.Sum256([]byte(c.Content + " " + c.ContextPrefix))
		values := make([]float32, embedding.QueryRecipe1().Dimensions)
		values[0] = 1
		rows = append(rows, build.Vector{Ordinal: c.Ordinal, TokenCount: 4, InputSHA256: hex.EncodeToString(hash[:]), Values: values})
		for _, value := range values {
			vectors = binary.LittleEndian.AppendUint32(vectors, math.Float32bits(value))
		}
	}
	raw, err := json.Marshal(rows)
	return build.EmbedResult{Index: raw, Vectors: vectors, Rows: len(rows)}, err
}

func (e builtFrameworksEmbedder) Validate(ctx context.Context, artifact build.EmbedArtifact, key string, chunks []build.Chunk, hash string) error {
	_, err := e.Read(ctx, artifact, key, chunks, hash)
	return err
}

func (builtFrameworksEmbedder) Read(_ context.Context, artifact build.EmbedArtifact, _ string, chunks []build.Chunk, _ string) ([]build.Vector, error) {
	var rows []build.Vector
	if json.Unmarshal(artifact.Index, &rows) != nil || len(rows) != len(chunks) {
		return nil, errors.New("invalid invented index")
	}
	return rows, nil
}

func builtFrameworksSources(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	source := filepath.Join(root, "source")
	for _, dir := range []string{filepath.Join(source, "trachuan"), filepath.Join(root, "sources")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	t.Setenv("FRAMEWORKS_SOURCE_DIR", source)
	t.Setenv("FRAMEWORKS_WORK_DIR", filepath.Join(root, "work"))
	t.Setenv("TMPDIR", root)
	var registry, titles strings.Builder
	registry.WriteString("frameworks:\n")
	titles.WriteString("code,version,citation,title\n")
	for i, code := range []string{"fw-alpha", "fw-beta"} {
		access := map[bool]string{true: "free", false: "licensed"}[i == 1]
		links := ""
		if i == 1 {
			links = `,"links":[{"rel":"moved-to","href":"#a-2"}]`
		}
		data := []byte(fmt.Sprintf(`{"catalog":{"groups":[{"id":"a","title":"Invented family %s","controls":[{"id":"a-1","title":"Invented control security title","parts":[{"prose":"Invented control security safeguard."}]%s},{"id":"a-2","title":"Invented second control","parts":[{"prose":"Invented second safeguard."}]},{"id":"a-3","title":"Invented third control","parts":[{"prose":"Invented third safeguard."}]}]}]}}`, code, links))
		name := code + ".json"
		if err := os.WriteFile(filepath.Join(source, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		//nolint:misspell // Registry field names follow the schema.
		fmt.Fprintf(&registry, "  - code: %s\n    version: '1'\n    name: Invented %s\n    publisher: Invented\n    language: en\n    access: %s\n    licence_kind: public-domain\n    licence_url: https://example.invalid/license\n    released: '2099-01-01'\n    ordinal: %d\n    aliases: ['%s standard']\n    citation_scheme: oscal-catalog\n    parser: nist-oscal-800-53\n    expected_controls: 4\n    files:\n      - path: %s\n        sha256: %x\n        size: %d\n        role: catalog\n        format: oscal-json\n", code, code, access, i+1, code, name, sha256.Sum256(data), len(data))
		for _, citation := range []string{"A", "A-1", "A-2", "A-3"} {
			fmt.Fprintf(&titles, "%s,1,%s,Invented safeguard\n", code, citation)
		}
	}
	for path, text := range map[string]string{filepath.Join(root, "sources/frameworks.yaml"): registry.String(), filepath.Join(source, "trachuan/titles.csv"): titles.String()} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func frameworkBuildFixture(t *testing.T, rel string) *pgxpool.Pool {
	t.Helper()
	ctx := t.Context()
	raw := testpg.NewDatabase(t, "vector")
	if !t.Run("build", func(t *testing.T) {
		conn, err := pgx.Connect(t.Context(), raw)
		if err != nil {
			t.Fatal("connect invented build database")
		}
		builtFrameworksSources(t)
		var progress bytes.Buffer
		fixtureOptions := testframeworks.RunOptions()
		fixtureOptions.ParserTable = parse.Default()
		err = build.RunWithOptions(t.Context(), rel, &progress, builtFrameworksEmbedder{}, builtFrameworks{conn: conn}, fixtureOptions)
		_ = conn.Close(context.Background())
		if err != nil {
			t.Fatalf("build invented frameworks release: %v", err)
		}
	}) {
		t.FailNow()
	}
	pool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal("open invented build database")
	}
	t.Cleanup(pool.Close)
	seedBuiltTypedEdges(t, pool)
	return pool
}

func seedBuiltTypedEdges(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	var withinCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM control_mapping WHERE kind='within_version'`).Scan(&withinCount); err != nil || withinCount < 1 {
		t.Fatalf("expected built within_version edge: count=%d err=%v", withinCount, err)
	}
	var alphaID, betaID, maxID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'`).Scan(&alphaID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1'`).Scan(&betaID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
		t.Fatal(err)
	}
	crossID, lawID := maxID+1, maxID+2
	if _, err := pool.Exec(ctx, `INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','1','A-1','fw-beta','1','A-1','equivalent','invented-cross',$2,$3,true)`, crossID, alphaID, betaID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES($1,'control_law','fw-alpha','1','A-1','vn','vn:vbpl:1','dieu-5','related','reviewed-knowledge',$2,true)`, lawID, alphaID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES
 ($1,'cross_version','Invented licensed cross-version quote',ARRAY[$3::bigint],NULL),
 ($2,'control_law','Invented verified law quote','{}'::bigint[],NULL)`, crossID, lawID, alphaID); err != nil {
		t.Fatal(err)
	}
}
