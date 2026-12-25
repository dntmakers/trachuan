//go:build integration && frameworksproof

package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/proofdb"
	lawbuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/proof"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/retrieval"
	"danny.vn/trachuan/internal/retrieval/lexical"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type proofQueryHook struct {
	source  retrieval.Embedder
	mu      sync.Mutex
	opens   int
	onOpen  func(int)
	failure map[string]error
}

func (q *proofQueryHook) Recipe(ctx context.Context) (embedding.Recipe, error) {
	q.mu.Lock()
	q.opens++
	opens, hook := q.opens, q.onOpen
	q.mu.Unlock()
	if hook != nil {
		hook(opens)
	}
	return q.source.Recipe(ctx)
}

func (q *proofQueryHook) Embed(ctx context.Context, text string) (embedding.Vector, error) {
	if err := q.failure[text]; err != nil {
		return embedding.Vector{}, err
	}
	return q.source.Embed(ctx, text)
}

type proofQuerySource struct {
	mu    sync.Mutex
	calls map[string]int
}

func (*proofQuerySource) Recipe(context.Context) (embedding.Recipe, error) {
	return embedding.QueryRecipe1(), nil
}

func (q *proofQuerySource) Embed(_ context.Context, text string) (embedding.Vector, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.calls[text]++
	recipe := embedding.QueryRecipe1()
	values := make([]float32, recipe.Dimensions)
	index := 0
	if text == "absent" {
		index = 1
	}
	values[index] = 1
	return embedding.Vector{Values: values, TokenCount: 1, RecipeHash: recipe.Hash()}, nil
}

type proofRoundTrip struct {
	work, id, release, runKey string
	cfg                       lawbuild.Config
	admin                     *pgx.Conn
	session                   *proofdb.Session
	source                    *proofQuerySource
	query                     *proofQueryHook
	database                  *proofDatabase
	request                   build.EvaluationRequest
	dump                      proof.Member
}

func proofPostgresTool(t *testing.T, variable, name string) string {
	t.Helper()
	path := os.Getenv(variable)
	if path == "" {
		path = name
	}
	resolved, err := exec.LookPath(path)
	require.NoError(t, err)
	return resolved
}

func newProofRoundTrip(t *testing.T) *proofRoundTrip {
	t.Helper()
	f := prepareProofRoundTrip(t)
	f.open(t)
	return f
}

func prepareProofRoundTrip(t *testing.T) *proofRoundTrip {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	id := make([]byte, 16)
	_, err := rand.Read(id)
	require.NoError(t, err)
	f := &proofRoundTrip{work: proofTestRoot(t), id: hex.EncodeToString(id), source: &proofQuerySource{calls: map[string]int{}}}
	require.NoError(t, os.MkdirAll(filepath.Join(f.work, "proof", f.id), 0700))
	builder := testpg.NewBuilder(t)
	f.admin, _, err = testpg.OpenAdministrator(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.admin.Close(context.Background()) })
	reserved, runKey, err := testpg.CreateCorpus(t.Context(), f.admin, t.Name())
	require.NoError(t, err)
	f.runKey, f.release = runKey, strings.TrimPrefix(runKey, "vn/")
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, f.admin, reserved, runKey) })
	t.Cleanup(func() {
		for _, name := range f.databases(t) {
			testpg.DropCorpusDatabase(t, f.admin, name, runKey)
		}
	})
	f.cfg = lawbuild.Config{BuilderURL: builder.URL, Template: builder.Template, TempDir: f.work,
		PgDump: proofPostgresTool(t, "CORPUS_PG_DUMP", "pg_dump"), PgRestore: proofPostgresTool(t, "CORPUS_PG_RESTORE", "pg_restore")}
	return f
}

