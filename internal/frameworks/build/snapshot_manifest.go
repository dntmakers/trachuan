package build

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"danny.vn/trachuan/internal/frameworks/steprecipe"
)

const (
	ocrApprovalsInput     = "trachuan/ocr-approvals.yaml"
	mappingEdgesInput     = "trachuan/mapping-edges.jsonl"
	previousReportInput   = "trachuan/previous-report.json"
	previousIdentityInput = "trachuan/previous-identity.jsonl"
	previousManifestInput = "previous/manifest.json"
	previousSigstoreInput = "previous/manifest.sigstore.json"
)

type lawRelease struct {
	Country       string `json:"country"`
	Rel           string `json:"rel"`
	Sequence      int64  `json:"sequence"`
	ManifestSHA   string `json:"manifest_sha256"`
	DumpSHA       string `json:"dump_sha256"`
	DumpSize      int64  `json:"dump_size"`
	SchemaVersion int    `json:"schema_version"`
}

func predecessorInputs() []string {
	return []string{
		previousReportInput,
		previousIdentityInput,
		previousManifestInput,
		previousSigstoreInput,
	}
}

func snapshotFourExtraInputs() []string {
	return []string{
		mappingEdgesInput,
		previousGoldenInput,
		previousIdentityInput,
		previousManifestInput,
		previousSigstoreInput,
	}
}

