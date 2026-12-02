package downstream

import (
	"encoding/json"
	"fmt"
	"io"
)

func decodePreviousRelease(raw json.RawMessage) (*PreviousRelease, error) {
	if string(raw) == "null" {
		return nil, nil
	}
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	if err = checkExactKeys(obj, []string{"rel", "identity_sha256"}, nil); err != nil {
		return nil, err
	}
	rel, err := decodeString(obj["rel"])
	if err != nil {
		return nil, err
	}
	sha, err := decodeString(obj["identity_sha256"])
	if err != nil {
		return nil, err
	}
	return &PreviousRelease{Rel: rel, IdentitySHA256: sha}, nil
}

func decodeChangesHeader(obj map[string]json.RawMessage) (ChangesHeader, error) {
	if err := checkExactKeys(obj, []string{"kind", "version", "rel", "previous", "baseline"}, nil); err != nil {
		return ChangesHeader{}, err
	}
	version, err := decodeInt(obj["version"])
	if err != nil {
		return ChangesHeader{}, err
	}
	rel, err := decodeString(obj["rel"])
	if err != nil {
		return ChangesHeader{}, err
	}
	previous, err := decodePreviousRelease(obj["previous"])
	if err != nil {
		return ChangesHeader{}, err
	}
	baseline, err := decodeBool(obj["baseline"])
	if err != nil {
		return ChangesHeader{}, err
	}
	hdr := ChangesHeader{Version: version, Rel: rel, Previous: previous, Baseline: baseline}
	if err := ValidateChangesHeader(hdr); err != nil {
		return ChangesHeader{}, err
	}
	return hdr, nil
}

func decodeAccessChange(raw json.RawMessage) (*AccessChange, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	if err = checkExactKeys(obj, []string{"before", "after"}, nil); err != nil {
		return nil, err
	}
	before, err := decodeString(obj["before"])
	if err != nil {
		return nil, err
	}
	after, err := decodeString(obj["after"])
	if err != nil {
		return nil, err
	}
	return &AccessChange{Before: before, After: after}, nil
}