func (f *proofRoundTrip) open(t *testing.T) {
	t.Helper()
	var err error
	f.session, err = proofdb.Acquire(t.Context(), f.work, f.id, f.cfg)
	require.NoError(t, err)
	dense, err := json.Marshal(steprecipe.Dense())
	require.NoError(t, err)
	cache, err := proof.NewPinnedQueryCache(t.Context(), dense, f.source)
	require.NoError(t, err)
	f.query = &proofQueryHook{source: cache}
	f.database = newProofDatabase(f.session, f.work, f.cfg, parse.Default(), f.query)
}

func (f *proofRoundTrip) databases(t *testing.T) []string {
	t.Helper()
	rows, err := f.admin.Query(context.Background(), `SELECT datname FROM pg_database WHERE starts_with(datname,$1) ORDER BY datname`, "frameworks_proof_"+f.id+"_")
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}

func (f *proofRoundTrip) requireClean(t *testing.T) {
	t.Helper()
	require.Empty(t, f.databases(t))
	require.Empty(t, f.database.connections)
	require.NoError(t, f.session.Close())
	entries, err := os.ReadDir(filepath.Join(f.work, "proof", f.id, "cleanup"))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "next", entries[0].Name())
}

func (f *proofRoundTrip) databaseRequest(t *testing.T) build.DatabaseRequest {
	t.Helper()
	path := f.database.dumpPath(f.release)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	return build.DatabaseRequest{WorkDir: f.work, TempDir: f.work, Rel: f.release, RunID: strings.Repeat("ab", 16), DumpPath: path,
		Runtime: map[string]string{"go": "invented", "golang.org/x/text": "invented"}}
}

func (f *proofRoundTrip) build(t *testing.T) {
	t.Helper()
	req := f.databaseRequest(t)
	require.NoError(t, f.database.Build(t.Context(), req, func(ctx context.Context, conn *pgx.Conn) error {
		return f.load(ctx, conn)
	}))
	f.sealDump(t, req)
}

func (f *proofRoundTrip) sealDump(t *testing.T, req build.DatabaseRequest) {
	t.Helper()
	require.NoError(t, os.Chmod(req.DumpPath, 0600))
	var err error
	f.dump, err = proof.BindFile(t.Context(), f.work, proofDumpKey(f.release))
	require.NoError(t, err)
	f.request.DatabaseRequest = req
	f.request.DumpSHA256 = f.dump.SHA256
}

