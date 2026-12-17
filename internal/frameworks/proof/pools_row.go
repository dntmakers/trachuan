//go:build frameworksproof

package proof

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"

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
		return row, fmt.Errorf("read pool row: %w", err)
	}
	if len(raw) > 64<<20 {
		return row, fmt.Errorf("pool row too large")
	}
	canonical, err := exactjson.CanonicalJSON(raw)
	if err != nil {
		return row, fmt.Errorf("decode pool row: %w", err)
	}
	var value any
	if err = json.Unmarshal(canonical, &value); err != nil {
		return row, fmt.Errorf("decode pool row: %w", err)
	}
	if !poolExactShape(value, reflect.TypeOf(row)) {
		return row, fmt.Errorf("invalid pool row shape")
	}
	decoder := json.NewDecoder(bytes.NewReader(canonical))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&row); err != nil {
		return row, fmt.Errorf("decode pool row: %w", err)
	}
	if row.Version != 1 || row.Release == "" || len(row.Bindings) == 0 || row.Membership == nil || row.RuntimeDeltas == nil || row.Snapshot.Versions == nil || row.Snapshot.Controls == nil || row.Snapshot.Chunks == nil {
		return PoolRow{}, fmt.Errorf("incomplete pool row")
	}
	if !validPoolRow(row) {
		return PoolRow{}, fmt.Errorf("invalid pool row")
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
	seen := map[VersionKey]bool{}
	for _, k := range row.Membership {
		if k.Code == "" || k.Version == "" || seen[k] {
			return false
		}
		seen[k] = true
	}
	if len(seen) != len(row.Snapshot.Versions) || ComparePools(row.Snapshot, row.Snapshot, nil) != "" {
		return false
	}
	for _, v := range row.Snapshot.Versions {
		if !seen[v.Key] || !validHash(v.Hash) || v.Released == "" || v.Ordinal <= 0 {
			return false
		}
	}
	for _, r := range row.Snapshot.Controls {
		if r.Key == "" || !validHash(r.Hash) || r.VectorHash != "" {
			return false
		}
	}
	for _, r := range row.Snapshot.Chunks {
		if r.Key == "" || !validHash(r.Hash) || !validHash(r.VectorHash) {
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
	ordered.Controls = append([]PoolRecord{}, ordered.Controls...)
	ordered.Chunks = append([]PoolRecord{}, ordered.Chunks...)
	sortPoolSnapshot(&ordered)
	if !reflect.DeepEqual(ordered.Versions, row.Snapshot.Versions) || !reflect.DeepEqual(ordered.Controls, row.Snapshot.Controls) || !reflect.DeepEqual(ordered.Chunks, row.Snapshot.Chunks) {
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