func decodeSnapshotManifest(data []byte) (manifest, error) {
	if _, err := steprecipe.CanonicalJSON(data); err != nil {
		return manifest{}, hide("invalid snapshot manifest", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil || root == nil {
		return manifest{}, fmt.Errorf("invalid snapshot manifest")
	}
	for _, key := range []string{"recipe", "inputs", "outputs"} {
		if !isJSONObject(root[key]) {
			return manifest{}, fmt.Errorf("invalid snapshot manifest")
		}
	}
	if steprecipe.ValidateSnapshotRecipe(root["recipe"]) != nil {
		return manifest{}, fmt.Errorf("invalid snapshot recipe")
	}
	var rawOutputs map[string]json.RawMessage
	if err := json.Unmarshal(root["outputs"], &rawOutputs); err != nil {
		return manifest{}, fmt.Errorf("invalid snapshot manifest")
	}
	for _, value := range rawOutputs {
		if trimmed := bytes.TrimSpace(value); len(trimmed) == 0 || trimmed[0] != '"' {
			return manifest{}, fmt.Errorf("invalid snapshot manifest")
		}
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return manifest{}, hide("invalid snapshot manifest", err)
	}
	if m.Recipe.Version == 4 {
		if len(root) != 4 {
			return manifest{}, fmt.Errorf("invalid snapshot manifest")
		}
		rawLaw, ok := root["law_releases"]
		if !ok {
			return manifest{}, fmt.Errorf("snapshot law_releases missing")
		}
		releases, err := decodeLawReleases(rawLaw)
		if err != nil {
			return manifest{}, err
		}
		m.LawReleases = &releases
	} else if len(root) != 3 {
		return manifest{}, fmt.Errorf("invalid snapshot manifest")
	}
	if _, bound := m.Inputs[ocrApprovalsInput]; bound != (m.Recipe.Version == 4) {
		return manifest{}, fmt.Errorf("snapshot OCR approval input mismatch")
	}
	if m.Recipe.Version == 4 {
		for _, key := range fixedSnapshotInputs(4) {
			if _, bound := m.Inputs[key]; !bound {
				return manifest{}, fmt.Errorf("snapshot required input %s missing", key)
			}
		}
		if m.Inputs["sources/frameworks.yaml"] == nil || m.Inputs["gap-kinds.json"] == nil {
			return manifest{}, fmt.Errorf("snapshot required input missing")
		}
		for key, out := range m.Outputs {
			if !isLowerHex64(out) {
				return manifest{}, fmt.Errorf("snapshot output %s invalid", key)
			}
		}
		allowedLawKeys := make(map[string]bool, len(*m.LawReleases)*4)
		for _, entry := range *m.LawReleases {
			for _, key := range lawFrozenInputs(entry.Country) {
				allowedLawKeys[key] = true
				digestPtr, bound := m.Inputs[key]
				if !bound || digestPtr == nil {
					return manifest{}, fmt.Errorf("snapshot law input %s missing", key)
				}
			}
			if *m.Inputs[lawManifestInput(entry.Country)] != entry.ManifestSHA {
				return manifest{}, fmt.Errorf("snapshot law manifest digest mismatch")
			}
		}
		for key := range m.Inputs {
			if isLawSnapshotKey(key) && !allowedLawKeys[key] {
				return manifest{}, fmt.Errorf("snapshot unexpected law input %s", key)
			}
		}
		for key := range m.Outputs {
			if isLawSnapshotKey(key) && !allowedLawKeys[key] {
				return manifest{}, fmt.Errorf("snapshot unexpected law output %s", key)
			}
		}
		for key, digestPtr := range m.Inputs {
			out, outBound := m.Outputs[key]
			if digestPtr == nil {
				if outBound {
					return manifest{}, fmt.Errorf("snapshot output %s mismatch", key)
				}
				continue
			}
			if !isLowerHex64(*digestPtr) || !outBound || out != *digestPtr {
				return manifest{}, fmt.Errorf("snapshot input %s mismatch", key)
			}
		}
		present := 0
		for _, key := range predecessorInputs() {
			if m.Inputs[key] != nil {
				present++
			}
		}
		_, bound := m.Inputs[previousGoldenInput]
		_, output := m.Outputs[previousGoldenInput]
		if bound != output || bound && (present == 0 || m.Inputs[previousGoldenInput] == nil) {
			return manifest{}, fmt.Errorf("snapshot previous golden input mismatch")
		}
		if present != 0 && present != len(predecessorInputs()) {
			return manifest{}, fmt.Errorf("snapshot predecessor inputs incomplete")
		}
		return m, nil
	}
	for _, key := range snapshotFourExtraInputs() {
		if _, bound := m.Inputs[key]; bound {
			return manifest{}, fmt.Errorf("snapshot required input %s mismatch", key)
		}
	}
	for _, key := range append([]string{ocrApprovalsInput}, snapshotFourExtraInputs()...) {
		if _, outBound := m.Outputs[key]; outBound {
			return manifest{}, fmt.Errorf("snapshot output %s forbidden", key)
		}
	}
	return m, nil
}

func expectedLawReleases(version int, frozen *[]lawRelease) *[]lawRelease {
	if version != 4 {
		return nil
	}
	if frozen == nil {
		empty := []lawRelease{}
		return &empty
	}
	cloned := slices.Clone(*frozen)
	return &cloned
}

func equalLawReleases(expected, actual *[]lawRelease) bool {
	if expected == nil && actual == nil {
		return true
	}
	if expected == nil || actual == nil {
		return false
	}
	return slices.Equal(*expected, *actual)
}

func decodeLawReleases(raw json.RawMessage) ([]lawRelease, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, fmt.Errorf("invalid snapshot law_releases")
	}
	var rawEntries []json.RawMessage
	if err := json.Unmarshal(trimmed, &rawEntries); err != nil {
		return nil, fmt.Errorf("invalid snapshot law_releases")
	}
	releases := make([]lawRelease, 0, len(rawEntries))
	prevCountry := ""
	for _, rawEntry := range rawEntries {
		entry, err := decodeLawReleaseEntry(rawEntry)
		if err != nil {
			return nil, err
		}
		if entry.Country <= prevCountry {
			return nil, fmt.Errorf("invalid snapshot law_releases order")
		}
		prevCountry = entry.Country
		releases = append(releases, entry)
	}
	return releases, nil
}

func decodeLawReleaseEntry(raw json.RawMessage) (lawRelease, error) {
	if !isJSONObject(raw) {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || len(fields) != 7 {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	country, ok := decodeJSONString(fields["country"])
	if !ok || !isCountryCode(country) {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	rel, ok := decodeJSONString(fields["rel"])
	if !ok || !isLawReleaseID(rel) {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	sequence, ok := decodePositiveInt64(fields["sequence"])
	if !ok {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	manifestSHA, ok := decodeJSONString(fields["manifest_sha256"])
	if !ok || !isLowerHex64(manifestSHA) {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	dumpSHA, ok := decodeJSONString(fields["dump_sha256"])
	if !ok || !isLowerHex64(dumpSHA) {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	dumpSize, ok := decodePositiveInt64(fields["dump_size"])
	if !ok {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	schemaVersion, ok := decodePositiveInt(fields["schema_version"])
	if !ok {
		return lawRelease{}, fmt.Errorf("invalid snapshot law_releases entry")
	}
	return lawRelease{
		Country:       country,
		Rel:           rel,
		Sequence:      sequence,
		ManifestSHA:   manifestSHA,
		DumpSHA:       dumpSHA,
		DumpSize:      dumpSize,
		SchemaVersion: schemaVersion,
	}, nil
}

func isJSONObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func decodeJSONString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", false
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", false
	}
	return value, true
}

func decodePositiveInt64(raw json.RawMessage) (int64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if !isPositiveDecimal(trimmed) {
		return 0, false
	}
	value, err := strconv.ParseInt(string(trimmed), 10, 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}

func decodePositiveInt(raw json.RawMessage) (int, bool) {
	trimmed := bytes.TrimSpace(raw)
	if !isPositiveDecimal(trimmed) {
		return 0, false
	}
	value, err := strconv.Atoi(string(trimmed))
	if err != nil || value <= 0 {
		return 0, false
	}
	return value, true
}

func isPositiveDecimal(raw []byte) bool {
	if len(raw) == 0 || raw[0] < '1' || raw[0] > '9' {
		return false
	}
	for _, b := range raw[1:] {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}

func isCountryCode(s string) bool {
	return len(s) == 2 && s[0] >= 'a' && s[0] <= 'z' && s[1] >= 'a' && s[1] <= 'z'
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func isLawReleaseID(s string) bool {
	if len(s) < 8 || s[:4] == "0000" {
		return false
	}
	for i := 0; i < 8; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	if _, err := time.Parse("20060102", s[:8]); err != nil {
		return false
	}
	if len(s) == 8 {
		return true
	}
	if s[8] != '_' {
		return false
	}
	return isPositiveDecimal([]byte(s[9:]))
}
