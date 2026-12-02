package downstream

import (
	"encoding/json"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/releasechanges"
)

func parseCanonicalObject(line []byte) (map[string]json.RawMessage, string, error) {
	canonical, err := releasechanges.CanonicalPayload(line)
	if err != nil {
		return nil, "", fmt.Errorf("invalid canonical JSON: %w", err)
	}
	if canonical != string(line) {
		return nil, "", fmt.Errorf("noncanonical JSON")
	}
	obj, err := decodeObject(line)
	if err != nil {
		return nil, "", err
	}
	rawKind, ok := obj["kind"]
	if !ok {
		return nil, "", fmt.Errorf("missing kind")
	}
	kind, err := decodeString(rawKind)
	if err != nil {
		return nil, "", fmt.Errorf("invalid kind: %w", err)
	}
	return obj, kind, nil
}

func decodeIdentityHeader(obj map[string]json.RawMessage) (IdentityHeader, error) {
	if err := checkExactKeys(obj, []string{"kind", "version", "rel", "law_basis"}, nil); err != nil {
		return IdentityHeader{}, err
	}
	version, err := decodeInt(obj["version"])
	if err != nil {
		return IdentityHeader{}, err
	}
	rel, err := decodeString(obj["rel"])
	if err != nil {
		return IdentityHeader{}, err
	}
	lawBasis, err := decodeStringMap(obj["law_basis"])
	if err != nil {
		return IdentityHeader{}, err
	}
	hdr := IdentityHeader{Version: version, Rel: rel, LawBasis: lawBasis}
	if err := ValidateIdentityHeader(hdr); err != nil {
		return IdentityHeader{}, err
	}
	return hdr, nil
}

func decodeVersionRecord(obj map[string]json.RawMessage) (VersionRecord, error) {
	//nolint:misspell // Wire format uses design field names.
	req := []string{"kind", "id", "name", "publisher", "language", "released", "ordinal", "access", "licence_kind", "licence_url", "supersedes", "amends"}
	if err := checkExactKeys(obj, req, nil); err != nil {
		return VersionRecord{}, err
	}
	id, err := decodeVersionKey(obj["id"])
	if err != nil {
		return VersionRecord{}, err
	}
	name, err := decodeString(obj["name"])
	if err != nil {
		return VersionRecord{}, err
	}
	publisher, err := decodeString(obj["publisher"])
	if err != nil {
		return VersionRecord{}, err
	}
	language, err := decodeString(obj["language"])
	if err != nil {
		return VersionRecord{}, err
	}
	released, err := decodeNullableString(obj["released"])
	if err != nil {
		return VersionRecord{}, err
	}
	ordinal, err := decodeInt(obj["ordinal"])
	if err != nil {
		return VersionRecord{}, err
	}
	access, err := decodeString(obj["access"])
	if err != nil {
		return VersionRecord{}, err
	}
	licenceKind, err := decodeString(obj["licence_kind"]) //nolint:misspell // Wire format uses design field name.
	if err != nil {
		return VersionRecord{}, err
	}
	licenceURL, err := decodeNullableString(obj["licence_url"]) //nolint:misspell // Wire format uses design field name.
	if err != nil {
		return VersionRecord{}, err
	}
	supersedes, err := decodeNullableVersionKey(obj["supersedes"])
	if err != nil {
		return VersionRecord{}, err
	}
	amends, err := decodeNullableVersionKey(obj["amends"])
	if err != nil {
		return VersionRecord{}, err
	}
	rec := VersionRecord{
		ID:          id,
		Name:        name,
		Publisher:   publisher,
		Language:    language,
		Released:    released,
		Ordinal:     ordinal,
		Access:      access,
		LicenceKind: licenceKind,
		LicenceURL:  licenceURL,
		Supersedes:  supersedes,
		Amends:      amends,
	}
	if err := ValidateVersionRecord(rec); err != nil {
		return VersionRecord{}, err
	}
	return rec, nil
}

func decodeControlTitle(raw json.RawMessage) (ControlTitle, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return ControlTitle{}, err
	}
	if err = checkExactKeys(obj, []string{"value", "terms"}, nil); err != nil {
		return ControlTitle{}, err
	}
	value, err := decodeString(obj["value"])
	if err != nil {
		return ControlTitle{}, err
	}
	terms, err := decodeString(obj["terms"])
	if err != nil {
		return ControlTitle{}, err
	}
	return ControlTitle{Value: value, Terms: terms}, nil
}

func decodeControlText(raw json.RawMessage) (*ControlText, error) {
	obj, err := decodeObject(raw)
	if err != nil {
		return nil, err
	}
	if err = checkExactKeys(obj, []string{"title_original", "body", "notes", "tables"}, nil); err != nil {
		return nil, err
	}
	titleOrig, err := decodeString(obj["title_original"])
	if err != nil {
		return nil, err
	}
	body, err := decodeString(obj["body"])
	if err != nil {
		return nil, err
	}
	notes, err := decodeStringSlice(obj["notes"])
	if err != nil {
		return nil, err
	}
	tables, err := decodeStringSlice(obj["tables"])
	if err != nil {
		return nil, err
	}
	return &ControlText{TitleOriginal: titleOrig, Body: body, Notes: notes, Tables: tables}, nil
}

