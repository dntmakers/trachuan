package build

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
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
	d, err := readDatabaseInputs(base)
	require.NoError(t, err)
	require.Len(t, d.steps, 5)
	for step, provenance := range d.steps {
		t.Run(step, func(t *testing.T) {
			data, readErr := readFile(filepath.Join(base, step, "manifest.json"))
			require.NoError(t, readErr)
			var m manifest
			require.NoError(t, json.Unmarshal(data, &m))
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
	steps := map[string]stepProvenance{"snapshot": {Recipe: recipe{Version: 3}}, "parse": {Recipe: recipe{Version: 6}}}
	for _, version := range []int{1, 2} {
		db := &releaseRecorder{}
		require.NoError(t, initializeRelease(context.Background(), db, "20990101", version, steps))
		require.Contains(t, db.sql, "VALUES(true,'frameworks',$1,$2,")
		require.Equal(t, []any{"20990101", version}, db.args[:2])
	}
}

func TestBuildRecipe_FollowsTheAppliedSchema(t *testing.T) {
	require.Equal(t, "b0e662cdb62d18c6fa8a3568adcaa09f2934da2899f39a681efeefd1f082acce", RecipeSHA256(buildRecipe(1)))
	one, two := buildRecipe(1), buildRecipe(2)
	require.Equal(t, "build", two.Name)
	require.Equal(t, one.Version, two.Version)
	for key, value := range one.Parameters {
		switch key {
		case "schema_version":
			require.Equal(t, 2, two.Parameters[key])
		case "schema_sha256":
			hash, err := schema.SchemaSHA256(2, embedding.DocumentRecipe1().Dimensions)
			require.NoError(t, err)
			require.Equal(t, hash, two.Parameters[key])
			require.NotEqual(t, value, hash)
		default:
			require.Equal(t, value, two.Parameters[key], key)
		}
	}
	require.Len(t, two.Parameters, len(one.Parameters))
}
