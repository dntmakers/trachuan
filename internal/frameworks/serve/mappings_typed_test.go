package serve

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMappings_EdgeJSONShapePerKindAndEnd(t *testing.T) {
	resolvedFrom := MappingEnd{Handle: "fw:fw-alpha:2#A-1", Citation: "A-1", Version: "fw:fw-alpha:2", Title: "Invented title"}
	resolvedTo := MappingEnd{Handle: "fw:fw-alpha:2#A-2", Citation: "A-2", Version: "fw:fw-alpha:2", Title: "Invented target"}
	unresolvedTo := MappingEnd{Code: "fw-delta", Citation: "X-1", Version: "1"}
	lawTo := MappingEnd{Country: "vn", Key: "vn:vbpl:invented-1", Anchor: "dieu-5", Release: "20990101"}

	for _, tc := range []struct {
		name     string
		edge     MappingEdge
		wantKind string
		fromKeys []string
		toKeys   []string
	}{
		{
			name:     "within_version resolved",
			edge:     MappingEdge{Kind: "within_version", From: resolvedFrom, To: resolvedTo, Relation: "moved-to", Source: "invented", Resolved: true},
			wantKind: "within_version",
			fromKeys: []string{"handle", "citation", "version", "title"},
			toKeys:   []string{"handle", "citation", "version", "title"},
		},
		{
			name:     "cross_version unresolved",
			edge:     MappingEdge{Kind: "cross_version", From: resolvedFrom, To: unresolvedTo, Relation: "intersects", Source: "invented", Resolved: false},
			wantKind: "cross_version",
			fromKeys: []string{"handle", "citation", "version", "title"},
			toKeys:   []string{"code", "citation", "version"},
		},
		{
			name:     "control_law",
			edge:     MappingEdge{Kind: "control_law", From: resolvedFrom, To: lawTo, Relation: "related", Source: "reviewed-knowledge", Resolved: true, Evidence: "Invented quote"},
			wantKind: "control_law",
			fromKeys: []string{"handle", "citation", "version", "title"},
			toKeys:   []string{"country", "key", "anchor", "release"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.edge)
			require.NoError(t, err)
			var decoded map[string]any
			require.NoError(t, json.Unmarshal(raw, &decoded))
			require.Equal(t, tc.wantKind, decoded["kind"])
			fromMap := decoded["from"].(map[string]any)
			toMap := decoded["to"].(map[string]any)
			require.Len(t, fromMap, len(tc.fromKeys))
			for _, k := range tc.fromKeys {
				require.Contains(t, fromMap, k)
			}
			require.Len(t, toMap, len(tc.toKeys))
			for _, k := range tc.toKeys {
				require.Contains(t, toMap, k)
			}
		})
	}
}

func TestMappings_ValidatesEqualPairAndAllSevenRelations(t *testing.T) {
	e := testEngine()
	for _, rel := range []string{"equivalent", "subset", "superset", "intersects", "related", "moved-to", "incorporated-into"} {
		r, err := e.validateMappings(MappingsRequest{Handle: "fw:fw-alpha:2#A-1", Relations: []string{rel}})
		require.NoError(t, err, rel)
		require.Equal(t, []string{rel}, r.Relations)
	}
	r, err := e.validateMappings(MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2", Relations: []string{"moved-to", "incorporated-into"}})
	require.NoError(t, err)
	require.Equal(t, []string{"incorporated-into", "moved-to"}, r.Relations)
	for _, bad := range []MappingsRequest{
		{Handle: "vn:vbpl:invented-1#dieu-5"},
		{From: "vn:vbpl:invented-1", To: "fw:fw-alpha:2"},
		{From: "fw:fw-alpha:2", To: "vn:vbpl:invented-1"},
		{Handle: "fw:fw-alpha:2#A-1", Relations: []string{"replaces"}},
	} {
		_, err = e.validateMappings(bad)
		require.Error(t, err)
	}
}

func TestMappings_ValidatesTypedCursorKeyShape(t *testing.T) {
	handleReq := MappingsRequest{Handle: "fw:fw-alpha:2#A-1"}
	pairReq := MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-beta:1"}
	samePairReq := MappingsRequest{From: "fw:fw-alpha:2", To: "fw:fw-alpha:2"}
	controlKey := []string{"fw-alpha", "2", "A-1", "control", "fw-beta", "1", "A-1", "related", "src"}
	withinKey := []string{"fw-alpha", "2", "A-1", "control", "fw-alpha", "2", "A-2", "moved-to", "src"}
	incomingKey := []string{"fw-beta", "1", "A-1", "control", "fw-alpha", "2", "A-1", "related", "src"}
	lawKey := []string{"fw-alpha", "2", "A-1", "law_provision", "vn", "vn:vbpl:1", "dieu-5", "related", "reviewed-knowledge"}

	require.True(t, validMappingCursorKey(handleReq, controlKey))
	require.True(t, validMappingCursorKey(handleReq, incomingKey))
	require.True(t, validMappingCursorKey(handleReq, lawKey))
	require.True(t, validMappingCursorKey(pairReq, controlKey))
	require.True(t, validMappingCursorKey(samePairReq, withinKey))

	for _, tc := range []struct {
		name string
		req  MappingsRequest
		key  []string
	}{
		{"short 8-field key", handleReq, []string{"fw-alpha", "2", "A-1", "fw-beta", "1", "A-1", "related", "src"}},
		{"long 10-field key", handleReq, append(append([]string(nil), controlKey...), "extra")},
		{"empty key", handleReq, nil},
		{"bad target type", handleReq, []string{"fw-alpha", "2", "A-1", "law", "vn", "vn:vbpl:1", "dieu-5", "related", "reviewed-knowledge"}},
		{"empty element", handleReq, []string{"fw-alpha", "2", "A-1", "control", "fw-beta", "1", "", "related", "src"}},
		{"law key on pair selector", pairReq, lawKey},
		{"wrong pair versions", pairReq, withinKey},
		{"unrelated handle key", handleReq, []string{"fw-beta", "1", "A-1", "control", "fw-gamma", "1", "A-1", "related", "src"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.False(t, validMappingCursorKey(tc.req, tc.key))
		})
	}
}
