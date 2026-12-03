package build

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/relate"
	"github.com/stretchr/testify/require"
)

func writeRelateArtifact(t *testing.T, recipeName string, version int, schema string, lines []string) string {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "relate")
	require.NoError(t, os.Mkdir(dir, 0700))
	var data []byte
	if len(lines) > 0 {
		data = []byte(strings.Join(lines, "\n") + "\n")
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, "edges.jsonl"), data, 0600))
	m := manifest{
		Recipe:  recipe{Name: recipeName, Version: version, Parameters: map[string]any{"schema": schema}},
		Outputs: map[string]string{"edges.jsonl": digest(data)},
	}
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600))
	return base
}

func TestReadRelateRows_AcceptsValidRecipes456(t *testing.T) {
	t.Run("recipe 4 edges/1", func(t *testing.T) {
		base := writeRelateArtifact(t, "relate", 4, "edges/1", []string{
			`{"from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"evidence":{"value":"Invented","requires":["fw:fw-alpha:v1"]}}`,
			`{"from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v2","citation":"B-2"},"relation":"related","source":"nist-csf-references","resolved":false}`,
		})
		rows, err := readRelateRows(&snapshotParseInputs{}, base)
		require.NoError(t, err)
		require.Len(t, rows, 2)
		require.Equal(t, "cross_version", rows[0].Kind)
		require.Equal(t, "", rows[0].Admission)
		require.NotNil(t, rows[0].Control)
		require.Equal(t, relate.Key{Code: "fw-beta", Version: "v1", Citation: "B-1"}, *rows[0].Control)
		require.NotNil(t, rows[0].Evidence)
		require.Equal(t, "Invented", rows[0].Evidence.Value)
		require.Equal(t, []string{"fw:fw-alpha:v1"}, rows[0].Evidence.Requires)
		require.Nil(t, rows[0].Evidence.TextSource)
		require.False(t, rows[0].Evidence.HasTextSource)
		require.Nil(t, rows[1].Evidence)
	})

	t.Run("recipe 5 edges/2", func(t *testing.T) {
		base := writeRelateArtifact(t, "relate", 5, "edges/2", []string{
			`{"kind":"within_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-alpha","version":"v1","citation":"A-2"},"relation":"moved-to","source":"nist-oscal","resolved":true,"admission":"direct"}`,
			`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"equivalent","source":"cis-v8.1-mappings","resolved":true,"admission":"reviewed_key"}`,
			`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Workbook note","requires":["fw:fw-alpha:v1"]}}`,
			`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Verified Vietnamese law quote.","requires":[]}}`,
		})
		rows, err := readRelateRows(&snapshotParseInputs{}, base)
		require.NoError(t, err)
		require.Len(t, rows, 4)
		require.Equal(t, "within_version", rows[0].Kind)
		require.Equal(t, "moved-to", rows[0].Relation)
		require.Equal(t, "reviewed_key", rows[1].Admission)
		require.NotNil(t, rows[2].Evidence)
		require.False(t, rows[2].Evidence.HasTextSource)
		require.Nil(t, rows[2].Evidence.TextSource)
		require.Equal(t, "control_law", rows[3].Kind)
		require.Nil(t, rows[3].Control)
		require.Equal(t, &relate.LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5"}, rows[3].Law)
		require.Equal(t, "reviewed_law", rows[3].Admission)
		require.Equal(t, "Verified Vietnamese law quote.", rows[3].Evidence.Value)
	})

	t.Run("recipe 6 edges/3", func(t *testing.T) {
		base := writeRelateArtifact(t, "relate", 6, "edges/3", []string{
			`{"kind":"within_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-alpha","version":"v1","citation":"A-2"},"relation":"incorporated-into","source":"nist-csf-withdrawals","resolved":true,"admission":"direct","evidence":{"value":"Vision OCR note","requires":[],"text_source":"ocr"}}`,
			`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Corrected OCR note","requires":["fw:fw-beta:v1"],"text_source":"ocr_agent_corrected"}}`,
			`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-2"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Workbook note","requires":["fw:fw-beta:v1"],"text_source":null}}`,
			`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Verified law quote.","requires":[],"text_source":null}}`,
		})
		rows, err := readRelateRows(&snapshotParseInputs{}, base)
		require.NoError(t, err)
		require.Len(t, rows, 4)
		require.True(t, rows[0].Evidence.HasTextSource)
		require.NotNil(t, rows[0].Evidence.TextSource)
		require.Equal(t, "ocr", *rows[0].Evidence.TextSource)
		require.NotNil(t, rows[1].Evidence.TextSource)
		require.Equal(t, "ocr_agent_corrected", *rows[1].Evidence.TextSource)
		require.True(t, rows[2].Evidence.HasTextSource)
		require.Nil(t, rows[2].Evidence.TextSource)
		require.True(t, rows[3].Evidence.HasTextSource)
		require.Nil(t, rows[3].Evidence.TextSource)
	})
}

func TestReadRelateRows_RejectsMismatchedRecipeAndSchema(t *testing.T) {
	for _, tc := range []struct {
		name    string
		step    string
		version int
		schema  string
	}{
		{"recipe 4 edges/2", "relate", 4, "edges/2"},
		{"recipe 4 edges/3", "relate", 4, "edges/3"},
		{"recipe 5 edges/1", "relate", 5, "edges/1"},
		{"recipe 5 edges/3", "relate", 5, "edges/3"},
		{"recipe 6 edges/1", "relate", 6, "edges/1"},
		{"recipe 6 edges/2", "relate", 6, "edges/2"},
		{"recipe 3 edges/1", "relate", 3, "edges/1"},
		{"recipe 7 edges/3", "relate", 7, "edges/3"},
		{"wrong step name", "other", 6, "edges/3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := writeRelateArtifact(t, tc.step, tc.version, tc.schema, []string{"not json"})
			_, err := readRelateRows(&snapshotParseInputs{}, base)
			require.ErrorContains(t, err, "unsupported relate recipe")
		})
	}
}

