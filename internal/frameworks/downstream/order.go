package downstream

import "strings"

type edgeOrderKey struct {
	fromCode     string
	fromVersion  string
	fromCitation string
	targetType   string
	to1          string
	to2          string
	to3          string
	relation     string
	source       string
}

func makeEdgeOrderKey(from ControlKey, to EdgeTarget, relation, source string) edgeOrderKey {
	k := edgeOrderKey{
		fromCode:     from.Code,
		fromVersion:  from.Version,
		fromCitation: from.Citation,
		relation:     relation,
		source:       source,
	}
	if to.Control != nil {
		k.targetType = "control"
		k.to1 = to.Control.Code
		k.to2 = to.Control.Version
		k.to3 = to.Control.Citation
	} else if to.Law != nil {
		k.targetType = "law_provision"
		k.to1 = to.Law.Country
		k.to2 = to.Law.Key
		k.to3 = to.Law.Anchor
	}
	return k
}

func compareStrings(a, b []string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if c := strings.Compare(a[i], b[i]); c != 0 {
			return c
		}
	}
	if len(a) < len(b) {
		return -1
	}
	if len(a) > len(b) {
		return 1
	}
	return 0
}

func compareVersionKey(a, b VersionKey) int {
	return compareStrings([]string{a.Code, a.Version}, []string{b.Code, b.Version})
}

func compareControlKey(a, b ControlKey) int {
	return compareStrings([]string{a.Code, a.Version, a.Citation}, []string{b.Code, b.Version, b.Citation})
}

func edgeKeyTuple(from ControlKey, to EdgeTarget, relation, source string) []string {
	k := makeEdgeOrderKey(from, to, relation, source)
	return []string{k.fromCode, k.fromVersion, k.fromCitation, k.targetType, k.to1, k.to2, k.to3, k.relation, k.source}
}

func compareEdgeRecord(a, b EdgeRecord) int {
	return compareStrings(
		edgeKeyTuple(a.From, a.To, a.Relation, a.Source),
		edgeKeyTuple(b.From, b.To, b.Relation, b.Source),
	)
}

func identityRowTuple(kind string, keyFields []string) []string {
	out := make([]string, 0, 1+len(keyFields))
	out = append(out, kind)
	out = append(out, keyFields...)
	return out
}

func changeRecordTuple(r ChangeRecord) []string {
	switch r.Kind {
	case ChangeVersionAdded, ChangeVersionRemoved, ChangeVersionChanged:
		return []string{r.Kind, r.VersionID.Code, r.VersionID.Version}
	case ChangeControlAdded, ChangeControlRemoved, ChangeControlChanged:
		return []string{r.Kind, r.ControlID.Code, r.ControlID.Version, r.ControlID.Citation}
	case ChangeVersionSuperseded, ChangeVersionAmended:
		return []string{
			r.Kind,
			r.VersionSuccessor.Code, r.VersionSuccessor.Version,
			r.VersionPredecessor.Code, r.VersionPredecessor.Version,
			r.Change,
		}
	case ChangeControlSuperseded, ChangeControlAmended:
		return []string{
			r.Kind,
			r.ControlSuccessor.Code, r.ControlSuccessor.Version, r.ControlSuccessor.Citation,
			r.ControlPredecessor.Code, r.ControlPredecessor.Version, r.ControlPredecessor.Citation,
			r.Change,
		}
	case ChangeEdgeAdded, ChangeEdgeRemoved, ChangeEdgeChanged:
		edge := edgeKeyTuple(*r.From, *r.To, r.Relation, r.Source)
		out := make([]string, 0, 1+len(edge))
		out = append(out, r.Kind)
		out = append(out, edge...)
		return out
	default:
		return []string{r.Kind}
	}
}

func compareChangeRecord(a, b ChangeRecord) int {
	return compareStrings(changeRecordTuple(a), changeRecordTuple(b))
}
