//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"sort"
	"strconv"

	"danny.vn/trachuan/internal/exactjson"
)

type PoolBinding struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type PoolRuntimeDelta struct {
	Name     string `json:"name"`
	Previous string `json:"previous"`
	Current  string `json:"current"`
}
type PoolRow struct {
	Version       int                    `json:"version"`
	Release       string                 `json:"release"`
	Bindings      map[string]PoolBinding `json:"bindings"`
	Membership    []VersionKey           `json:"membership"`
	RuntimeDeltas []PoolRuntimeDelta     `json:"runtime_deltas"`
	Snapshot      PoolSnapshot           `json:"snapshot"`
}

func DecodePoolRow(r io.Reader) (PoolRow, error) {
	var row PoolRow
	raw, err := io.ReadAll(io.LimitReader(r, 64<<20+1))
	if err != nil {
		return row, fail(CodeIO, err)
	}
	if len(raw) > 64<<20 {
		return row, errPoolEvidence
	}
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return PoolRow{}, fail(CodeEvidence, err)
	}
	var value any
	if err = json.Unmarshal(canonical, &value); err != nil {
		return PoolRow{}, fail(CodeEvidence, err)
	}
	if !poolExactShape(value, reflect.TypeOf(row)) {
		return row, errPoolEvidence
	}
	decoder := json.NewDecoder(bytes.NewReader(canonical))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&row); err != nil {
		return PoolRow{}, fail(CodeEvidence, err)
	}
	if row.Version != 1 || row.Release == "" || len(row.Bindings) == 0 || row.Membership == nil || row.RuntimeDeltas == nil || row.Snapshot.Versions == nil || row.Snapshot.Frameworks == nil || row.Snapshot.Membership == nil || row.Snapshot.LawBasis == nil || row.Snapshot.Mappings == nil || row.Snapshot.Unresolved == nil || row.Snapshot.Controls == nil || row.Snapshot.Chunks == nil {
		return PoolRow{}, errPoolEvidence
	}
	if err = checkPoolDates(row.Snapshot); err != nil {
		return PoolRow{}, err
	}
	if !validPoolRow(row) {
		return PoolRow{}, errPoolEvidence
	}
	return row, nil
}

func validPoolRow(row PoolRow) bool {
	validHash := func(s string) bool {
		b, err := hex.DecodeString(s)
		return err == nil && len(b) == 32 && s == hex.EncodeToString(b)
	}
	for name, binding := range row.Bindings {
		if name == "" || binding.Size < 0 || !validHash(binding.SHA256) {
			return false
		}
	}
	if !validPoolRecipes(row.Snapshot) {
		return false
	}
	seen := map[VersionKey]bool{}
	for _, k := range row.Membership {
		if k.Code == "" || k.Version == "" || seen[k] {
			return false
		}
		seen[k] = true
	}
	if len(seen) != len(row.Snapshot.Versions) {
		return false
	}
	for _, v := range row.Snapshot.Versions {
		if !seen[v.Key] || !validHash(v.Hash) || !validPoolDate(v.Released) || v.Ordinal <= 0 {
			return false
		}
	}
	for _, group := range [][]PoolRecord{row.Snapshot.Frameworks, row.Snapshot.LawBasis, row.Snapshot.Membership, row.Snapshot.Unresolved, row.Snapshot.Controls} {
		for _, r := range group {
			if r.Key == "" || !validHash(r.Hash) || r.VectorHash != "" {
				return false
			}
		}
	}
	for _, r := range append(append([]PoolRecord{}, row.Snapshot.Frameworks...), row.Snapshot.LawBasis...) {
		if r.Version != (VersionKey{}) {
			return false
		}
	}
	for _, m := range row.Snapshot.Mappings {
		if m.Owner.Code == "" || m.Owner.Version == "" || (m.Target.Code == "") != (m.Target.Version == "") || m.Key == "" || m.RelaxedKey == "" || !validHash(m.Hash) || m.EvidenceHash != "" && !validHash(m.EvidenceHash) {
			return false
		}
	}
	controls := make(map[VersionKey]map[string]bool)
	for _, r := range row.Snapshot.Controls {
		if controls[r.Version] == nil {
			controls[r.Version] = map[string]bool{}
		}
		controls[r.Version][r.Key] = true
	}
	for _, r := range row.Snapshot.Chunks {
		if r.Key.Handle == "" || (r.Key.Index != "body" && r.Key.Index != "public") || r.Key.Ordinal < 0 || (r.Key.Index == "public" && r.Key.Ordinal != 0) || !controls[r.Version][r.Key.Handle] || !validHash(r.Hash) || !validHash(r.VectorHash) {
			return false
		}
	}
	for i, d := range row.RuntimeDeltas {
		if d.Name == "" || d.Previous == "" || d.Current == "" || i > 0 && row.RuntimeDeltas[i-1].Name >= d.Name {
			return false
		}
	}
	ordered := row.Snapshot
	ordered.Versions = append([]PoolVersion{}, ordered.Versions...)
	ordered.Frameworks = append([]PoolRecord{}, ordered.Frameworks...)
	ordered.LawBasis = append([]PoolRecord{}, ordered.LawBasis...)
	ordered.Mappings = append([]PoolMapping{}, ordered.Mappings...)
	ordered.Unresolved = append([]PoolRecord{}, ordered.Unresolved...)
	ordered.Membership = append([]PoolRecord{}, ordered.Membership...)
	ordered.Controls = append([]PoolRecord{}, ordered.Controls...)
	ordered.Chunks = append([]PoolChunkRecord{}, ordered.Chunks...)
	sortPoolSnapshot(&ordered)
	if !reflect.DeepEqual(ordered.Frameworks, row.Snapshot.Frameworks) || !reflect.DeepEqual(ordered.LawBasis, row.Snapshot.LawBasis) || !reflect.DeepEqual(ordered.Mappings, row.Snapshot.Mappings) || !reflect.DeepEqual(ordered.Unresolved, row.Snapshot.Unresolved) {
		return false
	}
	if !reflect.DeepEqual(ordered.Versions, row.Snapshot.Versions) || !reflect.DeepEqual(ordered.Membership, row.Snapshot.Membership) || !reflect.DeepEqual(ordered.Controls, row.Snapshot.Controls) || !reflect.DeepEqual(ordered.Chunks, row.Snapshot.Chunks) {
		return false
	}
	return sort.SliceIsSorted(row.Membership, func(i, j int) bool {
		a, b := row.Membership[i], row.Membership[j]
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Version < b.Version
	})
}
func samePoolMappings(old, next []PoolMapping, entrants map[VersionKey]bool) bool {
	type mappingKey struct {
		owner VersionKey
		key   string
	}
	collect := func(records []PoolMapping) (map[mappingKey]string, map[mappingKey]int, bool) {
		exact := map[mappingKey]string{}
		relaxed := map[mappingKey]int{}
		seen := map[mappingKey]bool{}
		for _, r := range records {
			canonical, relaxedKey, ok := poolMappingKeys(r)
			if !ok {
				return nil, nil, false
			}
			key := mappingKey{r.Owner, canonical}
			if seen[key] {
				return nil, nil, false
			}
			seen[key] = true
			if entrants[r.Owner] {
				continue
			}
			if entrants[r.Target] {
				relaxed[mappingKey{r.Owner, relaxedKey}]++
			} else {
				exact[key] = r.Hash + ":" + r.EvidenceHash
			}
		}
		return exact, relaxed, true
	}
	a, ar, ok := collect(old)
	if !ok {
		return false
	}
	b, br, ok := collect(next)
	if !ok {
		return false
	}
	return reflect.DeepEqual(a, b) && reflect.DeepEqual(ar, br)
}

