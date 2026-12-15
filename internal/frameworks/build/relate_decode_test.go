package build

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"github.com/stretchr/testify/require"
)

func writeRawRelateArtifact(t *testing.T, recipeName string, version int, schema string, data []byte) string {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "relate")
	require.NoError(t, os.Mkdir(dir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "edges.jsonl"), data, 0600))
	r := steprecipe.Relate(version)
	r.Name = recipeName
	r.Version = version
	if r.Parameters == nil {
		r.Parameters = map[string]any{}
	}
	r.Parameters["schema"] = schema
	m := manifest{
		Recipe:  r,
		Outputs: map[string]string{"edges.jsonl": digest(data)},
	}
	raw, err := json.Marshal(m)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0600))
	return base
}

func writeRelateArtifact(t *testing.T, recipeName string, version int, schema string, lines []string) string {
	t.Helper()
	var data []byte
	if len(lines) > 0 {
		data = []byte(strings.Join(lines, "\n") + "\n")
	}
	return writeRawRelateArtifact(t, recipeName, version, schema, data)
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

	for _, tc := range []struct {
		name    string
		version int
		schema  string
	}{
		{"empty recipe 4", 4, "edges/1"},
		{"empty recipe 5", 5, "edges/2"},
		{"empty recipe 6", 6, "edges/3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := writeRawRelateArtifact(t, "relate", tc.version, tc.schema, nil)
			rows, err := readRelateRows(&snapshotParseInputs{}, base)
			require.NoError(t, err)
			require.Empty(t, rows)
		})
	}
}

func TestReadRelateRows_RecipeFourLineHandling(t *testing.T) {
	v1Line1 := `{"from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true}`
	v1Line2 := `{"from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v1","citation":"B-2"},"relation":"related","source":"nist-olir","resolved":false}`
	multiLine := "{\n  \"from\": {\"code\": \"fw-alpha\", \"version\": \"v1\", \"citation\": \"A-1\"},\n  \"to\": {\"code\": \"fw-beta\", \"version\": \"v1\", \"citation\": \"B-1\"},\n  \"relation\": \"related\",\n  \"source\": \"nist-olir\",\n  \"resolved\": true\n}"

	for _, tc := range []struct {
		name      string
		data      string
		wantCount int
	}{
		{"whitespace only", " \t\n\r\n ", 0},
		{"missing final newline", v1Line1, 1},
		{"blank lines and surrounding whitespace", "\n  " + v1Line1 + " \r\n\n\t" + v1Line2 + "  ", 2},
		{"multi-line object", multiLine, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := writeRawRelateArtifact(t, "relate", 4, "edges/1", []byte(tc.data))
			rows, err := readRelateRows(&snapshotParseInputs{}, base)
			require.NoError(t, err)
			require.Len(t, rows, tc.wantCount)
		})
	}
}

func TestReadRelateRows_RejectsMismatchedRecipeAndSchema(t *testing.T) {
	validV1 := `{"from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true}`
	validV2 := `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`
	validV3 := `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":[],"text_source":null}}`

	for _, tc := range []struct {
		name    string
		step    string
		version int
		schema  string
		line    string
	}{
		{"recipe 4 edges/2", "relate", 4, "edges/2", validV2},
		{"recipe 4 edges/3", "relate", 4, "edges/3", validV3},
		{"recipe 5 edges/1", "relate", 5, "edges/1", validV1},
		{"recipe 5 edges/3", "relate", 5, "edges/3", validV3},
		{"recipe 6 edges/1", "relate", 6, "edges/1", validV1},
		{"recipe 6 edges/2", "relate", 6, "edges/2", validV2},
		{"recipe 3 edges/1", "relate", 3, "edges/1", validV1},
		{"recipe 7 edges/3", "relate", 7, "edges/3", validV3},
		{"wrong step name", "other", 6, "edges/3", validV3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := writeRelateArtifact(t, tc.step, tc.version, tc.schema, []string{tc.line})
			_, err := readRelateRows(&snapshotParseInputs{}, base)
			require.ErrorContains(t, err, "unsupported relate recipe")
		})
	}
}