func TestReadRelateRows_RefusesInvalidArtifacts(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version int
		schema  string
		lines   []string
		wantErr string
	}{
		{
			name:    "recipe 4 unknown root key",
			version: 4,
			schema:  "edges/1",
			lines:   []string{`{"from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"extra":1}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 4 forbids text_source in evidence",
			version: 4,
			schema:  "edges/1",
			lines:   []string{`{"from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"evidence":{"value":"x","requires":[],"text_source":null}}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 4 duplicate key",
			version: 4,
			schema:  "edges/1",
			lines:   []string{`{"from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","source":"nist-olir","resolved":true}`},
			wantErr: "duplicate edge field",
		},
		{
			name:    "recipe 6 unknown root key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","extra":true}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 6 duplicate nested key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "duplicate edge field",
		},
		{
			name:    "recipe 6 missing required root field",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true}`},
			wantErr: "missing edge field",
		},
		{
			name:    "recipe 6 invalid kind",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"other","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "invalid edge kind",
		},
		{
			name:    "recipe 6 within_version with cross-version endpoints",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"within_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-oscal","resolved":true,"admission":"direct"}`},
			wantErr: "edge kind endpoint mismatch",
		},
		{
			name:    "recipe 6 cross_version with same-version endpoints",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-alpha","version":"v1","citation":"A-2"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "edge kind endpoint mismatch",
		},
		{
			name:    "recipe 6 control_law with control target",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`},
			wantErr: "edge kind endpoint mismatch",
		},
		{
			name:    "recipe 6 cross_version with law target",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "edge kind endpoint mismatch",
		},
		{
			name:    "recipe 6 within_version invalid relation",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"within_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-alpha","version":"v1","citation":"A-2"},"relation":"equivalent","source":"nist-oscal","resolved":true,"admission":"direct"}`},
			wantErr: "invalid edge relation",
		},
		{
			name:    "recipe 6 cross_version invalid relation",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"moved-to","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "invalid edge relation",
		},
		{
			name:    "recipe 6 control_law invalid relation",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"equivalent","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`},
			wantErr: "invalid edge relation",
		},
		{
			name:    "recipe 6 exact self-link",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"within_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-alpha","version":"v1","citation":"A-1"},"relation":"related","source":"nist-oscal","resolved":true,"admission":"direct"}`},
			wantErr: "self-link edge forbidden",
		},
		{
			name:    "recipe 6 normalized self-link",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"within_version","from":{"code":"fw-alpha","version":"v1","citation":"A 1"},"to":{"code":"fw-alpha","version":"v1","citation":"a1"},"relation":"related","source":"nist-oscal","resolved":false,"admission":"direct"}`},
			wantErr: "self-link edge forbidden",
		},
		{
			name:    "recipe 6 invalid admission value",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"manual"}`},
			wantErr: "invalid edge admission",
		},
		{
			name:    "recipe 6 cis source with direct admission",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"cis-v8.1-mappings","resolved":true,"admission":"direct"}`},
			wantErr: "edge admission does not fit kind or source",
		},
		{
			name:    "recipe 6 control_law with direct admission",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"direct","evidence":{"value":"Quote","requires":[],"text_source":null}}`},
			wantErr: "edge admission does not fit kind or source",
		},
		{
			name:    "recipe 6 reviewed_law with control target",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"reviewed_law"}`},
			wantErr: "edge admission does not fit kind or source",
		},
		{
			name:    "recipe 6 nist-oscal cross_version",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-oscal","resolved":true,"admission":"direct"}`},
			wantErr: "edge admission does not fit kind or source",
		},
		{
			name:    "recipe 6 unresolved control_law",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":false,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`},
			wantErr: "control_law edge must be resolved",
		},
		{
			name:    "recipe 6 evidence-less control_law",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law"}`},
			wantErr: "control_law edge requires evidence",
		},
		{
			name:    "recipe 5 forbids text_source null",
			version: 5,
			schema:  "edges/2",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":[],"text_source":null}}`},
			wantErr: "edges/2 evidence forbids text_source",
		},
		{
			name:    "recipe 6 omits text_source",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":[]}}`},
			wantErr: "edges/3 evidence requires text_source",
		},
		{
			name:    "recipe 6 invalid text_source label",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":[],"text_source":"structured"}}`},
			wantErr: "invalid evidence text_source",
		},
		{
			name:    "recipe 6 control_law non-null text_source",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":"ocr"}}`},
			wantErr: "control_law evidence text_source must be null",
		},
		{
			name:    "recipe 6 control_law non-empty requires",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":["fw:fw-alpha:v1"],"text_source":null}}`},
			wantErr: "control_law evidence requires must be empty",
		},
		{
			name:    "recipe 6 rows out of order",
			version: 6,
			schema:  "edges/3",
			lines: []string{
				`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`,
				`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			},
			wantErr: "edges out of order",
		},
		{
			name:    "recipe 6 duplicate public key",
			version: 6,
			schema:  "edges/3",
			lines: []string{
				`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
				`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			},
			wantErr: "edges out of order",
		},
		{
			name:    "recipe 5 rows out of order",
			version: 5,
			schema:  "edges/2",
			lines: []string{
				`{"kind":"cross_version","from":{"code":"fw-beta","version":"v1","citation":"B-1"},"to":{"code":"fw-alpha","version":"v1","citation":"A-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
				`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			},
			wantErr: "edges out of order",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := writeRelateArtifact(t, "relate", tc.version, tc.schema, tc.lines)
			_, err := readRelateRows(&snapshotParseInputs{}, base)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