func (f *proofRoundTrip) load(ctx context.Context, conn *pgx.Conn) error {
	if err := schema.Apply(ctx, conn, 1024); err != nil {
		return err
	}
	hash := strings.Repeat("a", 64)
	req := build.EvaluationRequest{ParserTable: parse.Default(), StepRecipes: map[string]json.RawMessage{}, RecipeHashes: map[string]string{}, InputHashes: map[string]string{}, CaseFileSHA256: hash}
	snapshotRecipe, parseRecipe := testfixture.Recipes(parse.Default())
	steps := map[string]any{"snapshot": snapshotRecipe, "parse": parseRecipe, "relate": steprecipe.Relate(4), "chunk": steprecipe.Chunk(), "embed": steprecipe.Embed()}
	for name, recipe := range steps {
		raw, err := json.Marshal(recipe)
		if err != nil {
			return err
		}
		req.StepRecipes[name], req.RecipeHashes[name], req.InputHashes[name] = raw, build.RecipeSHA256(recipe), hash
	}
	law := retrieval.Recipe3()
	req.RetrievalRecipe = map[string]any{"version": 2, "status": "measured", "dense_depth": law.DenseDepth, "lexical_depth": law.LexicalDepth, "rrf": law.RRF,
		"abstention": map[string]any{"statistic": "first-hit-best-permitted-cosine", "threshold": .5, "status": "measured", "calibration_sha256": hash},
		"source":     map[string]any{"release": "vn/20990101", "recipe_version": 3, "calibration_sha256": hash}}
	if _, err := conn.Exec(ctx, `INSERT INTO release(singleton,kind,rel,schema_version,dense_recipe,chunk_recipe,lexical_recipe,retrieval_recipe,snapshot_recipe,parse_recipe,relate_recipe,embed_recipe,snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,framework_count,version_count,control_count,built_at) VALUES(true,'frameworks',$11,$10,$1,$2,$3,$4,$5,$6,$7,$8,$9,$9,$9,$9,$9,3,4,4,now())`,
		steprecipe.Dense(), steps["chunk"], lexical.Recipe1(), req.RetrievalRecipe, steps["snapshot"], steps["parse"], steps["relate"], steps["embed"], hash, schema.SchemaVersion, f.release); err != nil {
		return err
	}
	vector := make([]float32, 1024)
	vector[0] = 1
	encoded, err := json.Marshal(vector)
	if err != nil {
		return err
	}
	statements := []string{
		`INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES($1,$2,$3,'en',$4,'invented','2099-01-01',$5)`, //nolint:misspell // Database column name.
		`INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES($1,$1,1,'A','A','control','Our title','active')`,
		`INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES($1,'Invented publisher title','Invented body','{}','{}')`,
		`INSERT INTO body_chunk(id,version_id,control_id,ordinal,content,input_sha256,token_count,embedding) VALUES($1,$1,$1,0,'needle',$2,1,$3::vector)`,
		`INSERT INTO public_chunk(id,version_id,control_id,content,input_sha256,token_count,embedding) VALUES($1,$1,$1,'public',$2,1,$3::vector)`,
		`INSERT INTO body_posting(version_id,chunk_id,token,tf) VALUES($1,$1,'needle',1)`,
		`INSERT INTO public_posting(version_id,chunk_id,token,tf) VALUES($1,$1,'public',1)`,
		`INSERT INTO source_file(id,version_id,name,role,sha256,size,licence_kind,text_source,text_complete) VALUES($1,$1,'invented','catalog',$2,1,'invented','structured',true)`, //nolint:misspell // Database column name.
	}
	if _, err = conn.Exec(ctx, `INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-alpha','Alpha','Invented','{}'),(2,'fw-beta','Beta','Invented','{}'),(3,'fw-gamma','Gamma','Invented','{}')`); err != nil {
		return err
	}
	for i, v := range []struct{ code, version, access string }{{"fw-alpha", "1", "licensed"}, {"fw-alpha", "2", "licensed"}, {"fw-beta", "1", "free"}, {"fw-gamma", "1", "licensed"}} {
		arguments := [][]any{{i + 1, v.code, v.version, v.access, i + 1}, {i + 1}, {i + 1}, {i + 1, hash, string(encoded)}, {i + 1, hash, string(encoded)}, {i + 1}, {i + 1}, {i + 1, hash}}
		for n, statement := range statements {
			if _, err = conn.Exec(ctx, statement, arguments[n]...); err != nil {
				return fmt.Errorf("load statement %d: %w", n, err)
			}
		}
		req.Controls = append(req.Controls, build.Control{Code: v.code, Version: v.version, Citation: "A"})
	}
	if _, err = conn.Exec(ctx, `UPDATE release SET versions_sealed=true; INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved) SELECT id,'cross_version',framework_code,version,'A','fw-beta','1','A','related','invented',id,3,true FROM framework_version WHERE access='licensed'`); err != nil {
		return err
	}
	req.Cases = []build.GoldenCase{
		{ID: "p", Question: "needle", Code: "fw-beta", Version: "1", Target: "fw:fw-beta:1#A", Access: "free", Adjudication: "accepted"},
		{ID: "n", Question: "absent", Negative: true, Adjudication: "accepted"},
		{ID: "u", Question: "unverified", Code: "fw-beta", Version: "1", Target: "fw:fw-beta:1#A", Access: "free", Adjudication: "unverified"},
	}
	req.Calibration = &build.CalibrationRecord{Threshold: .5}
	req.CalibrationSHA256 = hash
	f.request = req
	return nil
}