func decodeChangeRecord(kind string, obj map[string]json.RawMessage) (ChangeRecord, error) {
	var rec ChangeRecord
	rec.Kind = kind
	switch kind {
	case ChangeVersionAdded, ChangeVersionRemoved:
		if err := checkExactKeys(obj, []string{"kind", "id"}, nil); err != nil {
			return ChangeRecord{}, err
		}
		id, err := decodeVersionKey(obj["id"])
		if err != nil {
			return ChangeRecord{}, err
		}
		rec.VersionID = &id
	case ChangeVersionChanged:
		if err := checkExactKeys(obj, []string{"kind", "id", "fields"}, []string{"access"}); err != nil {
			return ChangeRecord{}, err
		}
		id, err := decodeVersionKey(obj["id"])
		if err != nil {
			return ChangeRecord{}, err
		}
		fields, err := decodeStringSlice(obj["fields"])
		if err != nil {
			return ChangeRecord{}, err
		}
		var access *AccessChange
		if rawAccess, ok := obj["access"]; ok {
			access, err = decodeAccessChange(rawAccess)
			if err != nil {
				return ChangeRecord{}, err
			}
		}
		rec.VersionID = &id
		rec.Fields = fields
		rec.Access = access
	case ChangeControlAdded, ChangeControlRemoved:
		if err := checkExactKeys(obj, []string{"kind", "id"}, nil); err != nil {
			return ChangeRecord{}, err
		}
		id, err := decodeControlKey(obj["id"])
		if err != nil {
			return ChangeRecord{}, err
		}
		rec.ControlID = &id
	case ChangeControlChanged:
		if err := checkExactKeys(obj, []string{"kind", "id", "fields"}, nil); err != nil {
			return ChangeRecord{}, err
		}
		id, err := decodeControlKey(obj["id"])
		if err != nil {
			return ChangeRecord{}, err
		}
		fields, err := decodeStringSlice(obj["fields"])
		if err != nil {
			return ChangeRecord{}, err
		}
		rec.ControlID = &id
		rec.Fields = fields
	case ChangeVersionSuperseded, ChangeVersionAmended:
		if err := checkExactKeys(obj, []string{"kind", "successor", "predecessor", "change"}, nil); err != nil {
			return ChangeRecord{}, err
		}
		succ, err := decodeVersionKey(obj["successor"])
		if err != nil {
			return ChangeRecord{}, err
		}
		pred, err := decodeVersionKey(obj["predecessor"])
		if err != nil {
			return ChangeRecord{}, err
		}
		ch, err := decodeString(obj["change"])
		if err != nil {
			return ChangeRecord{}, err
		}
		rec.VersionSuccessor = &succ
		rec.VersionPredecessor = &pred
		rec.Change = ch
	case ChangeControlSuperseded, ChangeControlAmended:
		if err := checkExactKeys(obj, []string{"kind", "successor", "predecessor", "change"}, nil); err != nil {
			return ChangeRecord{}, err
		}
		succ, err := decodeControlKey(obj["successor"])
		if err != nil {
			return ChangeRecord{}, err
		}
		pred, err := decodeControlKey(obj["predecessor"])
		if err != nil {
			return ChangeRecord{}, err
		}
		ch, err := decodeString(obj["change"])
		if err != nil {
			return ChangeRecord{}, err
		}
		rec.ControlSuccessor = &succ
		rec.ControlPredecessor = &pred
		rec.Change = ch
	case ChangeEdgeAdded, ChangeEdgeRemoved, ChangeEdgeChanged:
		req := []string{"kind", "edge_kind", "from", "to", "relation", "source"}
		if kind == ChangeEdgeChanged {
			req = append(req, "fields")
		}
		if err := checkExactKeys(obj, req, nil); err != nil {
			return ChangeRecord{}, err
		}
		edgeKind, err := decodeString(obj["edge_kind"])
		if err != nil {
			return ChangeRecord{}, err
		}
		from, err := decodeControlKey(obj["from"])
		if err != nil {
			return ChangeRecord{}, err
		}
		to, err := decodeEdgeTarget(edgeKind, obj["to"])
		if err != nil {
			return ChangeRecord{}, err
		}
		relation, err := decodeString(obj["relation"])
		if err != nil {
			return ChangeRecord{}, err
		}
		source, err := decodeString(obj["source"])
		if err != nil {
			return ChangeRecord{}, err
		}
		rec.EdgeKind = edgeKind
		rec.From = &from
		rec.To = &to
		rec.Relation = relation
		rec.Source = source
		if kind == ChangeEdgeChanged {
			fields, fieldsErr := decodeStringSlice(obj["fields"])
			if fieldsErr != nil {
				return ChangeRecord{}, fieldsErr
			}
			rec.Fields = fields
		}
	default:
		return ChangeRecord{}, fmt.Errorf("unknown change kind %q", kind)
	}
	if err := ValidateChangeRecord(rec); err != nil {
		return ChangeRecord{}, err
	}
	return rec, nil
}

func ReadChanges(r io.Reader) (Changes, error) {
	var out Changes
	var prevTuple []string
	err := scanBoundedLines(r, func(lineNum int, line []byte) error {
		obj, kind, parseErr := parseCanonicalObject(line)
		if parseErr != nil {
			return parseErr
		}
		if lineNum == 1 {
			if kind != KindHeader {
				return fmt.Errorf("first line must be header")
			}
			hdr, hdrErr := decodeChangesHeader(obj)
			if hdrErr != nil {
				return hdrErr
			}
			out.Header = hdr
			return nil
		}
		if kind == KindHeader {
			return fmt.Errorf("repeated header")
		}
		if out.Header.Baseline {
			return fmt.Errorf("baseline changes must have zero records")
		}
		rec, recErr := decodeChangeRecord(kind, obj)
		if recErr != nil {
			return recErr
		}
		tuple := changeRecordTuple(rec)
		if prevTuple != nil && compareStrings(prevTuple, tuple) >= 0 {
			return fmt.Errorf("out of order or duplicate change record")
		}
		prevTuple = tuple
		out.Records = append(out.Records, rec)
		return nil
	})
	if err != nil {
		return Changes{}, err
	}
	if err := ValidateChanges(out); err != nil {
		return Changes{}, err
	}
	return out, nil
}
