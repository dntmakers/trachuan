package relate

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"danny.vn/trachuan/internal/lawkey"
)

type TypedEvidence struct {
	Value         string
	Requires      []string
	TextSource    *string
	HasTextSource bool
}

type TypedEdge struct {
	Kind      string
	From      Key
	Control   *Key
	Law       *LawKey
	Relation  string
	Source    string
	Resolved  bool
	Admission string
	Evidence  *TypedEvidence
}

func (e TypedEdge) PublicKey() PublicKey {
	var control *Key
	if e.Control != nil {
		copied := *e.Control
		control = &copied
	}
	var law *LawKey
	if e.Law != nil {
		copied := *e.Law
		law = &copied
	}
	return PublicKey{
		From:     e.From,
		Control:  control,
		Law:      law,
		Relation: e.Relation,
		Source:   e.Source,
	}
}

func TypedEdgeFromEdge(e Edge) TypedEdge {
	to := e.To
	kind := "cross_version"
	if e.From.Code == e.To.Code && e.From.Version == e.To.Version {
		kind = "within_version"
	}
	var ev *TypedEvidence
	if e.Evidence != nil {
		ev = &TypedEvidence{
			Value:    e.Evidence.Value,
			Requires: slices.Clone(e.Evidence.Requires),
		}
	}
	return TypedEdge{
		Kind:     kind,
		From:     e.From,
		Control:  &to,
		Relation: e.Relation,
		Source:   e.Source,
		Resolved: e.Resolved,
		Evidence: ev,
	}
}

func TypedEdgesFromLegacy(edges []Edge) []TypedEdge {
	out := make([]TypedEdge, len(edges))
	for i, edge := range edges {
		out[i] = TypedEdgeFromEdge(edge)
	}
	return out
}

func ValidLawKey(k LawKey) bool {
	if len(k.Country) != 2 || k.Country[0] < 'a' || k.Country[0] > 'z' || k.Country[1] < 'a' || k.Country[1] > 'z' {
		return false
	}
	prefix := k.Country + ":"
	if !strings.HasPrefix(k.Key, prefix) || len(k.Key) <= len(prefix) || !utf8.ValidString(k.Key) || strings.ContainsAny(k.Key, "#/?\\") {
		return false
	}
	for _, r := range k.Key {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return k.Anchor != "" && !strings.Contains(k.Anchor, "~") && lawkey.PlainAnchor(k.Anchor)
}

func SameNormalizedCitation(a, b string) bool {
	return norm(a) == norm(b)
}