func poolRecordIdentity(key string, code PoolCode) (string, bool) {
	if code != PoolMembership {
		return key, true
	}
	var parts []json.RawMessage
	if err := json.Unmarshal([]byte(key), &parts); err != nil || len(parts) == 0 {
		return "", false
	}
	canonical, err := exactjson.CanonicalJSON([]byte(key))
	return string(canonical), err == nil
}

func poolMappingKeys(m PoolMapping) (string, string, bool) {
	var parts []json.RawMessage
	if err := json.Unmarshal([]byte(m.Key), &parts); err != nil || len(parts) != 10 {
		return "", "", false
	}
	var code, version string
	if json.Unmarshal(parts[2], &code) != nil || json.Unmarshal(parts[3], &version) != nil || (VersionKey{Code: code, Version: version}) != m.Target {
		return "", "", false
	}
	relaxed := append(append([]json.RawMessage{}, parts[:4]...), parts[5:]...)
	encoded, err := json.Marshal(relaxed)
	if err != nil {
		return "", "", false
	}
	canonical, err := exactjson.CanonicalJSON([]byte(m.Key))
	if err != nil {
		return "", "", false
	}
	expected, err := exactjson.CanonicalJSON(encoded)
	if err != nil {
		return "", "", false
	}
	supplied, err := exactjson.CanonicalJSON([]byte(m.RelaxedKey))
	if err != nil || !bytes.Equal(expected, supplied) {
		return "", "", false
	}
	return string(canonical), string(expected), true
}

func poolExactShape(v any, t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Struct:
		m, ok := v.(map[string]any)
		if !ok || len(m) != t.NumField() {
			return false
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			x, ok := m[f.Tag.Get("json")]
			if !ok || !poolExactShape(x, f.Type) {
				return false
			}
		}
		return true
	case reflect.Slice:
		a, ok := v.([]any)
		if !ok {
			return false
		}
		for _, x := range a {
			if !poolExactShape(x, t.Elem()) {
				return false
			}
		}
		return true
	case reflect.Map:
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		for _, x := range m {
			if !poolExactShape(x, t.Elem()) {
				return false
			}
		}
		return true
	default:
		return v != nil
	}
}

func checkPoolDates(snapshot PoolSnapshot) error {
	for _, version := range snapshot.Versions {
		if !validPoolDate(version.Released) {
			return fail(CodeBinding, errors.New("release date is neither a date nor open"))
		}
	}
	return nil
}

func validPoolDate(s string) bool {
	_, ok := poolDateKey(s)
	return ok
}

func poolDateKey(s string) (int64, bool) {
	if s == "-infinity" {
		return math.MinInt64, true
	}
	n, err := strconv.ParseInt(s, 10, 32)
	return n, err == nil && strconv.FormatInt(n, 10) == s
}
