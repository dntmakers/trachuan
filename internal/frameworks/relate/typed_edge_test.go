package relate

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTypedEdge_PublicKeyAndOrder(t *testing.T) {
	from := Key{Code: "fw-alpha", Version: "v1", Citation: "A.1"}
	same := Key{Code: "fw-alpha", Version: "v1", Citation: "A.2"}
	other := Key{Code: "fw-beta", Version: "v1", Citation: "B.1"}
	law := LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5"}

	within := TypedEdge{Kind: "within_version", From: from, Control: &same, Relation: "moved-to", Source: "nist-oscal", Resolved: true, Admission: "direct"}
	cross := TypedEdge{Kind: "cross_version", From: from, Control: &other, Relation: "related", Source: "nist-olir", Resolved: true, Admission: "direct"}
	controlLaw := TypedEdge{Kind: "control_law", From: from, Law: &law, Relation: "related", Source: "reviewed-knowledge", Resolved: true, Admission: "reviewed_law"}

	require.Equal(t, "within_version", within.PublicKey().Kind())
	require.Equal(t, "cross_version", cross.PublicKey().Kind())
	require.Equal(t, "control_law", controlLaw.PublicKey().Kind())
	require.True(t, within.PublicKey().Less(cross.PublicKey()))
	require.True(t, cross.PublicKey().Less(controlLaw.PublicKey()))
	require.False(t, controlLaw.PublicKey().Less(cross.PublicKey()))
}

func TestTypedEdgeFromEdge_ConvertsLegacyShape(t *testing.T) {
	legacy := Edge{
		From:     Key{Code: "fw-alpha", Version: "v1", Citation: "A.1"},
		To:       Key{Code: "fw-beta", Version: "v1", Citation: "B.1"},
		Relation: "related",
		Source:   "nist-olir",
		Resolved: true,
		Evidence: &Evidence{Value: "Invented", Requires: []string{"fw:fw-alpha:v1"}},
	}
	got := TypedEdgeFromEdge(legacy)
	require.Equal(t, "cross_version", got.Kind)
	require.Equal(t, legacy.From, got.From)
	require.NotNil(t, got.Control)
	require.Equal(t, legacy.To, *got.Control)
	require.Nil(t, got.Law)
	require.Equal(t, "", got.Admission)
	require.NotNil(t, got.Evidence)
	require.Equal(t, "Invented", got.Evidence.Value)
	require.Equal(t, []string{"fw:fw-alpha:v1"}, got.Evidence.Requires)
	require.Nil(t, got.Evidence.TextSource)
	require.False(t, got.Evidence.HasTextSource)

	within := TypedEdgeFromEdge(Edge{
		From:     Key{Code: "fw-alpha", Version: "v1", Citation: "A.1"},
		To:       Key{Code: "fw-alpha", Version: "v1", Citation: "A.2"},
		Relation: "related",
		Source:   "nist-oscal",
	})
	require.Equal(t, "within_version", within.Kind)
	require.Nil(t, within.Evidence)
}

func TestValidLawKey_ChecksFields(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  LawKey
		want bool
	}{
		{"valid vn", LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5/khoan-1"}, true},
		{"valid other country", LawKey{Country: "th", Key: "th:act:1", Anchor: "section-2"}, true},
		{"uppercase country", LawKey{Country: "VN", Key: "vn:vbpl:1", Anchor: "dieu-5"}, false},
		{"mismatched country prefix", LawKey{Country: "vn", Key: "th:vbpl:1", Anchor: "dieu-5"}, false},
		{"empty doc suffix", LawKey{Country: "vn", Key: "vn:", Anchor: "dieu-5"}, false},
		{"anchor with tilde", LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5~2"}, false},
		{"uppercase anchor", LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "Dieu-5"}, false},
		{"anchor with space", LawKey{Country: "vn", Key: "vn:vbpl:1", Anchor: "dieu-5 a"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ValidLawKey(tc.key))
		})
	}
}
