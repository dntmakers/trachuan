//go:build integration

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/builderurl"
	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

const frameworksRecipeHashScript = `import json,sys
sys.path.insert(0,sys.argv[1])
from frameworks_recipes import decode_floats,parse,recipe_sha256
from recipe_numbers import parse_float
from frameworks_release import check_recipes
row_data=open(sys.argv[2],'rb').read()
request_data=sys.stdin.buffer.read()
row=decode_floats(row_data)
request=decode_floats(request_data)
exact_row=parse(row_data,parse_float=parse_float)
exact_request=parse(request_data,parse_float=parse_float)
hashes={name:recipe_sha256(row[name]) for name in request['columns']}
try:
    check_recipes(request['report'],row,request['build'],request['evaluate'],exact_row,exact_request['build'],exact_request['evaluate'])
    refused=''
except ValueError as error:
    refused=str(error)
print(json.dumps({'hashes':hashes,'refused':refused}))
`

type frameworksRecipeVector struct {
	SHA256 string          `json:"sha256"`
	Input  json.RawMessage `json:"value"`
}

type frameworksRecipeRequest struct {
	Columns  []string                     `json:"columns"`
	Report   map[string]map[string]string `json:"report"`
	Build    map[string]json.RawMessage   `json:"build"`
	Evaluate map[string]json.RawMessage   `json:"evaluate"`
}

type frameworksRecipeResult struct {
	Hashes  map[string]string `json:"hashes"`
	Refused string            `json:"refused"`
}

func frameworksRecipeVectors(t *testing.T, root string) map[string]frameworksRecipeVector {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "deploy/github/testdata/frameworks-recipe-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []struct {
			Name string `json:"name"`
			frameworksRecipeVector
		} `json:"vectors"`
	}
	if err = json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	vectors := map[string]frameworksRecipeVector{}
	for _, vector := range file.Vectors {
		vectors[vector.Name] = vector.frameworksRecipeVector
	}
	return vectors
}

func frameworksEdgeRecipe(t *testing.T, input json.RawMessage) string {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	value["controls"] = "\b\f\n\r\t\x01\x1f\x7f"
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func frameworksPythonHashes(t *testing.T, root, path string, request frameworksRecipeRequest) frameworksRecipeResult {
	t.Helper()
	input, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(t.Context(), "python3", "-I", "-B", "-c", frameworksRecipeHashScript, filepath.Join(root, "deploy/github"), path)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("hash release row with Python: %v: %.400s", err, bytes.TrimSpace(stderr.Bytes()))
	}
	var result frameworksRecipeResult
	if err = json.Unmarshal(output, &result); err != nil {
		t.Fatal("decode Python recipe hashes")
	}
	return result
}

func frameworksRecipeDatabase(t *testing.T) (*pgx.Conn, string, string, testfixture.RecipeSet) {
	t.Helper()
	ctx := t.Context()
	admin, base, err := testpg.OpenAdministrator(ctx)
	if err != nil {
		t.Fatal("open fixture administrator")
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	reserved, key, err := testpg.CreateCorpus(ctx, admin, t.Name())
	if err != nil {
		t.Fatal(err)
	}
	name := strings.Replace(reserved, "corpus_vn_", "frameworks_", 1)
	if !testpg.DropCorpusDatabase(t, admin, reserved, key) {
		t.Fatal("release fixture marker mismatch")
	}
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, admin, name, key) })
	if _, err = admin.Exec(ctx, "COMMENT ON DATABASE "+pgx.Identifier{name}.Sanitize()+" IS '{\"run_key\":\""+key+"\"}'"); err != nil {
		t.Fatal(err)
	}
	builder, err := builderurl.Canonical(base.String())
	if err != nil {
		t.Fatal("canonical fixture builder URL")
	}
	connConfig, err := builderurl.ConnConfig(builder)
	if err != nil {
		t.Fatal("canonical fixture connection")
	}
	connConfig.Database = name
	conn, err := pgx.ConnectConfig(ctx, connConfig)
	if err != nil {
		t.Fatal("connect invented release")
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	rel := strings.TrimPrefix(name, "frameworks_")
	_, err = conn.Exec(ctx, `CREATE EXTENSION vector`)
	require.NoError(t, err)
	require.NoError(t, schema.ApplyTables(ctx, conn, 1024))
	recipes := testfixture.RecipeFixture(t, "retrieval", 2)
	_, err = conn.Exec(ctx, `INSERT INTO release(
 singleton,kind,rel,schema_version,snapshot_recipe,parse_recipe,relate_recipe,chunk_recipe,embed_recipe,dense_recipe,lexical_recipe,retrieval_recipe,
 snapshot_input_hash,parse_input_hash,relate_input_hash,chunk_input_hash,embed_input_hash,
 framework_count,version_count,control_count,built_at,versions_sealed)
 VALUES(true,'frameworks',$9,$10,$1,$2,$3,$4,$5,$6,$7,$8,$11,$11,$11,$11,$11,1,1,7,now(),true)`,
		append(recipes.Columns(), rel, schema.SchemaVersion, strings.Repeat("a", 64))...)
	require.NoError(t, err)
	return conn, rel, builder, recipes
}

