package releasechange

import (
	"fmt"
	"reflect"
)

type staleSide struct {
	document, provision, dependency []any
}

func validatedObservation(entryData, stateData []byte) ([]any, []any, error) {
	entryValue, err := observationValues(entryData)
	if err != nil {
		return nil, nil, err
	}
	stateValue, err := observationValues(stateData)
	if err != nil {
		return nil, nil, err
	}
	entry, err := observationEntry(entryValue)
	if err != nil {
		return nil, nil, err
	}
	if err = observationState(stateValue, entry); err != nil {
		return nil, nil, err
	}
	return entry, stateValue.([]any), nil
}

func replayStaleReason(entry, state []any) string {
	documents := map[string][]any{}
	for _, raw := range state[2].([]any) {
		doc := raw.([]any)
		documents[doc[0].(string)] = doc
	}
	type pair struct{ document, anchor string }
	provisions := map[pair][]any{}
	for _, raw := range state[3].([]any) {
		provision := raw.([]any)
		provisions[pair{provision[0].(string), provision[1].(string)}] = provision
	}
	acting, target := documents[entry[4].(string)], documents[entry[2].(string)]
	sides := []staleSide{{acting, provisions[pair{entry[4].(string), entry[5].(string)}], entry[9].([]any)}}
	if entry[1] == "provision_effect" {
		sides = append(sides, staleSide{target, provisions[pair{entry[2].(string), entry[3].(string)}], entry[10].([]any)})
	}
	for _, doc := range [][]any{acting, target} {
		if doc[1] == "absent" {
			return "document_absent"
		}
	}
	for _, doc := range [][]any{acting, target} {
		if doc[5].(bool) {
			return "baseline"
		}
	}
	for _, side := range sides {
		if !side.document[4].(bool) {
			return "incomplete"
		}
	}
	for _, side := range sides {
		if side.provision[2] == "anchor_absent" {
			return "anchor_absent"
		}
	}
	for _, side := range sides {
		if side.provision[5].(bool) {
			return "ambiguous"
		}
		for _, raw := range side.provision[6].([]any) {
			if raw.([]any)[3].(bool) {
				return "ambiguous"
			}
		}
	}
	if entry[8].(int64) != 1 {
		return "contract"
	}
	if acting[2] != entry[9].([]any)[0] || target[2] != entry[10].([]any)[0] {
		return "number_norm"
	}
	for _, field := range []struct {
		reason  string
		differs func(staleSide) bool
	}{
		{"text_source", func(s staleSide) bool { return s.document[3] != s.dependency[1] }},
		{"text", func(s staleSide) bool { return s.provision[3] != s.dependency[2] }},
		{"heading", func(s staleSide) bool { return s.provision[4] != s.dependency[3] }},
		{"ancestors", func(s staleSide) bool {
			actual := make([]any, 0, len(s.provision[6].([]any)))
			for _, raw := range s.provision[6].([]any) {
				ancestor := raw.([]any)
				actual = append(actual, []any{ancestor[0], ancestor[2]})
			}
			return !reflect.DeepEqual(actual, s.dependency[4])
		}},
	} {
		for _, side := range sides {
			if field.differs(side) {
				return field.reason
			}
		}
	}
	return ""
}

func KnowledgeStaleReason(entryData, stateData []byte) (string, error) {
	entry, state, err := validatedObservation(entryData, stateData)
	if err != nil {
		return "", fmt.Errorf("invalid observation: %w", err)
	}
	return replayStaleReason(entry, state), nil
}