func decodeControlRecord(obj map[string]json.RawMessage) (ControlRecord, error) {
	req := []string{"kind", "id", "control_kind", "parent", "ordinal", "status", "title", "supersedes", "amends"}
	if err := checkExactKeys(obj, req, []string{"text"}); err != nil {
		return ControlRecord{}, err
	}
	id, err := decodeControlKey(obj["id"])
	if err != nil {
		return ControlRecord{}, err
	}
	controlKind, err := decodeString(obj["control_kind"])
	if err != nil {
		return ControlRecord{}, err
	}
	parent, err := decodeNullableControlKey(obj["parent"])
	if err != nil {
		return ControlRecord{}, err
	}
	ordinal, err := decodeInt(obj["ordinal"])
	if err != nil {
		return ControlRecord{}, err
	}
	status, err := decodeString(obj["status"])
	if err != nil {
		return ControlRecord{}, err
	}
	title, err := decodeControlTitle(obj["title"])
	if err != nil {
		return ControlRecord{}, err
	}
	supersedes, err := decodeNullableControlKey(obj["supersedes"])
	if err != nil {
		return ControlRecord{}, err
	}
	amends, err := decodeNullableControlKey(obj["amends"])
	if err != nil {
		return ControlRecord{}, err
	}
	var text *ControlText
	if rawText, hasText := obj["text"]; hasText {
		text, err = decodeControlText(rawText)
		if err != nil {
			return ControlRecord{}, err
		}
	}
	rec := ControlRecord{
		ID:          id,
		ControlKind: controlKind,
		Parent:      parent,
		Ordinal:     ordinal,
		Status:      status,
		Title:       title,
		Supersedes:  supersedes,
		Amends:      amends,
		Text:        text,
	}
	if err := ValidateControlRecord(rec); err != nil {
		return ControlRecord{}, err
	}
	return rec, nil
}

func decodeEdgeRecord(obj map[string]json.RawMessage) (EdgeRecord, error) {
	req := []string{"kind", "edge_kind", "from", "to", "relation", "source", "resolved"}
	if err := checkExactKeys(obj, req, []string{"evidence"}); err != nil {
		return EdgeRecord{}, err
	}
	edgeKind, err := decodeString(obj["edge_kind"])
	if err != nil {
		return EdgeRecord{}, err
	}
	from, err := decodeControlKey(obj["from"])
	if err != nil {
		return EdgeRecord{}, err
	}
	to, err := decodeEdgeTarget(edgeKind, obj["to"])
	if err != nil {
		return EdgeRecord{}, err
	}
	relation, err := decodeString(obj["relation"])
	if err != nil {
		return EdgeRecord{}, err
	}
	source, err := decodeString(obj["source"])
	if err != nil {
		return EdgeRecord{}, err
	}
	resolved, err := decodeBool(obj["resolved"])
	if err != nil {
		return EdgeRecord{}, err
	}
	var evidence *string
	if rawEv, hasEv := obj["evidence"]; hasEv {
		ev, evErr := decodeString(rawEv)
		if evErr != nil {
			return EdgeRecord{}, evErr
		}
		evidence = &ev
	}
	rec := EdgeRecord{
		EdgeKind: edgeKind,
		From:     from,
		To:       to,
		Relation: relation,
		Source:   source,
		Resolved: resolved,
		Evidence: evidence,
	}
	if err := ValidateEdgeRecord(rec); err != nil {
		return EdgeRecord{}, err
	}
	return rec, nil
}

func ReadIdentity(r io.Reader) (Identity, error) {
	var out Identity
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
			hdr, hdrErr := decodeIdentityHeader(obj)
			if hdrErr != nil {
				return hdrErr
			}
			out.Header = hdr
			return nil
		}
		if kind == KindHeader {
			return fmt.Errorf("repeated header")
		}
		var tuple []string
		switch kind {
		case KindControl:
			rec, recErr := decodeControlRecord(obj)
			if recErr != nil {
				return recErr
			}
			tuple = identityRowTuple(KindControl, []string{rec.ID.Code, rec.ID.Version, rec.ID.Citation})
			out.Controls = append(out.Controls, rec)
		case KindEdge:
			rec, recErr := decodeEdgeRecord(obj)
			if recErr != nil {
				return recErr
			}
			tuple = identityRowTuple(KindEdge, edgeKeyTuple(rec.From, rec.To, rec.Relation, rec.Source))
			out.Edges = append(out.Edges, rec)
		case KindVersion:
			rec, recErr := decodeVersionRecord(obj)
			if recErr != nil {
				return recErr
			}
			tuple = identityRowTuple(KindVersion, []string{rec.ID.Code, rec.ID.Version})
			out.Versions = append(out.Versions, rec)
		default:
			return fmt.Errorf("unknown kind %q", kind)
		}
		if prevTuple != nil && compareStrings(prevTuple, tuple) >= 0 {
			return fmt.Errorf("out of order or duplicate record")
		}
		prevTuple = tuple
		return nil
	})
	if err != nil {
		return Identity{}, err
	}
	if err := ValidateIdentity(out); err != nil {
		return Identity{}, err
	}
	return out, nil
}