func TestFrameworksReleaseRow_RecipeHashesSurviveJSONB(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	vectors := frameworksRecipeVectors(t, root)
	ctx := t.Context()
	conn, rel, builder, recipes := frameworksRecipeDatabase(t)
	_, err = conn.Exec(ctx, `ALTER TABLE release ADD COLUMN edge_recipe jsonb, ADD COLUMN negative_zero_recipe jsonb`)
	require.NoError(t, err)
	edge := frameworksEdgeRecipe(t, vectors["encoding_edges"].Input)
	_, err = conn.Exec(ctx, `UPDATE release SET edge_recipe=$1::text::jsonb,negative_zero_recipe=$2::text::jsonb`, edge, string(vectors["negative_zero"].Input))
	require.NoError(t, err)
	work := t.TempDir()
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", builder)
	writeFrameworkSnapshotFixture(t, work, rel, "ordinary")
	bindFrameworkSnapshot(t, conn, work, rel)
	var out, stderr bytes.Buffer
	if code := Run(ctx, []string{"frameworks", "release-row", rel}, &out, &stderr); code != 0 {
		t.Fatalf("release-row failed: %s", stderr.String())
	}
	path := filepath.Join(work, rel, "release", "release.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]json.RawMessage
	if err = json.Unmarshal(data, &row); err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"edge_recipe": build.RecipeSHA256(json.RawMessage(edge)), "negative_zero_recipe": build.RecipeSHA256(map[string]any{"value": 0})}
	report := map[string]string{"build": vectors["step_build"].SHA256, "evaluate": vectors["step_evaluate"].SHA256}
	for _, step := range []string{"snapshot", "parse", "relate", "chunk", "embed"} {
		hash := vectors["step_"+step].SHA256
		if step == "snapshot" || step == "parse" || step == "embed" {
			hash = build.RecipeSHA256(recipes[step])
		}
		expected[step+"_recipe"] = hash
		report[step] = hash
	}
	if expected["negative_zero_recipe"] == vectors["negative_zero"].SHA256 {
		t.Fatal("negative zero fixture does not distinguish the round trip")
	}
	request := frameworksRecipeRequest{Report: map[string]map[string]string{"recipe_hashes": report},
		Build:    map[string]json.RawMessage{"recipe": vectors["step_build"].Input},
		Evaluate: map[string]json.RawMessage{"recipe": vectors["step_evaluate"].Input}}
	for column, want := range expected {
		request.Columns = append(request.Columns, column)
		if got := build.RecipeSHA256(row[column]); got != want {
			t.Errorf("Go hash of %s after JSONB differs", column)
		}
	}
	result := frameworksPythonHashes(t, root, path, request)
	if result.Refused != "" {
		t.Fatalf("Python recipe check refused the row: %s", result.Refused)
	}
	for column, want := range expected {
		if result.Hashes[column] != want {
			t.Errorf("Python hash of %s after JSONB differs", column)
		}
	}
	report["parse"] = strings.Repeat("0", 64)
	if result = frameworksPythonHashes(t, root, path, request); !strings.Contains(result.Refused, "parse recipe differs from report") {
		t.Fatal("Python recipe check accepted a changed report hash")
	}
}

func TestFrameworksReleaseRow_RecipeReader(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	conn, rel, builder, _ := frameworksRecipeDatabase(t)
	ctx := t.Context()
	work := t.TempDir()
	t.Setenv("FRAMEWORKS_WORK_DIR", work)
	t.Setenv("CORPUS_BUILDER_DATABASE_URL", builder)
	writeFrameworkSnapshotFixture(t, work, rel, "ordinary")
	bindFrameworkSnapshot(t, conn, work, rel)
	_, err := conn.Exec(ctx, `UPDATE release SET dense_recipe='{}',lexical_recipe='{}',retrieval_recipe='{}'`)
	require.NoError(t, err)
	var out, stderr bytes.Buffer
	if Run(ctx, []string{"frameworks", "release-row", rel}, &out, &stderr) == 0 {
		t.Error("exported empty recipes")
	}
	if _, statErr := os.Stat(filepath.Join(work, rel, "release", "release.json")); !os.IsNotExist(statErr) {
		t.Error("published invalid row")
	}
	testfixture.CheckRecipeReader(t, false, func(t *testing.T, set testfixture.RecipeSet, _ string, _ int) error {
		_, updateErr := conn.Exec(t.Context(), testfixture.UpdateRecipes, set.Columns()...)
		require.NoError(t, updateErr)
		_, readErr := releaserow.Read(t.Context(), conn, parse.Default(), releaserow.Metadata)
		return readErr
	})
}
