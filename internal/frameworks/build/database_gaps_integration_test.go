//go:build integration

package build

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestDatabase_GoGapKindsInsertWithTheirClasses(t *testing.T) {
	ctx := context.Background()
	conn := frameworkDB(t)
	require.NoError(t, schema.ApplyTablesVersion(ctx, conn, buildSchemaVersion, 1024))
	steps := map[string]stepProvenance{}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
		r := stepRecipe(step)
		if step == "parse" {
			r.Parameters = steprecipe.NewParseParameters([]steprecipe.Binding{{ID: "nist-oscal-800-53", Revision: "1"}}, "").Map()
		}
		steps[step] = stepProvenance{Recipe: r, InputHash: stepInputHash(nil)}
	}
	require.NoError(t, initializeRelease(ctx, conn, "20990101", databaseInputs{steps: steps, build: buildRecipe()}))
	//nolint:misspell // Match the registry field names.
	_, err := conn.Exec(ctx, `INSERT INTO framework(id,code,name,publisher,aliases) VALUES(1,'fw-alpha','Invented','Invented','{}');
 INSERT INTO framework_version(id,framework_code,version,language,access,licence_kind,released,ordinal) VALUES
 (1,'fw-alpha','v1','en','licensed','synthetic','2099-01-01',1),
 (2,'fw-alpha','v2','en','free','public-domain','2099-01-02',2);
 UPDATE release SET versions_sealed=true;`)
	require.NoError(t, err)
	for kind, rule := range gapKinds() {
		t.Run(kind, func(t *testing.T) {
			for i, access := range []string{"licensed", "free"} {
				class, blocks, classifyErr := classifyGap(kind, access)
				require.NoError(t, classifyErr)
				require.Equal(t, rule.Class, class)
				_, insertErr := conn.Exec(ctx, `INSERT INTO quality_gap(kind,class,version_id,subject,detail,blocks) VALUES($1,$2,$3,'X.1','1',$4)`, kind, class, i+1, blocks)
				require.NoError(t, insertErr)
			}
		})
	}
	_, err = conn.Exec(ctx, `INSERT INTO quality_gap(kind,class,version_id,subject,detail,blocks) VALUES('unknown','public',1,'X.1','1',false)`)
	var violation *pgconn.PgError
	require.ErrorAs(t, err, &violation)
	require.Equal(t, "23514", violation.Code)
	require.Equal(t, "quality_gap_class_check", violation.ConstraintName)
}

type loadedGapEvaluator struct {
	fakeDatabase
	conn *pgx.Conn
}

func (e loadedGapEvaluator) Evaluate(ctx context.Context, req EvaluationRequest) (EvaluationResult, error) {
	result, err := e.fakeDatabase.Evaluate(ctx, req)
	if err != nil {
		return result, err
	}
	result.Gaps, err = ReadEvaluationGaps(ctx, e.conn)
	return result, err
}

func TestBlockedOCRGapReachesEvaluationReport(t *testing.T) {
	ctx := context.Background()
	base, d := databaseFixture(t)
	data := []byte("synthetic pdf")
	count := 1
	entry := parse.PDFParser{Revision: "1", SourceSHA: digest(data), Role: "text", Format: "pdf", OCRPages: true, Parse: func(parse.PDFInputs, string, *int) (*parse.Result, error) {
		return nil, errors.New("unexpected parser")
	}}
	version := registry.Framework{Code: "fw-alpha", Version: "v1", Access: "licensed", Parser: "invented", ParseSource: "source.pdf", ExpectedControls: &count, Files: []registry.File{{Path: "source.pdf", Role: "text", Format: "pdf", SHA256: digest(data), Size: int64(len(data))}}}
	frozen := &snapshotParseInputs{registry: &registry.Registry{ParserTable: parse.Table{"invented": entry}, Frameworks: []registry.Framework{version}}, sources: map[string][]byte{"source.pdf": data}, manifest: manifest{Recipe: recipe{Version: 3}}, ocr: &fakeCapture{gateDecisions: map[OCREditionKey]OCRGateDecision{{Code: "fw-alpha", Version: "v1"}: {}}}}
	parseDir := t.TempDir()
	require.NoError(t, parseStepWith(ctx, "", parseDir, nil, frozen))
	gaps := readRows[Gap](t, filepath.Join(parseDir, "gaps.jsonl"))
	require.Equal(t, []Gap{{Kind: "ocr_blocked", Code: "fw-alpha", Version: "v1", Count: 1}}, gaps)
	original, err := readFile(filepath.Join(base, "parse", "manifest.json"))
	require.NoError(t, err)
	var parseManifest manifest
	require.NoError(t, json.Unmarshal(original, &parseManifest))
	staging := filepath.Join(base, "parse-resealed")
	require.NoError(t, os.Mkdir(staging, 0700))
	stage := newStagedOutputs(staging)
	for name := range parseManifest.Outputs {
		path := filepath.Join(base, "parse", name)
		if name == "gaps.jsonl" {
			path = filepath.Join(parseDir, name)
		}
		contents, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		require.NoError(t, writeFile(staging, name, contents, stage))
	}
	require.NoError(t, os.RemoveAll(filepath.Join(base, "parse")))
	require.NoError(t, seal(staging, filepath.Join(base, "parse"), parseManifest.Recipe, parseManifest.Inputs, stage))
	d, err = readTestDatabaseInputs(base, parse.Default())
	require.NoError(t, err)
	require.Contains(t, d.gaps, gaps[0])
	conn := frameworkDB(t)
	require.NoError(t, loadDatabase(ctx, conn, base, "20990101", d, fakeEmbedder{}))
	out := t.TempDir()
	evalFrozen, err := readSnapshotParseInputs(base, parse.Default())
	require.NoError(t, err)
	evalFrozen.ocr = &fakeCapture{}
	evalFrozen.inspectRestored = syntheticRestoredInspector
	require.NoError(t, evaluateStep(ctx, base, out, DatabaseRequest{Rel: "20990101"}, loadedGapEvaluator{conn: conn}, evalFrozen))
	reports := readRows[EvaluationReport](t, filepath.Join(out, "report.json"))
	require.Len(t, reports, 1)
	require.Contains(t, reports[0].Gaps, GapTotal{Kind: "ocr_blocked", Class: "text", Blocks: true, Count: 1})
	require.False(t, reports[0].QualityPass)
}
