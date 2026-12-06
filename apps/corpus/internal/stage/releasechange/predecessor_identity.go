package releasechange

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"danny.vn/trachuan/internal/releasechanges"
)

type ValidatedIdentity struct {
	validated bool
	header    IdentityHeader
	sha256    string
	bytes     int64
}

func (v ValidatedIdentity) Validated() bool        { return v.validated }
func (v ValidatedIdentity) SHA256() string         { return v.sha256 }
func (v ValidatedIdentity) Bytes() int64           { return v.bytes }
func (v ValidatedIdentity) Header() IdentityHeader { return v.header }

func ValidateIdentityStream(r io.Reader) (ValidatedIdentity, error) {
	if r == nil {
		return ValidatedIdentity{}, refuse("identity.jsonl stream is missing")
	}
	h := sha256.New()
	lr := &io.LimitedReader{R: io.TeeReader(r, h), N: IdentitySizeLimit + 1}
	br := bufio.NewReaderSize(lr, 1<<16)
	line, eof, err := readBoundedIdentityLine(br)
	if err != nil {
		return ValidatedIdentity{}, err
	}
	if eof {
		return ValidatedIdentity{}, refuse("identity.jsonl has no header")
	}
	header, err := parseIdentityHeaderLine(line)
	if err != nil {
		return ValidatedIdentity{}, err
	}
	presentDocs := map[string]bool{}
	relationDigests := map[[sha256.Size]byte]struct{}{}
	var (
		lastSection    string
		hasDoc         bool
		lastDocKey     string
		hasProv        bool
		lastProvKey    string
		lastProvAnchor string
		hasRel         bool
		lastRelID      []byte
	)
	for {
		line, eof, err = readBoundedIdentityLine(br)
		if err != nil {
			return ValidatedIdentity{}, err
		}
		if eof {
			break
		}
		if lr.N <= 0 {
			return ValidatedIdentity{}, refuse("identity.jsonl exceeds size limit")
		}
		if err = preflightIdentityLine(line); err != nil {
			return ValidatedIdentity{}, err
		}
		var obj projectionRecord
		if err = json.Unmarshal(line, &obj); err != nil {
			return ValidatedIdentity{}, refuse("decode identity line: %v", err)
		}
		kindRaw, ok := obj["type"]
		if !ok {
			return ValidatedIdentity{}, refuse("identity line missing type")
		}
		var kind string
		if err = json.Unmarshal(kindRaw, &kind); err != nil {
			return ValidatedIdentity{}, refuse("invalid identity record type")
		}
		if kind != recordDocument && kind != recordProvision && kind != recordRelation {
			return ValidatedIdentity{}, refuse("unknown identity record type %q", kind)
		}
		if kind < lastSection {
			return ValidatedIdentity{}, refuse("identity record %s follows %s", kind, lastSection)
		}
		lastSection = kind
		switch kind {
		case recordDocument:
			key, absent, docErr := validateIdentityDocumentLine(line, obj)
			if docErr != nil {
				return ValidatedIdentity{}, docErr
			}
			if hasDoc && key <= lastDocKey {
				return ValidatedIdentity{}, refuse("identity document %s follows %s", key, lastDocKey)
			}
			hasDoc, lastDocKey = true, key
			if !absent {
				presentDocs[key] = true
			}
		case recordProvision:
			key, anchor, provErr := validateIdentityProvisionLine(line, obj)
			if provErr != nil {
				return ValidatedIdentity{}, provErr
			}
			if !presentDocs[key] {
				return ValidatedIdentity{}, refuse("identity provision %s has no document line", key)
			}
			if hasProv && (key < lastProvKey || (key == lastProvKey && anchor <= lastProvAnchor)) {
				return ValidatedIdentity{}, refuse("identity provision %s %s is out of order", key, anchor)
			}
			hasProv, lastProvKey, lastProvAnchor = true, key, anchor
		case recordRelation:
			relID, digest, relErr := validateIdentityRelationLine(line, obj)
			if relErr != nil {
				return ValidatedIdentity{}, relErr
			}
			if hasRel && bytes.Compare(relID, lastRelID) <= 0 {
				return ValidatedIdentity{}, refuse("identity relations are out of order or duplicated")
			}
			if _, exists := relationDigests[digest]; exists {
				return ValidatedIdentity{}, refuse("duplicate identity relation")
			}
			relationDigests[digest] = struct{}{}
			hasRel, lastRelID = true, relID
		}
	}
	if lr.N <= 0 {
		return ValidatedIdentity{}, refuse("identity.jsonl exceeds size limit")
	}
	totalBytes := (IdentitySizeLimit + 1) - lr.N
	return ValidatedIdentity{
		validated: true,
		header:    header,
		sha256:    hex.EncodeToString(h.Sum(nil)),
		bytes:     totalBytes,
	}, nil
}

