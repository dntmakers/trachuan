//go:build frameworksproof

package proof

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestComparePools(t *testing.T) {
	key := VersionKey{Code: "a", Version: "1"}
	old := PoolSnapshot{Versions: []PoolVersion{{Key: key, Hash: "one"}}, Controls: []PoolRecord{{Version: key, Key: "c", Hash: "one"}}, Chunks: []PoolRecord{{Version: key, Key: "c/body/0", Hash: "one", VectorHash: "v"}}}
	cases := []struct {
		name     string
		change   func(*PoolSnapshot)
		entrants []VersionKey
		want     PoolCode
	}{
		{"equal", func(*PoolSnapshot) {}, nil, ""},
		{"version", func(s *PoolSnapshot) { s.Versions = nil }, nil, PoolMembership},
		{"control", func(s *PoolSnapshot) { s.Controls[0].Hash = "two" }, nil, PoolControl},
		{"chunk", func(s *PoolSnapshot) { s.Chunks[0].Hash = "two" }, nil, PoolChunk},
		{"vector", func(s *PoolSnapshot) { s.Chunks[0].VectorHash = "other" }, nil, PoolVector},
		{"duplicate", func(s *PoolSnapshot) { s.Controls = append(s.Controls, s.Controls[0]) }, nil, PoolControl},
		{"undeclared", func(s *PoolSnapshot) {
			s.Versions = append(s.Versions, PoolVersion{Key: VersionKey{Code: "b", Version: "1"}, Hash: "x"})
		}, nil, PoolMembership},
		{"declared", func(s *PoolSnapshot) {
			s.Versions = append(s.Versions, PoolVersion{Key: VersionKey{Code: "b", Version: "1"}, Hash: "x"})
		}, []VersionKey{{Code: "b", Version: "1"}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := PoolSnapshot{Versions: append([]PoolVersion{}, old.Versions...), Controls: append([]PoolRecord{}, old.Controls...), Chunks: append([]PoolRecord{}, old.Chunks...)}
			tc.change(&s)
			if got := ComparePools(old, s, tc.entrants); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestComparePools_MissingEmptyHash(t *testing.T) {
	old := PoolSnapshot{Versions: []PoolVersion{{Key: VersionKey{Code: "alpha", Version: "1"}}}}
	if got := ComparePools(old, PoolSnapshot{}, nil); got != PoolMembership {
		t.Fatalf("got %q", got)
	}
}

func TestComparePools_RelativeVersionOrder(t *testing.T) {
	a := VersionKey{Code: "alpha", Version: "1"}
	b := VersionKey{Code: "alpha", Version: "2"}
	c := VersionKey{Code: "alpha", Version: "3"}
	old := PoolSnapshot{Versions: []PoolVersion{{Key: a, Hash: "a", Released: "2099-01-01", Ordinal: 1}, {Key: b, Hash: "b", Released: "2099-01-01", Ordinal: 2}}}
	next := PoolSnapshot{Versions: []PoolVersion{{Key: a, Hash: "a", Released: "2099-01-01", Ordinal: 2}, {Key: b, Hash: "b", Released: "2099-01-01", Ordinal: 3}, {Key: c, Hash: "c", Released: "2099-01-01", Ordinal: 1}}}
	if got := ComparePools(old, next, []VersionKey{c}); got != "" {
		t.Fatalf("relative order changed: %q", got)
	}
	next.Versions[0].Ordinal = 4
	if got := ComparePools(old, next, []VersionKey{c}); got != PoolMembership {
		t.Fatalf("got %q", got)
	}
}

func TestDecodePoolRow_Closed(t *testing.T) {
	hash := strings.Repeat("a", 64)
	key := VersionKey{Code: "alpha", Version: "1"}
	row := PoolRow{Version: 1, Release: "20990101", Bindings: map[string]PoolBinding{"dump": {Size: 1, SHA256: hash}}, Membership: []VersionKey{key}, RuntimeDeltas: []PoolRuntimeDelta{}, Snapshot: PoolSnapshot{Versions: []PoolVersion{{Key: key, Hash: hash, Released: "2099-01-01", Ordinal: 1}}, Controls: []PoolRecord{}, Chunks: []PoolRecord{}}}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodePoolRow(strings.NewReader(string(raw))); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{`{}`, `{"unexpected":true}`, `{} {}`, strings.Replace(string(raw), `"release":`, `"release":"x","release":`, 1), strings.Replace(string(raw), hash, "wrong", 1)} {
		if _, err := DecodePoolRow(strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}
