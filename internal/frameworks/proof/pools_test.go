//go:build frameworksproof

package proof

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestComparePools(t *testing.T) {
	key := VersionKey{Code: "a", Version: "1"}
	old := PoolSnapshot{Versions: []PoolVersion{{Key: key, Hash: "one", Released: "1"}}, Controls: []PoolRecord{{Version: key, Key: "c", Hash: "one"}}, Chunks: []PoolChunkRecord{{Version: key, Key: PoolChunkKey{Handle: "c", Index: "body"}, Hash: "one", VectorHash: "v"}}}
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
			s.Versions = append(s.Versions, PoolVersion{Key: VersionKey{Code: "b", Version: "1"}, Hash: "x", Released: "1"})
		}, nil, PoolMembership},
		{"declared", func(s *PoolSnapshot) {
			s.Versions = append(s.Versions, PoolVersion{Key: VersionKey{Code: "b", Version: "1"}, Hash: "x", Released: "1"})
		}, []VersionKey{{Code: "b", Version: "1"}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := PoolSnapshot{Versions: append([]PoolVersion{}, old.Versions...), Controls: append([]PoolRecord{}, old.Controls...), Chunks: append([]PoolChunkRecord{}, old.Chunks...)}
			tc.change(&s)
			if got := ComparePools(old, s, tc.entrants); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestDecodePoolRow_OrphanMappingOwner(t *testing.T) {
	hash := strings.Repeat("a", 64)
	key := VersionKey{Code: "alpha", Version: "1"}
	s := PoolSnapshot{SchemaVersion: 2, ParseVersion: 7, Versions: []PoolVersion{{Key: key, Hash: hash, Released: "36160", Ordinal: 1}}, Frameworks: []PoolRecord{}, Membership: []PoolRecord{}, LawBasis: []PoolRecord{}, Unresolved: []PoolRecord{}, Controls: []PoolRecord{}, Chunks: []PoolChunkRecord{}, Mappings: []PoolMapping{{Owner: VersionKey{Code: "missing", Version: "1"}, Target: key, Key: `["cross_version","A","alpha","1","B",null,null,null,"related","invented"]`, RelaxedKey: `["cross_version","A","alpha","1",null,null,null,"related","invented"]`, Hash: hash}}}
	row := PoolRow{Version: 1, Release: "20990101", Bindings: map[string]PoolBinding{"dump": {Size: 1, SHA256: hash}}, Membership: []VersionKey{key}, RuntimeDeltas: []PoolRuntimeDelta{}, Snapshot: s}
	encoded, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePoolRow(strings.NewReader(string(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	if got := ComparePools(decoded.Snapshot, decoded.Snapshot, nil); got != PoolMembership {
		t.Fatalf("orphan owner: %q", got)
	}
}

func TestComparePools_OrphanMappingOwner(t *testing.T) {
	owner := VersionKey{Code: "missing", Version: "1"}
	s := PoolSnapshot{Versions: []PoolVersion{{Key: VersionKey{Code: "alpha", Version: "1"}, Hash: "v", Released: "1"}}, Mappings: []PoolMapping{{Owner: owner, Target: VersionKey{Code: "beta", Version: "1"}, Key: `["cross_version","A","beta","1","B",null,null,null,"related","invented"]`, RelaxedKey: `["cross_version","A","beta","1",null,null,null,"related","invented"]`, Hash: "h"}}}
	if got := ComparePools(s, s, nil); got != PoolMembership {
		t.Fatalf("orphan mapping owner: %q", got)
	}
}

func TestComparePools_DuplicateMembershipKeySpellings(t *testing.T) {
	key := VersionKey{Code: "alpha", Version: "1"}
	snapshot := PoolSnapshot{Versions: []PoolVersion{{Key: key, Hash: "v", Released: "1"}}, Membership: []PoolRecord{
		{Version: key, Key: `["source_file","a","hash"]`, Hash: "a"},
		{Version: key, Key: `[ "source_file", "a", "hash" ]`, Hash: "a"},
	}}
	if got := ComparePools(snapshot, snapshot, nil); got != PoolMembership {
		t.Fatalf("duplicate membership got %q", got)
	}
}

func TestComparePools_DuplicateMappingKeySpellings(t *testing.T) {
	owner := VersionKey{Code: "alpha", Version: "1"}
	old := PoolSnapshot{Versions: []PoolVersion{{Key: owner, Hash: "v", Released: "1"}}, Mappings: []PoolMapping{
		{Owner: owner, Target: owner, Key: `["within_version","A","alpha","1","B",null,null,null,"related","invented"]`, RelaxedKey: `["within_version","A","alpha","1",null,null,null,"related","invented"]`, Hash: "a"},
		{Owner: owner, Target: owner, Key: `[ "within_version", "A", "alpha", "1", "B", null, null, null, "related", "invented" ]`, RelaxedKey: `["within_version","A","alpha","1",null,null,null,"related","invented"]`, Hash: "a"},
	}}
	if got := ComparePools(old, old, nil); got != PoolControl {
		t.Fatalf("duplicate mapping got %q", got)
	}
}

func TestComparePools_EntrantMappings(t *testing.T) {
	owner := VersionKey{Code: "alpha", Version: "1"}
	entrant := VersionKey{Code: "beta", Version: "1"}
	relaxed := `["cross_version","A","beta","1",null,null,null,"related","invented"]`
	old := PoolSnapshot{Versions: []PoolVersion{{Key: owner, Hash: "v", Released: "1"}}, Mappings: []PoolMapping{{Owner: owner, Target: entrant, Key: `["cross_version","A","beta","1","old",null,null,null,"related","invented"]`, Hash: "old", RelaxedKey: relaxed, EvidenceHash: "old-evidence"}}}
	next := PoolSnapshot{Versions: []PoolVersion{{Key: owner, Hash: "v", Released: "1"}, {Key: entrant, Hash: "new", Released: "1"}}, Mappings: []PoolMapping{{Owner: owner, Target: entrant, Key: `["cross_version","A","beta","1","new",null,null,null,"related","invented"]`, Hash: "new", RelaxedKey: relaxed, EvidenceHash: "new-evidence"}}}
	if got := ComparePools(old, next, []VersionKey{entrant}); got != "" {
		t.Fatalf("entrant canonicalization: %q", got)
	}
	next.Mappings[0].RelaxedKey = "changed"
	if got := ComparePools(old, next, []VersionKey{entrant}); got != PoolControl {
		t.Fatalf("changed mapping: %q", got)
	}
	next.Mappings[0].RelaxedKey = relaxed
	next.Mappings = append(next.Mappings, next.Mappings[0])
	if got := ComparePools(old, next, []VersionKey{entrant}); got != PoolControl {
		t.Fatalf("duplicate mapping: %q", got)
	}
	next.Mappings[1].Key = `["cross_version","A","beta","1","other",null,null,null,"related","invented"]`
	if got := ComparePools(old, next, []VersionKey{entrant}); got != PoolControl {
		t.Fatalf("split mapping: %q", got)
	}
	next.Mappings = next.Mappings[:1]
	next.InvalidGaps = true
	if got := ComparePools(old, next, []VersionKey{entrant}); got != PoolMembership {
		t.Fatalf("invalid gap: %q", got)
	}
}

func TestComparePools_DuplicateStableKeys(t *testing.T) {
	key := VersionKey{Code: "alpha", Version: "1"}
	version := PoolVersion{Key: key, Hash: "v", Released: "1"}
	record := PoolRecord{Version: key, Key: "x", Hash: "h"}
	chunk := PoolChunkRecord{Version: key, Key: PoolChunkKey{Handle: "x", Index: "body"}, Hash: "h", VectorHash: "v"}
	cases := []struct {
		snapshot PoolSnapshot
		want     PoolCode
	}{
		{PoolSnapshot{Versions: []PoolVersion{version, version}}, PoolMembership},
		{PoolSnapshot{Versions: []PoolVersion{version}, Membership: []PoolRecord{record, record}}, PoolMembership},
		{PoolSnapshot{Versions: []PoolVersion{version}, Controls: []PoolRecord{record, record}}, PoolControl},
		{PoolSnapshot{Versions: []PoolVersion{version}, Chunks: []PoolChunkRecord{chunk, chunk}}, PoolChunk},
	}
	for _, tc := range cases {
		if got := ComparePools(tc.snapshot, tc.snapshot, nil); got != tc.want {
			t.Fatalf("got %q want %q", got, tc.want)
		}
	}
}

func TestComparePools_ChunkPrecedesVector(t *testing.T) {
	key := VersionKey{Code: "alpha", Version: "1"}
	old := PoolSnapshot{Versions: []PoolVersion{{Key: key, Hash: "version", Released: "1"}}, Chunks: []PoolChunkRecord{
		{Version: key, Key: PoolChunkKey{Handle: "a", Index: "body"}, Hash: "posting", VectorHash: "vector"},
		{Version: key, Key: PoolChunkKey{Handle: "b", Index: "body"}, Hash: "posting", VectorHash: "vector"},
	}}
	next := PoolSnapshot{Versions: old.Versions, Chunks: append([]PoolChunkRecord{}, old.Chunks...)}
	next.Chunks[0].Hash = "changed"
	next.Chunks[1].VectorHash = "changed"
	for i := 0; i < 1000; i++ {
		if got := ComparePools(old, next, nil); got != PoolChunk {
			t.Fatalf("iteration %d: got %q, want %q", i, got, PoolChunk)
		}
	}
}

func TestComparePools_MissingEmptyHash(t *testing.T) {
	old := PoolSnapshot{Versions: []PoolVersion{{Key: VersionKey{Code: "alpha", Version: "1"}}}}
	if got := ComparePools(old, PoolSnapshot{}, nil); got != PoolMembership {
		t.Fatalf("got %q", got)
	}
}

func TestPoolDateLess_DayKeys(t *testing.T) {
	for _, pair := range [][2]string{{"-infinity", "-100"}, {"-20", "-2"}, {"-1", "0"}, {"9", "10"}, {"99999", "100000"}} {
		if !poolDateLess(pair[0], pair[1]) || poolDateLess(pair[1], pair[0]) {
			t.Fatalf("wrong date order: %q, %q", pair[0], pair[1])
		}
	}
}

func TestComparePools_DateOrdering(t *testing.T) {
	a := VersionKey{Code: "alpha", Version: "a"}
	b := VersionKey{Code: "alpha", Version: "b"}
	for _, dates := range [][4]string{{"-infinity", "-730485", "-2922315", "-730485"}, {"9", "10", "-1", "9"}, {"36160", "108842265", "4381", "36160"}} {
		old := []PoolVersion{{Key: a, Released: dates[0], Ordinal: 1}, {Key: b, Released: dates[1], Ordinal: 1}}
		next := []PoolVersion{{Key: a, Released: dates[2], Ordinal: 1}, {Key: b, Released: dates[3], Ordinal: 1}}
		if !samePoolVersionOrder(old, next, map[VersionKey]string{a: "a", b: "b"}) {
			t.Fatalf("order changed for %v", dates)
		}
	}
}

func TestComparePools_InvalidDateKeyFailsOrder(t *testing.T) {
	a := VersionKey{Code: "alpha", Version: "a"}
	b := VersionKey{Code: "alpha", Version: "b"}
	for _, bad := range []string{"infinity", "2099-01-01", "", "010", "+5", "2147483648"} {
		valid := []PoolVersion{{Key: a, Released: "1", Ordinal: 1}, {Key: b, Released: "36160", Ordinal: 1}}
		invalid := []PoolVersion{{Key: a, Released: "1", Ordinal: 1}, {Key: b, Released: bad, Ordinal: 1}}
		keys := map[VersionKey]string{a: "a", b: "b"}
		if samePoolVersionOrder(valid, invalid, keys) || samePoolVersionOrder(invalid, valid, keys) {
			t.Fatalf("invalid date key %q accepted", bad)
		}
	}
}

func TestComparePools_RelativeVersionOrder(t *testing.T) {
	a := VersionKey{Code: "alpha", Version: "1"}
	b := VersionKey{Code: "alpha", Version: "2"}
	c := VersionKey{Code: "alpha", Version: "3"}
	old := PoolSnapshot{Versions: []PoolVersion{{Key: a, Hash: "a", Released: "36160", Ordinal: 1}, {Key: b, Hash: "b", Released: "36160", Ordinal: 2}}}
	next := PoolSnapshot{Versions: []PoolVersion{{Key: a, Hash: "a", Released: "36160", Ordinal: 2}, {Key: b, Hash: "b", Released: "36160", Ordinal: 3}, {Key: c, Hash: "c", Released: "36160", Ordinal: 1}}}
	if got := ComparePools(old, next, []VersionKey{c}); got != "" {
		t.Fatalf("relative order changed: %q", got)
	}
	next.Versions[0].Ordinal = 4
	if got := ComparePools(old, next, []VersionKey{c}); got != PoolMembership {
		t.Fatalf("got %q", got)
	}
}

func TestDecodePoolRow_ChunkKeySpelling(t *testing.T) {
	hash := strings.Repeat("a", 64)
	key := VersionKey{Code: "alpha", Version: "1"}
	row := PoolRow{Version: 1, Release: "20990101", Bindings: map[string]PoolBinding{"dump": {Size: 1, SHA256: hash}}, Membership: []VersionKey{key}, RuntimeDeltas: []PoolRuntimeDelta{}, Snapshot: PoolSnapshot{SchemaVersion: 2, ParseVersion: 7, Versions: []PoolVersion{{Key: key, Hash: hash, Released: "36160", Ordinal: 1}}, Frameworks: []PoolRecord{}, Membership: []PoolRecord{}, LawBasis: []PoolRecord{}, Mappings: []PoolMapping{}, Unresolved: []PoolRecord{}, Controls: []PoolRecord{{Version: key, Key: "A", Hash: hash}}, Chunks: []PoolChunkRecord{{Version: key, Key: PoolChunkKey{Handle: "A", Index: "body"}, Hash: hash, VectorHash: hash}}}}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodePoolRow(strings.NewReader(string(raw))); err != nil {
		t.Fatal(err)
	}
	for _, chunkKey := range []PoolChunkKey{{Handle: "missing", Index: "body"}, {Handle: "A", Index: "other"}, {Handle: "A", Index: "public", Ordinal: 1}, {Handle: "A", Index: "body", Ordinal: -1}} {
		row.Snapshot.Chunks[0].Key = chunkKey
		encoded, marshalErr := json.Marshal(row)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if _, decodeErr := DecodePoolRow(strings.NewReader(string(encoded))); decodeErr == nil {
			t.Fatalf("accepted %+v", chunkKey)
		}
	}
	duplicate := strings.Replace(string(raw), `"chunks":[`, `"chunks":[{"version":{"code":"alpha","version":"1"},"key":{"ordinal":0,"index":"body","handle":"A"},"hash":"`+hash+`","vector_hash":"`+hash+`"},`, 1)
	repeated, err := DecodePoolRow(strings.NewReader(duplicate))
	if err != nil {
		t.Fatal(err)
	}
	if got := ComparePools(repeated.Snapshot, repeated.Snapshot, nil); got != PoolChunk {
		t.Fatalf("duplicate chunk key: %q", got)
	}
	bad := strings.Replace(string(raw), `"key":{"handle":"A","index":"body","ordinal":0}`, `"key":"[\"A\", \"body\", 0]"`, 1)
	if _, err := DecodePoolRow(strings.NewReader(bad)); err == nil {
		t.Fatal("accepted string chunk key")
	}
}

func TestDecodePoolRow_Closed(t *testing.T) {
	hash := strings.Repeat("a", 64)
	key := VersionKey{Code: "alpha", Version: "1"}
	row := PoolRow{Version: 1, Release: "20990101", Bindings: map[string]PoolBinding{"dump": {Size: 1, SHA256: hash}}, Membership: []VersionKey{key}, RuntimeDeltas: []PoolRuntimeDelta{}, Snapshot: PoolSnapshot{SchemaVersion: 2, ParseVersion: 7, Versions: []PoolVersion{{Key: key, Hash: hash, Released: "36160", Ordinal: 1}}, Frameworks: []PoolRecord{}, Membership: []PoolRecord{}, LawBasis: []PoolRecord{}, Mappings: []PoolMapping{}, Unresolved: []PoolRecord{}, Controls: []PoolRecord{}, Chunks: []PoolChunkRecord{}}}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodePoolRow(strings.NewReader(string(raw))); err != nil {
		t.Fatal(err)
	}
	for _, released := range []string{"-infinity", "-730485", "0", "108842265"} {
		if _, err = DecodePoolRow(strings.NewReader(strings.Replace(string(raw), `"released":"36160"`, `"released":"`+released+`"`, 1))); err != nil {
			t.Fatalf("rejected date key %q: %v", released, err)
		}
	}
	for _, released := range []string{"infinity", "", "2099-01-01", "+1", "01", "-0", "1.5", " 1", "Infinity", "99999999999999999999"} {
		if _, err = DecodePoolRow(strings.NewReader(strings.Replace(string(raw), `"released":"36160"`, `"released":"`+released+`"`, 1))); err == nil {
			t.Fatalf("accepted date key %q", released)
		}
	}
	for _, input := range []string{`{}`, `{"unexpected":true}`, `{} {}`, strings.Replace(string(raw), `"release":`, `"release":"x","release":`, 1), strings.Replace(string(raw), hash, "wrong", 1)} {
		if _, err := DecodePoolRow(strings.NewReader(input)); err == nil {
			t.Fatalf("accepted %s", input)
		}
	}
}