func TestReadRelateRows_RefusesInvalidLines(t *testing.T) {
	v2Line1 := `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`
	v2Line2 := `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v1","citation":"B-2"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`
	v3Line1 := `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":[],"text_source":null}}`
	v3Line2 := `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-2"},"to":{"code":"fw-beta","version":"v1","citation":"B-2"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":[],"text_source":null}}`

	for _, r := range []struct {
		name    string
		version int
		schema  string
		line1   string
		line2   string
	}{
		{"recipe 5", 5, "edges/2", v2Line1, v2Line2},
		{"recipe 6", 6, "edges/3", v3Line1, v3Line2},
	} {
		for _, tc := range []struct {
			name    string
			data    string
			wantErr string
		}{
			{"missing final newline single line", r.line1, "edges artifact missing final newline"},
			{"missing final newline multiple lines", r.line1 + "\n" + r.line2, "edges artifact missing final newline"},
			{"only newline", "\n", "empty edge line"},
			{"trailing empty line", r.line1 + "\n\n", "empty edge line"},
			{"interior empty line", r.line1 + "\n\n" + r.line2 + "\n", "empty edge line"},
			{"whitespace-only line", "   \n", "empty edge line"},
			{"interior whitespace-only line", r.line1 + "\n \t \n" + r.line2 + "\n", "empty edge line"},
			{"leading space", " " + r.line1 + "\n", "edge line has surrounding whitespace"},
			{"leading tab", "\t" + r.line1 + "\n", "edge line has surrounding whitespace"},
			{"trailing space", r.line1 + " \n", "edge line has surrounding whitespace"},
			{"trailing carriage return", r.line1 + "\r\n", "edge line has surrounding whitespace"},
		} {
			t.Run(r.name+" "+tc.name, func(t *testing.T) {
				base := writeRawRelateArtifact(t, "relate", r.version, r.schema, []byte(tc.data))
				_, err := readRelateRows(&snapshotParseInputs{}, base)
				require.ErrorContains(t, err, tc.wantErr)
			})
		}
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
		{
			name:    "recipe 5 reviewed_key with evidence",
			version: 5,
			schema:  "edges/2",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"equivalent","source":"cis-v8.1-mappings","resolved":true,"admission":"reviewed_key","evidence":{"value":"Note","requires":[]}}`},
			wantErr: "reviewed_key edge must not carry evidence",
		},
		{
			name:    "recipe 6 reviewed_key with evidence",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"equivalent","source":"cis-v8.1-mappings","resolved":true,"admission":"reviewed_key","evidence":{"value":"Note","requires":[],"text_source":null}}`},
			wantErr: "reviewed_key edge must not carry evidence",
		},
		{
			name:    "recipe 6 reviewed_key with null evidence",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"equivalent","source":"cis-v8.1-mappings","resolved":true,"admission":"reviewed_key","evidence":null}`},
			wantErr: "reviewed_key edge must not carry evidence",
		},
		{
			name:    "recipe 6 invalid from control key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"FW-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "invalid control key",
		},
		{
			name:    "recipe 6 invalid to control key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":""},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "invalid control key",
		},
		{
			name:    "recipe 6 invalid law key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":"bad~anchor"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`},
			wantErr: "invalid law key",
		},
		{
			name:    "recipe 6 invalid law key country prefix mismatch",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"th:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`},
			wantErr: "invalid law key",
		},
		{
			name:    "recipe 6 empty evidence value",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"","requires":[],"text_source":null}}`},
			wantErr: "empty edge evidence",
		},
		{
			name:    "recipe 5 empty evidence value",
			version: 5,
			schema:  "edges/2",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"","requires":[]}}`},
			wantErr: "empty edge evidence",
		},
		{
			name:    "recipe 6 case-folded row key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"Kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 6 case-folded from endpoint key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"Code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 6 case-folded to control endpoint key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","Citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 6 case-folded to law endpoint key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","Anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 6 case-folded evidence key",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"Value":"Note","requires":[],"text_source":null}}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 6 trailing object on line",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"} {}`},
			wantErr: "trailing data after edge JSON",
		},
		{
			name:    "recipe 6 trailing token on line",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"} 1`},
			wantErr: "trailing data after edge JSON",
		},
		{
			name:    "recipe 6 trailing non-JSON text on line",
			version: 6,
			schema:  "edges/3",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"} extra`},
			wantErr: "trailing data after edge JSON",
		},
		{
			name:    "recipe 5 trailing object on line",
			version: 5,
			schema:  "edges/2",
			lines:   []string{`{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"} {}`},
			wantErr: "trailing data after edge JSON",
		},
		{
			name:    "recipe 4 case-folded row key",
			version: 4,
			schema:  "edges/1",
			lines:   []string{`{"From":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 4 case-folded endpoint key",
			version: 4,
			schema:  "edges/1",
			lines:   []string{`{"from":{"Code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true}`},
			wantErr: "unknown edge field",
		},
		{
			name:    "recipe 4 case-folded evidence key",
			version: 4,
			schema:  "edges/1",
			lines:   []string{`{"from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"evidence":{"Value":"Note","requires":[]}}`},
			wantErr: "unknown edge field",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := writeRelateArtifact(t, "relate", tc.version, tc.schema, tc.lines)
			_, err := readRelateRows(&snapshotParseInputs{}, base)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestReadRelateRows_RefusesWrongFieldTypes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		line    string
		wantErr string
	}{
		{
			name:    "root not object",
			line:    `[]`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "kind",
			line:    `{"kind":123,"from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "from",
			line:    `{"kind":"cross_version","from":"fw-alpha:v1:A-1","to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "from.code",
			line:    `{"kind":"cross_version","from":{"code":123,"version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "from.version",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":1,"citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "from.citation",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":1},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "to",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":"fw-beta:v1:B-1","relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "to.code",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":123,"version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "to.version",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":1,"citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "to.citation",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":1},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "to.country",
			line:    `{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":123,"key":"vn:vbpl:1","anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "to.key",
			line:    `{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":123,"anchor":"dieu-5"},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "to.anchor",
			line:    `{"kind":"control_law","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"country":"vn","key":"vn:vbpl:1","anchor":123},"relation":"related","source":"reviewed-knowledge","resolved":true,"admission":"reviewed_law","evidence":{"value":"Quote","requires":[],"text_source":null}}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "relation",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":true,"source":"nist-olir","resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "source",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":123,"resolved":true,"admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "resolved",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":"true","admission":"direct"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "admission",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":123}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "evidence string",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":"Note"}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "evidence null",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":null}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "evidence.value",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":123,"requires":[],"text_source":null}}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "evidence.requires",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":"fw:fw-alpha:v1","text_source":null}}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "evidence.requires element",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":[123],"text_source":null}}`,
			wantErr: "invalid edge JSON",
		},
		{
			name:    "evidence.text_source",
			line:    `{"kind":"cross_version","from":{"code":"fw-alpha","version":"v1","citation":"A-1"},"to":{"code":"fw-beta","version":"v1","citation":"B-1"},"relation":"related","source":"nist-olir","resolved":true,"admission":"direct","evidence":{"value":"Note","requires":[],"text_source":123}}`,
			wantErr: "invalid evidence text_source",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := writeRelateArtifact(t, "relate", 6, "edges/3", []string{tc.line})
			_, err := readRelateRows(&snapshotParseInputs{}, base)
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
