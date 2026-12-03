package build

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/relate"
)

func readRelateRows(frozen *snapshotParseInputs, base string) ([]relate.TypedEdge, error) {
	step, err := frozen.artifactState().capture(base, "relate")
	if err != nil {
		return nil, err
	}
	if step.manifest.Recipe.Name != "relate" {
		return nil, fmt.Errorf("unsupported relate recipe")
	}
	schema, _ := step.manifest.Recipe.Parameters["schema"].(string)
	var decode func([]byte) ([]relate.TypedEdge, error)
	switch {
	case step.manifest.Recipe.Version == 4 && schema == "edges/1":
		decode = decodeEdgesV1
	case step.manifest.Recipe.Version == 5 && schema == "edges/2":
		decode = decodeEdgesV2
	case step.manifest.Recipe.Version == 6 && schema == "edges/3":
		decode = decodeEdgesV3
	default:
		return nil, fmt.Errorf("unsupported relate recipe")
	}
	raw, err := frozen.artifactState().read(base, "relate", "edges.jsonl")
	if err != nil {
		return nil, err
	}
	return decode(raw)
}

func decodeEdgesV1(data []byte) ([]relate.TypedEdge, error) {
	var out []relate.TypedEdge
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); errors.Is(err, io.EOF) {
			return out, nil
		} else if err != nil {
			return nil, fmt.Errorf("invalid edge JSON")
		}
		fields, err := decodeUniqueObject(raw)
		if err != nil {
			return nil, err
		}
		for key := range fields {
			switch key {
			case "from", "to", "relation", "source", "resolved", "evidence":
			default:
				return nil, fmt.Errorf("unknown edge field")
			}
		}
		for _, key := range []string{"from", "to", "relation", "source", "resolved"} {
			if _, ok := fields[key]; !ok {
				return nil, fmt.Errorf("missing edge field")
			}
		}
		from, err := decodeControlKey(fields["from"])
		if err != nil {
			return nil, err
		}
		to, err := decodeControlKey(fields["to"])
		if err != nil {
			return nil, err
		}
		relation, err := decodeStringField(fields["relation"])
		if err != nil {
			return nil, err
		}
		source, err := decodeStringField(fields["source"])
		if err != nil {
			return nil, err
		}
		resolved, err := decodeBoolField(fields["resolved"])
		if err != nil {
			return nil, err
		}
		var ev *relate.Evidence
		if rawEv, ok := fields["evidence"]; ok {
			ev, err = decodeLegacyEvidence(rawEv)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, relate.TypedEdgeFromEdge(relate.Edge{
			From:     from,
			To:       to,
			Relation: relation,
			Source:   source,
			Resolved: resolved,
			Evidence: ev,
		}))
	}
}

func decodeEdgesV2(data []byte) ([]relate.TypedEdge, error) {
	return decodeTypedEdges(data, false)
}

func decodeEdgesV3(data []byte) ([]relate.TypedEdge, error) {
	return decodeTypedEdges(data, true)
}

func decodeTypedEdges(data []byte, requireTextSource bool) ([]relate.TypedEdge, error) {
	lines, err := splitEdgeLines(data)
	if err != nil {
		return nil, err
	}
	validator := businesskey.New()
	var out []relate.TypedEdge
	var prev relate.PublicKey
	for i, line := range lines {
		edge, err := decodeTypedEdgeLine(line, validator, requireTextSource)
		if err != nil {
			return nil, err
		}
		curr := edge.PublicKey()
		if i > 0 && !prev.Less(curr) {
			return nil, fmt.Errorf("edges out of order")
		}
		prev = curr
		out = append(out, edge)
	}
	return out, nil
}