func CheckIdentityBindings(identity ValidatedIdentity, manifest VerifiedManifest) error {
	if !identity.validated {
		return refuse("unvalidated predecessor identity")
	}
	if !manifest.HasEvidence {
		return refuse("unexpected identity for signed manifest without evidence")
	}
	if identity.sha256 != manifest.IdentitySHA256 {
		return refuse("predecessor %s identity hash differs from signed manifest", manifest.Rel)
	}
	if identity.header.Schema != summarySchema {
		return refuse("predecessor %s identity schema %d is not %d", manifest.Rel, identity.header.Schema, summarySchema)
	}
	want := IdentityBindings{
		Rel:                 manifest.Rel,
		DumpSHA256:          hashPrefix + manifest.DumpSHA256,
		BuildArtifactSHA256: hashPrefix + manifest.BuildArtifactSHA256,
		ReportSHA256:        hashPrefix + manifest.ReportSHA256,
	}
	if identity.header.Bindings != want {
		return refuse("predecessor %s identity bindings differ from signed manifest", manifest.Rel)
	}
	return nil
}

func readBoundedIdentityLine(br *bufio.Reader) ([]byte, bool, error) {
	var line []byte
	for {
		frag, err := br.ReadSlice('\n')
		line = append(line, frag...)
		if len(line) > lineLimit+1 {
			return nil, false, refuse("identity line exceeds %d bytes", lineLimit)
		}
		if err == nil {
			line = bytes.TrimSuffix(line, []byte{'\n'})
			if len(line) > lineLimit {
				return nil, false, refuse("identity line exceeds %d bytes", lineLimit)
			}
			if len(line) == 0 {
				return nil, false, refuse("empty line in identity.jsonl")
			}
			return line, false, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(line) == 0 {
				return nil, true, nil
			}
			if len(line) > lineLimit {
				return nil, false, refuse("identity line exceeds %d bytes", lineLimit)
			}
			return line, false, nil
		}
		return nil, false, fmt.Errorf("read identity.jsonl: %w", err)
	}
}

func preflightIdentityLine(line []byte) error {
	if err := PreflightOptInProofJSON(line); err != nil {
		return refuse("invalid identity JSON: %v", err)
	}
	if _, err := releasechanges.CanonicalPayload(line); err != nil {
		return refuse("invalid identity JSON: %v", err)
	}
	return nil
}

func parseIdentityHeaderLine(line []byte) (IdentityHeader, error) {
	if err := preflightIdentityLine(line); err != nil {
		return IdentityHeader{}, err
	}
	var obj projectionRecord
	if err := json.Unmarshal(line, &obj); err != nil {
		return IdentityHeader{}, refuse("decode identity header: %v", err)
	}
	schema := objectSchema{"schema": required("int"), "bindings": required("identity_bindings")}
	if err := validateIdentityObject(obj, schema); err != nil {
		return IdentityHeader{}, refuse("invalid identity header: %v", err)
	}
	var header IdentityHeader
	if err := StrictDecode(line, &header); err != nil {
		return IdentityHeader{}, refuse("decode identity header: %v", err)
	}
	if header.Schema != summarySchema {
		return IdentityHeader{}, refuse("identity schema %d is not %d", header.Schema, summarySchema)
	}
	if err := ValidateHistoricalRelease(header.Bindings.Rel); err != nil {
		return IdentityHeader{}, err
	}
	for _, h := range []string{header.Bindings.DumpSHA256, header.Bindings.BuildArtifactSHA256, header.Bindings.ReportSHA256} {
		if !validFindingHash(h) {
			return IdentityHeader{}, refuse("invalid identity header binding digest")
		}
	}
	return header, nil
}

func validateIdentityObject(obj projectionRecord, schema objectSchema) error {
	for name := range obj {
		if _, ok := schema[name]; !ok {
			return fmt.Errorf("unknown field %s", name)
		}
	}
	for name, field := range schema {
		raw, ok := obj[name]
		if !ok {
			if field.required {
				return fmt.Errorf("missing field %s", name)
			}
			continue
		}
		if field.kind == "identity_bindings" {
			var nested projectionRecord
			if string(raw) == "null" || json.Unmarshal(raw, &nested) != nil || nested == nil {
				return fmt.Errorf("field %s: expected object", name)
			}
			bindingSchema := objectSchema{"rel": required("string"), "dump_sha256": required("string"), "build_artifact_sha256": required("string"), "report_sha256": required("string")}
			if err := validateObjectSchema(nested, bindingSchema); err != nil {
				return fmt.Errorf("field %s: %w", name, err)
			}
			continue
		}
		if err := validateSchemaValue(raw, field.kind); err != nil {
			return fmt.Errorf("field %s: %w", name, err)
		}
	}
	return nil
}

