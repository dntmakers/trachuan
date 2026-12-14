package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"github.com/stretchr/testify/require"
)

func TestReadRelate_ResumePreservesArtifact(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	path := filepath.Join(work, "20990101", "relate", "edges.jsonl")
	manifestPath := filepath.Join(work, "20990101", "relate", "manifest.json")
	m := readRows[manifest](t, manifestPath)[0]
	require.Equal(t, 6, m.Recipe.Version)
	require.Equal(t, "edges/3", m.Recipe.Parameters["schema"])
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	afterInfo, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, info.ModTime(), afterInfo.ModTime())
	require.True(t, os.SameFile(info, afterInfo))
}

func TestDatabaseInputs_RejectsMismatchedRelateSchema(t *testing.T) {
	work := fixture(t)
	require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
	base := filepath.Join(work, "20990101")
	_, err := readTestDatabaseInputs(base, parse.Default())
	require.NoError(t, err)
	path := filepath.Join(base, "relate", "manifest.json")
	m := readRows[manifest](t, path)[0]
	m.Recipe.Parameters["schema"] = "edges/2"
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, raw, 0600))
	_, err = readTestDatabaseInputs(base, parse.Default())
	require.ErrorContains(t, err, "unsupported relate recipe")
}

func TestReadRelate_RecipeDispatch(t *testing.T) {
	v1 := []byte("{\"from\":{\"code\":\"alpha\",\"version\":\"1\",\"citation\":\"A\"},\"to\":{\"code\":\"beta\",\"version\":\"2\",\"citation\":\"B\"},\"relation\":\"related\",\"source\":\"book\",\"resolved\":true}\n")
	v2 := []byte("{\"kind\":\"cross_version\",\"from\":{\"code\":\"alpha\",\"version\":\"1\",\"citation\":\"A\"},\"to\":{\"code\":\"beta\",\"version\":\"2\",\"citation\":\"B\"},\"relation\":\"related\",\"source\":\"nist-olir\",\"resolved\":true,\"admission\":\"direct\"}\n")
	v3 := []byte("{\"kind\":\"cross_version\",\"from\":{\"code\":\"alpha\",\"version\":\"1\",\"citation\":\"A\"},\"to\":{\"code\":\"beta\",\"version\":\"2\",\"citation\":\"B\"},\"relation\":\"related\",\"source\":\"nist-olir\",\"resolved\":true,\"admission\":\"direct\",\"evidence\":{\"value\":\"Note\",\"requires\":[],\"text_source\":null}}\n")
	for _, tc := range []struct {
		name    string
		version int
		schema  string
		data    []byte
		valid   bool
	}{
		{"recipe 4", 4, "edges/1", v1, true},
		{"mismatched schema", 4, "edges/2", v2, false},
		{"recipe 5", 5, "edges/2", v2, true},
		{"recipe 6", 6, "edges/3", v3, true},
		{"unknown recipe", 99, "edges/1", v1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			dir := filepath.Join(base, "relate")
			require.NoError(t, os.Mkdir(dir, 0700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "edges.jsonl"), tc.data, 0600))
			m := manifest{Recipe: recipe{Name: "relate", Version: tc.version, Parameters: map[string]any{"schema": tc.schema}}, Outputs: map[string]string{"edges.jsonl": digest(tc.data)}}
			raw, err := json.Marshal(m)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600))
			rows, err := readRelateRows(&snapshotParseInputs{}, base)
			if !tc.valid {
				require.ErrorContains(t, err, "unsupported relate recipe")
				return
			}
			require.NoError(t, err)
			require.Len(t, rows, 1)
			require.Equal(t, "alpha", rows[0].From.Code)
			require.NotNil(t, rows[0].Control)
			require.Equal(t, "beta", rows[0].Control.Code)
		})
	}
}