func decodeTypedEdgeLine(line []byte, validator businesskey.Validator, requireTextSource bool) (relate.TypedEdge, error) {
	fields, err := decodeUniqueObject(line)
	if err != nil {
		return relate.TypedEdge{}, err
	}
	for key := range fields {
		switch key {
		case "kind", "from", "to", "relation", "source", "resolved", "admission", "evidence":
		default:
			return relate.TypedEdge{}, fmt.Errorf("unknown edge field")
		}
	}
	for _, key := range []string{"kind", "from", "to", "relation", "source", "resolved", "admission"} {
		if _, ok := fields[key]; !ok {
			return relate.TypedEdge{}, fmt.Errorf("missing edge field")
		}
	}
	kind, err := decodeStringField(fields["kind"])
	if err != nil {
		return relate.TypedEdge{}, err
	}
	if kind != "within_version" && kind != "cross_version" && kind != "control_law" {
		return relate.TypedEdge{}, fmt.Errorf("invalid edge kind")
	}
	from, err := decodeControlKey(fields["from"])
	if err != nil {
		return relate.TypedEdge{}, err
	}
	if !validator.Valid(from.Code, from.Version, from.Citation) {
		return relate.TypedEdge{}, fmt.Errorf("invalid control key")
	}
	ctrl, law, err := decodeTypedTarget(fields["to"])
	if err != nil {
		return relate.TypedEdge{}, err
	}
	relation, err := decodeStringField(fields["relation"])
	if err != nil {
		return relate.TypedEdge{}, err
	}
	source, err := decodeStringField(fields["source"])
	if err != nil {
		return relate.TypedEdge{}, err
	}
	resolved, err := decodeBoolField(fields["resolved"])
	if err != nil {
		return relate.TypedEdge{}, err
	}
	admission, err := decodeStringField(fields["admission"])
	if err != nil {
		return relate.TypedEdge{}, err
	}
	edge := relate.TypedEdge{
		Kind:      kind,
		From:      from,
		Control:   ctrl,
		Law:       law,
		Relation:  relation,
		Source:    source,
		Resolved:  resolved,
		Admission: admission,
	}
	if edge.PublicKey().Kind() != kind {
		return relate.TypedEdge{}, fmt.Errorf("edge kind endpoint mismatch")
	}
	if ctrl != nil {
		if !validator.Valid(ctrl.Code, ctrl.Version, ctrl.Citation) {
			return relate.TypedEdge{}, fmt.Errorf("invalid control key")
		}
	} else if law != nil {
		if !relate.ValidLawKey(*law) {
			return relate.TypedEdge{}, fmt.Errorf("invalid law key")
		}
	}
	if !validRelationForKind(kind, relation) {
		return relate.TypedEdge{}, fmt.Errorf("invalid edge relation")
	}
	if kind == "within_version" && relate.SameNormalizedCitation(from.Citation, ctrl.Citation) {
		return relate.TypedEdge{}, fmt.Errorf("self-link edge forbidden")
	}
	if admission != "direct" && admission != "reviewed_key" && admission != "reviewed_law" {
		return relate.TypedEdge{}, fmt.Errorf("invalid edge admission")
	}
	if !validAdmissionForKindSource(admission, kind, source) {
		return relate.TypedEdge{}, fmt.Errorf("edge admission does not fit kind or source")
	}
	if kind == "control_law" && !resolved {
		return relate.TypedEdge{}, fmt.Errorf("control_law edge must be resolved")
	}
	rawEv, hasEv := fields["evidence"]
	if admission == "reviewed_key" && hasEv {
		return relate.TypedEdge{}, fmt.Errorf("reviewed_key edge must not carry evidence")
	}
	if kind == "control_law" && !hasEv {
		return relate.TypedEdge{}, fmt.Errorf("control_law edge requires evidence")
	}
	if hasEv {
		ev, err := decodeTypedEvidence(rawEv, kind, requireTextSource)
		if err != nil {
			return relate.TypedEdge{}, err
		}
		edge.Evidence = ev
	}
	return edge, nil
}

func validRelationForKind(kind, relation string) bool {
	switch kind {
	case "within_version":
		return relation == "related" || relation == "moved-to" || relation == "incorporated-into"
	case "cross_version":
		return relation == "equivalent" || relation == "subset" || relation == "superset" || relation == "intersects" || relation == "related"
	case "control_law":
		return relation == "related"
	}
	return false
}

func validAdmissionForKindSource(admission, kind, source string) bool {
	switch admission {
	case "reviewed_law":
		return kind == "control_law" && source == "reviewed-knowledge"
	case "direct":
		switch source {
		case "nist-oscal", "nist-csf-withdrawals":
			return kind == "within_version"
		case "nist-csf-references":
			return kind == "within_version" || kind == "cross_version"
		case "nist-olir":
			return kind == "cross_version"
		}
		return false
	case "reviewed_key":
		switch source {
		case "nist-oscal", "nist-csf-withdrawals":
			return kind == "within_version"
		case "nist-csf-references":
			return kind == "within_version" || kind == "cross_version"
		case "nist-olir", "cis-v8.1-mappings":
			return kind == "cross_version"
		}
		return false
	}
	return false
}
