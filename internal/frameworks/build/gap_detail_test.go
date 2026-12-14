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

func TestGapDetail_ValidatesKnowledgeStaleAndOtherKinds(t *testing.T) {
	entryID := "link-001"
	for _, detail := range []string{"1:1", "1:2", "1:3", "1:4"} {
		got, err := gapDetail(Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 1, Detail: detail})
		require.NoError(t, err)
		require.Equal(t, detail, got)
	}

	got, err := gapDetail(Gap{Kind: "mapping_unresolved", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 3})
	require.NoError(t, err)
	require.Equal(t, "3", got)

	for _, tc := range []struct {
		name    string
		gap     Gap
		wantErr string
	}{
		{"knowledge_stale count 2", Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 2, Detail: "1:1"}, "knowledge_stale gap count must be 1"},
		{"knowledge_stale missing subject", Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Count: 1, Detail: "1:1"}, "knowledge_stale gap requires entry id subject"},
		{"knowledge_stale empty detail", Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 1}, "invalid knowledge_stale gap detail"},
		{"knowledge_stale reason 0", Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 1, Detail: "1:0"}, "invalid knowledge_stale gap detail"},
		{"knowledge_stale reason 5", Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 1, Detail: "1:5"}, "invalid knowledge_stale gap detail"},
		{"knowledge_stale plain count", Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 1, Detail: "1"}, "invalid knowledge_stale gap detail"},
		{"other kind non-empty detail", Gap{Kind: "mapping_dropped", Code: "fw-alpha", Version: "v1", Count: 1, Detail: "1:1"}, "unexpected gap detail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := gapDetail(tc.gap)
			require.ErrorContains(t, err, tc.wantErr)
			err = writeGaps(t.TempDir(), []Gap{tc.gap})
			require.ErrorContains(t, err, tc.wantErr)
		})
	}

	dir := t.TempDir()
	entryB := "link-002"
	require.NoError(t, writeGaps(dir, []Gap{
		{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryB, Count: 1, Detail: "1:4"},
		{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 1, Detail: "1:2"},
		{Kind: "mapping_dropped", Code: "fw-alpha", Version: "v1", Count: 2},
	}))
	rows := readRows[Gap](t, filepath.Join(dir, "gaps.jsonl"))
	require.Len(t, rows, 3)
	require.Equal(t, "1:2", rows[0].Detail)
	require.Equal(t, "1:4", rows[1].Detail)
	require.Equal(t, "", rows[2].Detail)
}

func TestReadDatabaseInputs_RefusesInvalidGapDetail(t *testing.T) {
	entryID := "link-001"
	for _, tc := range []struct {
		name    string
		gap     Gap
		wantErr string
	}{
		{"bad knowledge_stale detail", Gap{Kind: "knowledge_stale", Code: "fw-alpha", Version: "v1", Citation: &entryID, Count: 1, Detail: "1:9"}, "invalid knowledge_stale gap detail"},
		{"unexpected detail on other kind", Gap{Kind: "mapping_dropped", Code: "fw-alpha", Version: "v1", Count: 1, Detail: "1:1"}, "unexpected gap detail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := fixture(t)
			require.NoError(t, testRun(context.Background(), "20990101", &bytes.Buffer{}))
			base := filepath.Join(work, "20990101")
			encoded, err := json.Marshal(tc.gap)
			require.NoError(t, err)
			data := append(encoded, '\n')
			parseDir := filepath.Join(base, "parse")
			require.NoError(t, os.WriteFile(filepath.Join(parseDir, "gaps.jsonl"), data, 0600))
			m := readRows[manifest](t, filepath.Join(parseDir, "manifest.json"))[0]
			m.Outputs["gaps.jsonl"] = digest(data)
			raw, err := json.Marshal(m)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(parseDir, "manifest.json"), raw, 0600))
			_, err = readTestDatabaseInputs(base, parse.Default())
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
