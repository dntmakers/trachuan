package build

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func TestStepInputHash_CanonicalMap(t *testing.T) {
	a, b := "first", "second"
	for _, inputs := range []map[string]*string{
		{"b": &b, "optional": nil, "a": &a},
		{"a": &a, "b": &b, "optional": nil},
	} {
		require.Equal(t, digest([]byte(`{"a":"first","b":"second","optional":null}`)), stepInputHash(inputs))
	}
	require.Equal(t, "44136fa355b3678a1146ad16f7e8649e94fb4fc21fe77e8310c060f61caaff8a", stepInputHash(map[string]*string{}))
	require.Equal(t, stepInputHash(map[string]*string{}), stepInputHash(nil))
	require.NotEqual(t, stepInputHash(map[string]*string{"optional": nil}), stepInputHash(map[string]*string{}))
}

func TestDatabaseInputs_ReadsStepRecipesAndInputHashes(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")
	d, err := readTestDatabaseInputs(base, parse.Default())
	require.NoError(t, err)
	require.Len(t, d.steps, 5)
	for step, provenance := range d.steps {
		t.Run(step, func(t *testing.T) {
			data, readErr := readFile(filepath.Join(base, step, "manifest.json"))
			require.NoError(t, readErr)
			var m manifest
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.UseNumber()
			require.NoError(t, decoder.Decode(&m))
			require.Equal(t, m.Recipe, provenance.Recipe)
			canonical, marshalErr := json.Marshal(m.Inputs)
			require.NoError(t, marshalErr)
			require.Equal(t, digest(canonical), provenance.InputHash)
		})
	}
}

func TestWritableRecipePair(t *testing.T) {
	for _, tc := range []struct {
		snapshot, parse int
		valid           bool
	}{{2, 5, true}, {3, 6, true}, {2, 6, false}, {3, 5, false}} {
		steps := map[string]stepProvenance{"snapshot": {Recipe: recipe{Version: tc.snapshot}}, "parse": {Recipe: recipe{Version: tc.parse}}}
		if tc.valid {
			require.NoError(t, writableRecipePair(steps))
		} else {
			require.Error(t, writableRecipePair(steps))
		}
	}
}

func TestInitializeRelease_StoresTheAppliedSchemaVersion(t *testing.T) {
	for _, c := range steprecipe.Combinations() {
		steps := map[string]stepProvenance{"snapshot": {Recipe: recipe{Version: c.Snapshot}}, "parse": {Recipe: recipe{Version: c.Parse}}}
		db := &releaseRecorder{}
		require.NoError(t, initializeRelease(context.Background(), db, "20990101", databaseInputs{steps: steps, build: buildRecipe()}))
		require.Contains(t, db.sql, "VALUES(true,'frameworks',$1,$2,")
		require.Equal(t, []any{"20990101", c.Schema}, db.args[:2])
	}
}

func TestBuildRecipe_FollowsTheAppliedSchema(t *testing.T) {
	current := buildRecipe()
	require.Equal(t, "build", current.Name)
	require.Equal(t, 2, current.Version)
	require.Equal(t, lexicalRuntime(), current.Parameters["lexical_runtime"])
	require.Equal(t, buildSchemaVersion, current.Parameters["schema_version"])
	hashThree, err := schema.SchemaSHA256(buildSchemaVersion, embedding.DocumentRecipe1().Dimensions)
	require.NoError(t, err)
	require.Equal(t, hashThree, current.Parameters["schema_sha256"])
	const hashOne = "fd1def7ada68f465bf4e319cd03dd0769f51613d1b8807d2d532ee5cd93fea15"
	require.NotEqual(t, hashOne, hashThree)
	previous := buildRecipe()
	previous.Parameters["schema_version"] = 1
	previous.Parameters["schema_sha256"] = hashOne
	previous.Parameters["lexical_runtime"] = map[string]string{"go": "go1.27.0", "golang.org/x/text": "v0.0.0"}
	require.Equal(t, "f54e86ffa55b5d4fc58f65ea2324d5d0f394b4f36c88d38b7b3f7965ca8783dd", RecipeSHA256(previous))
	current.Parameters["lexical_runtime"] = map[string]string{"go": "go1.27.0", "golang.org/x/text": "v0.0.0"}
	require.NotEqual(t, RecipeSHA256(previous), RecipeSHA256(current))
}
