//go:build integration

package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type dumpingDatabase struct{ conn *pgx.Conn }

func (db dumpingDatabase) Build(ctx context.Context, req DatabaseRequest, load func(context.Context, *pgx.Conn) error) error {
	if err := load(ctx, db.conn); err != nil {
		return err
	}
	config := db.conn.Config()
	cmd := exec.CommandContext(ctx, pgClient("pg_dump", "CORPUS_PG_DUMP"), "-h", config.Host, "-p", strconv.Itoa(int(config.Port)), "-U", config.User,
		"-Fc", "-Z", "zstd:1", "--no-owner", "--no-privileges", "--no-comments", "--file", req.DumpPath, config.Database)
	cmd.Env = append(os.Environ(), "PGPASSWORD="+config.Password, "PGOPTIONS=", "PGCONNECT_TIMEOUT=5")
	return cmd.Run()
}

func pgClient(program, env string) string {
	if path := os.Getenv(env); path != "" {
		return path
	}
	return program
}

const signerDumpScript = `import sys
sys.path.insert(0,sys.argv[1])
from decimal import Decimal
from frameworks_dump import check_dump
from frameworks_recipes import parse
try:
    check_dump(sys.argv[2], int(sys.argv[3]), parse(sys.stdin.buffer.read(), parse_float=Decimal))
    print('ok')
except ValueError as error:
    print(error)
`

func signerSchemas(t *testing.T, deploy string) []int {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c",
		"import sys,json\nsys.path.insert(0,sys.argv[1])\nfrom frameworks_dump import FACTS\nprint(json.dumps(sorted(FACTS)))", deploy).Output()
	require.NoError(t, err)
	var versions []int
	require.NoError(t, json.Unmarshal(output, &versions))
	return versions
}

func signerVerdict(t *testing.T, deploy string, built, signed int) string {
	t.Helper()
	switch {
	case !slices.Contains(signerSchemas(t, deploy), signed):
		return "unsupported frameworks schema version"
	case built != signed:
		return "frameworks dump schema differs from release schema version"
	}
	return "ok"
}

func signerDumpCheck(t *testing.T, deploy, dump string, version int, retrieval map[string]any) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c", signerDumpScript, deploy, dump, strconv.Itoa(version))
	raw, err := json.Marshal(retrieval)
	require.NoError(t, err)
	cmd.Stdin = bytes.NewReader(raw)
	cmd.Env = append(os.Environ(), "CORPUS_PG_RESTORE="+pgClient("pg_restore", "CORPUS_PG_RESTORE"))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	require.NoError(t, err, "%.400s", stderr.String())
	return strings.TrimSpace(string(output))
}

func TestCorrectedOCRBuild_WritesTheAppliedSchemaAndSigns(t *testing.T) {
	deploy, err := filepath.Abs(filepath.Join("..", "..", "..", "deploy", "github"))
	require.NoError(t, err)
	for _, tc := range []struct {
		name     string
		decision OCRGateDecision
		source   string
		pair     recipePair
	}{
		{"Vision", OCRGateDecision{Admitted: true, Pages: []string{"vision", ""}}, "ocr", recipePair{}},
		{"corrected", OCRGateDecision{Admitted: true, Corrected: true, Pages: []string{"corrected", ""}}, "ocr_agent_corrected", recipePair{}},
		{"corrected before text blocks", OCRGateDecision{Admitted: true, Corrected: true, Pages: []string{"corrected", ""}}, "ocr_agent_corrected", recipePair{4, 7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			base, source, _, opts, _ := correctedOCRRun(t, tc.decision)
			opts.recipePair = tc.pair
			built := buildSchemaVersion
			if tc.pair != (recipePair{}) {
				built = steprecipe.ReleaseSchema(tc.pair.parse)
			}
			_, opener := inventedCalibration(t)
			conn := frameworkDB(t)
			request := DatabaseRequest{RunID: "invented", WorkDir: os.Getenv("FRAMEWORKS_WORK_DIR"), Rel: "20990101"}
			for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed", "build"} {
				require.NoError(t, testRunStep(ctx, base, step, request, source, &bytes.Buffer{}, fakeEmbedder{}, dumpingDatabase{conn: conn}, opts, opener), step)
			}
			var rowVersion int
			var constraint string
			require.NoError(t, conn.QueryRow(ctx, `SELECT r.schema_version,pg_get_constraintdef(c.oid) FROM release r,pg_constraint c
 WHERE c.conname='release_schema_version_check' AND c.conrelid='release'::regclass`).Scan(&rowVersion, &constraint))
			require.Equal(t, built, rowVersion)
			require.Equal(t, "CHECK ((schema_version = "+strconv.Itoa(built)+"))", constraint)
			require.NoError(t, schema.CheckSchema(ctx, conn, built))
			var sources []string
			require.NoError(t, conn.QueryRow(ctx, `SELECT array_agg(s.text_source ORDER BY s.id) FROM source_file s JOIN framework_version v ON v.id=s.version_id
 WHERE v.framework_code='fw-alpha'`).Scan(&sources))
			require.Equal(t, []string{tc.source}, sources)
			raw, err := os.ReadFile(filepath.Join(base, "build", "build.json"))
			require.NoError(t, err)
			var m buildManifest
			require.NoError(t, json.Unmarshal(raw, &m))
			hash, err := schema.SchemaSHA256(built, embedding.DocumentRecipe1().Dimensions)
			require.NoError(t, err)
			require.EqualValues(t, built, m.Recipe.Parameters["schema_version"])
			require.Equal(t, hash, m.Recipe.Parameters["schema_sha256"])
			dump := filepath.Join(base, "build", "frameworks.dump")
			for _, version := range schema.SupportedSchemaVersions() {
				require.Equal(t, signerVerdict(t, deploy, built, version), signerDumpCheck(t, deploy, dump, version, m.RetrievalRecipe), "signed as schema %d", version)
			}
			m.RetrievalRecipe["dense_depth"] = 49
			if slices.Contains(signerSchemas(t, deploy), built) {
				require.Contains(t, signerDumpCheck(t, deploy, dump, built, m.RetrievalRecipe), "dump retrieval recipe")
			}
		})
	}
}