func validateIdentityDocumentLine(line []byte, obj projectionRecord) (string, bool, error) {
	if _, hasAbsent := obj["absent"]; hasAbsent {
		schema := objectSchema{"type": required("string"), "key": required("string"), "absent": required("bool")}
		if err := validateObjectSchema(obj, schema); err != nil {
			return "", false, refuse("invalid absent document line: %v", err)
		}
		var doc absentLine
		if err := StrictDecode(line, &doc); err != nil || doc.Key == "" || !doc.Absent {
			return "", false, refuse("invalid absent document line")
		}
		return doc.Key, true, nil
	}
	schema := objectSchema{
		"type":              required("string"),
		"key":               required("string"),
		"number_norm":       required("string"),
		"status_class":      required("string"),
		"eff_from":          required("nullable_string"),
		"eff_to":            required("nullable_string"),
		"is_current":        required("bool"),
		"validity_conflict": required("bool"),
		"text_source":       required("string"),
		"text_complete":     required("bool"),
		"baseline":          optionalField("bool"),
	}
	if err := validateObjectSchema(obj, schema); err != nil {
		return "", false, refuse("invalid document line: %v", err)
	}
	var doc documentLine
	if err := StrictDecode(line, &doc); err != nil || doc.Key == "" {
		return "", false, refuse("invalid document line")
	}
	if _, hasBaseline := obj["baseline"]; hasBaseline && !doc.Baseline {
		return "", false, refuse("document line baseline must be true when present")
	}
	return doc.Key, false, nil
}

func validateIdentityProvisionLine(line []byte, obj projectionRecord) (string, string, error) {
	schema := objectSchema{
		"type":        required("string"),
		"key":         required("string"),
		"anchor":      required("string"),
		"parent":      required("nullable_string"),
		"ambiguous":   optionalField("bool"),
		"text_sha256": required("string"),
		"nodes":       required("strings"),
		"validity":    required("validities"),
	}
	if err := validateObjectSchema(obj, schema); err != nil {
		return "", "", refuse("invalid provision line: %v", err)
	}
	var prov provisionLine
	if err := StrictDecode(line, &prov); err != nil || prov.Key == "" || prov.Anchor == "" {
		return "", "", refuse("invalid provision line")
	}
	if _, hasAmbig := obj["ambiguous"]; hasAmbig && !prov.Ambiguous {
		return "", "", refuse("provision line ambiguous must be true when present")
	}
	if !validFindingHash(prov.TextSHA256) {
		return "", "", refuse("provision line has invalid text_sha256")
	}
	for i := 1; i < len(prov.Nodes); i++ {
		if prov.Nodes[i] <= prov.Nodes[i-1] {
			return "", "", refuse("provision nodes are not uniquely sorted")
		}
	}
	return prov.Key, prov.Anchor, nil
}

func validateIdentityRelationLine(line []byte, obj projectionRecord) ([]byte, [sha256.Size]byte, error) {
	var empty [sha256.Size]byte
	if err := validateRelationSchema(obj, false); err != nil {
		return nil, empty, refuse("invalid relation line: %v", err)
	}
	var rel relationLine
	if err := StrictDecode(line, &rel); err != nil || rel.Count < 1 {
		return nil, empty, refuse("invalid relation line")
	}
	identity, err := encodeLine(rel.relationIdentity)
	if err != nil {
		return nil, empty, refuse("encode relation identity: %v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	if _, err = dec.Token(); err != nil {
		return nil, empty, refuse("decode relation object: %v", err)
	}
	for dec.More() {
		offset := dec.InputOffset()
		key, tokenErr := dec.Token()
		if tokenErr != nil {
			return nil, empty, refuse("decode relation member: %v", tokenErr)
		}
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil {
			return nil, empty, refuse("decode relation value: %v", err)
		}
		if key == "count" {
			if dec.More() {
				return nil, empty, refuse("identity relation count must be last")
			}
			return line[:offset], sha256.Sum256(identity), nil
		}
	}
	return nil, empty, refuse("identity relation missing count")
}
