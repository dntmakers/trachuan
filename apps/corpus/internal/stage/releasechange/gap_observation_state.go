package releasechange

import (
	"fmt"
	"reflect"
)

func observationAncestors(value any, actual bool) error {
	items, ok := value.([]any)
	if !ok {
		return fmt.Errorf("invalid observed ancestors")
	}
	for _, item := range items {
		v, err := observationTuple(item, 4)
		if err != nil {
			return err
		}
		if err = observationAnchor(v[0], false); err != nil {
			return err
		}
		presence, ok := v[1].(string)
		if !ok {
			return fmt.Errorf("invalid observed presence")
		}
		if presence == "present" {
			if err = observationDigest(v[2]); err != nil {
				return err
			}
			if _, ok = v[3].(bool); !ok {
				return fmt.Errorf("invalid observed ambiguity")
			}
		} else if actual || (presence != "document_absent" && presence != "anchor_absent") || v[2] != nil || v[3] != nil {
			return fmt.Errorf("invalid absent ancestor")
		}
	}
	return nil
}

func observationState(value any, entry []any) error {
	v, err := observationTuple(value, 4)
	if err != nil {
		return err
	}
	version, ok := v[1].(int64)
	if v[0] != "knowledge-stale-observation/1" || !ok || version != 1 {
		return fmt.Errorf("invalid observation contract")
	}
	docs, ok := v[2].([]any)
	if !ok {
		return fmt.Errorf("invalid observed documents")
	}
	seenDocs := map[string]bool{}
	absentDocs := map[string]bool{}
	previous := ""
	for _, item := range docs {
		doc, e := observationTuple(item, 6)
		if e != nil {
			return e
		}
		key, keyOK := doc[0].(string)
		_, baselineOK := doc[5].(bool)
		if !keyOK || !observationDocumentKey(key) || !baselineOK || key <= previous {
			return fmt.Errorf("invalid observed document")
		}
		previous, seenDocs[key] = key, true
		absentDocs[key] = doc[1] == "absent"
		if doc[1] == "present" {
			if _, e = observationString(doc[2]); e != nil {
				return e
			}
			if _, e = observationString(doc[3]); e != nil {
				return e
			}
			if _, ok = doc[4].(bool); !ok {
				return fmt.Errorf("invalid completeness")
			}
		} else if doc[1] != "absent" || doc[2] != nil || doc[3] != nil || doc[4] != nil {
			return fmt.Errorf("invalid absent document")
		}
	}
	if len(seenDocs) != 2 || !seenDocs[entry[2].(string)] || !seenDocs[entry[4].(string)] {
		return fmt.Errorf("incomplete observed documents")
	}
	provisions, ok := v[3].([]any)
	if !ok {
		return fmt.Errorf("invalid observed provisions")
	}
	type pair struct{ key, anchor string }
	dependencies := map[pair][]any{{entry[4].(string), entry[5].(string)}: entry[9].([]any)}
	if entry[1] == "provision_effect" {
		dependencies[pair{entry[2].(string), entry[3].(string)}] = entry[10].([]any)
	}
	seen := map[pair]bool{}
	observed := map[pair][]any{}
	recordObservation := func(id pair, value []any) error {
		if prior, exists := observed[id]; exists && !reflect.DeepEqual(prior, value) {
			return fmt.Errorf("conflicting provision observations")
		}
		observed[id] = value
		return nil
	}
	previousPair := pair{}
	for i, item := range provisions {
		p, e := observationTuple(item, 8)
		if e != nil {
			return e
		}
		key, keyOK := p[0].(string)
		if !keyOK || !observationDocumentKey(key) {
			return fmt.Errorf("invalid provision document")
		}
		if e = observationAnchor(p[1], false); e != nil {
			return e
		}
		id := pair{key, p[1].(string)}
		if i > 0 && (id.key < previousPair.key || id.key == previousPair.key && id.anchor <= previousPair.anchor) {
			return fmt.Errorf("observed provisions not unique and sorted")
		}
		previousPair, seen[id] = id, true
		if p[2] == "present" {
			if e = observationDigest(p[3]); e != nil {
				return e
			}
			if e = observationDigest(p[4]); e != nil {
				return e
			}
			if _, ok = p[5].(bool); !ok {
				return fmt.Errorf("invalid ambiguity")
			}
			if e = observationAncestors(p[6], true); e != nil {
				return e
			}
		} else if (p[2] != "document_absent" && p[2] != "anchor_absent") || p[3] != nil || p[4] != nil || p[5] != nil || p[6] != nil {
			return fmt.Errorf("invalid absent provision")
		}
		if e = observationAncestors(p[7], false); e != nil {
			return e
		}
		dependency, found := dependencies[id]
		if !found || absentDocs[key] != (p[2] == "document_absent") {
			return fmt.Errorf("observed provision differs from document or entry")
		}
		declared := dependency[4].([]any)
		referenced := p[7].([]any)
		if len(declared) != len(referenced) {
			return fmt.Errorf("referenced ancestors differ from entry")
		}
		for j, raw := range declared {
			if raw.([]any)[0] != referenced[j].([]any)[0] {
				return fmt.Errorf("referenced ancestors differ from entry")
			}
		}
		refs := append([]any(nil), referenced...)
		if p[6] != nil {
			ancestors := p[6].([]any)
			actual := map[string]bool{}
			for _, raw := range ancestors {
				name := raw.([]any)[0].(string)
				if actual[name] || name == id.anchor {
					return fmt.Errorf("invalid actual ancestry")
				}
				actual[name] = true
			}
			refs = append(refs, ancestors...)
		}
		if e = recordObservation(id, []any{p[2], p[4], p[5]}); e != nil {
			return e
		}
		for _, raw := range refs {
			ref := raw.([]any)
			if absentDocs[key] != (ref[1] == "document_absent") {
				return fmt.Errorf("ancestor presence differs from document")
			}
			refID := pair{key, ref[0].(string)}
			if e = recordObservation(refID, []any{ref[1], ref[2], ref[3]}); e != nil {
				return e
			}
		}
	}
	expected := map[pair]bool{{entry[4].(string), entry[5].(string)}: true}
	if entry[1] == "provision_effect" {
		expected[pair{entry[2].(string), entry[3].(string)}] = true
	}
	if len(seen) != len(expected) {
		return fmt.Errorf("incomplete observed provisions")
	}
	for id := range expected {
		if !seen[id] {
			return fmt.Errorf("missing observed provision")
		}
	}
	return nil
}