func TestDatabase_EvidenceKeepsNullProvenance(t *testing.T) {
	base, d := databaseFixture(t)
	d.textSources = map[string]string{"fw-alpha:v1": "ocr_agent_corrected", "fw-beta:v1": "structured"}
	ctx := context.Background()
	conn := frameworkDB(t)
	require.NoError(t, loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{}))
	var version, rows, unlabeled int
	require.NoError(t, conn.QueryRow(ctx, `SELECT schema_version FROM release`).Scan(&version))
	require.Equal(t, buildSchemaVersion, version)
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*),count(*) FILTER (WHERE e.text_source IS NULL) FROM mapping_evidence e JOIN control_mapping m ON m.id=e.mapping_id
 WHERE m.from_code='fw-alpha' AND m.from_version='v1' AND m.from_citation='A-2' AND m.to_code='fw-beta' AND m.to_version='v1' AND m.to_citation='A-2'
 AND e.evidence='Invented licensed evidence'`).Scan(&rows, &unlabeled))
	require.Equal(t, 1, rows)
	require.Equal(t, 1, unlabeled)
	var labeled int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*) FROM mapping_evidence WHERE text_source IS NOT NULL`).Scan(&labeled))
	require.Zero(t, labeled)
}

func TestDatabase_StructuredBuildWritesTypedMappings(t *testing.T) {
	base, d := databaseFixture(t)
	ctx := context.Background()
	conn := frameworkDB(t)
	require.NoError(t, loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{}))
	var version int
	require.NoError(t, conn.QueryRow(ctx, `SELECT schema_version FROM release`).Scan(&version))
	require.Equal(t, buildSchemaVersion, version)
	require.NoError(t, schema.CheckSchema(ctx, conn, buildSchemaVersion))
	var total, typedControl, nullLaw int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*),
 count(*) FILTER (WHERE kind='cross_version'),
 count(*) FILTER (WHERE law_country IS NULL AND law_document_key IS NULL AND law_anchor IS NULL)
 FROM control_mapping`).Scan(&total, &typedControl, &nullLaw))
	require.Equal(t, len(d.edges), total)
	require.Equal(t, total, typedControl)
	require.Equal(t, total, nullLaw)
	var evTotal, evTyped, evNullSource int
	require.NoError(t, conn.QueryRow(ctx, `SELECT count(*),
 count(*) FILTER (WHERE kind='cross_version'),
 count(*) FILTER (WHERE text_source IS NULL)
 FROM mapping_evidence`).Scan(&evTotal, &evTyped, &evNullSource))
	require.Equal(t, 1, evTotal)
	require.Equal(t, 1, evTyped)
	require.Equal(t, 1, evNullSource)
}
