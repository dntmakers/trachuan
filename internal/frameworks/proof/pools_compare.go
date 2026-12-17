//go:build frameworksproof

package proof

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

type VersionKey struct {
	Code    string `json:"code"`
	Version string `json:"version"`
}
type PoolVersion struct {
	Key      VersionKey `json:"key"`
	Hash     string     `json:"hash"`
	Released string     `json:"released"`
	Ordinal  int        `json:"ordinal"`
}
type PoolRecord struct {
	Version    VersionKey `json:"version"`
	Key        string     `json:"key"`
	Hash       string     `json:"hash"`
	VectorHash string     `json:"vector_hash"`
}
type PoolChunkKey struct {
	Handle  string `json:"handle"`
	Index   string `json:"index"`
	Ordinal int    `json:"ordinal"`
}
type PoolChunkRecord struct {
	Version    VersionKey   `json:"version"`
	Key        PoolChunkKey `json:"key"`
	Hash       string       `json:"hash"`
	VectorHash string       `json:"vector_hash"`
}
type PoolMapping struct {
	Owner        VersionKey `json:"owner"`
	Target       VersionKey `json:"target"`
	Key          string     `json:"key"`
	Hash         string     `json:"hash"`
	RelaxedKey   string     `json:"relaxed_key"`
	EvidenceHash string     `json:"evidence_hash"`
}
type PoolSnapshot struct {
	Versions        []PoolVersion     `json:"versions"`
	Frameworks      []PoolRecord      `json:"frameworks"`
	Membership      []PoolRecord      `json:"membership"`
	LawBasis        []PoolRecord      `json:"law_basis"`
	Mappings        []PoolMapping     `json:"mappings"`
	Unresolved      []PoolRecord      `json:"unresolved"`
	InvalidGaps     bool              `json:"invalid_gaps"`
	InvalidMappings bool              `json:"invalid_mappings"`
	Controls        []PoolRecord      `json:"controls"`
	Chunks          []PoolChunkRecord `json:"chunks"`
}
type PoolCode string

func (c PoolCode) Error() string { return string(c) }

const (
	PoolMembership PoolCode = "membership"
	PoolControl    PoolCode = "control"
	PoolChunk      PoolCode = "chunk"
	PoolVector     PoolCode = "vector"
)

func ComparePools(old, next PoolSnapshot, entrants []VersionKey) PoolCode {
	declared := map[VersionKey]bool{}
	for _, k := range entrants {
		if declared[k] {
			return PoolMembership
		}
		declared[k] = true
	}
	a := map[VersionKey]string{}
	b := map[VersionKey]string{}
	for _, v := range old.Versions {
		if _, ok := a[v.Key]; ok {
			return PoolMembership
		}
		a[v.Key] = v.Hash
	}
	for _, v := range next.Versions {
		if _, ok := b[v.Key]; ok {
			return PoolMembership
		}
		b[v.Key] = v.Hash
	}
	for _, m := range old.Mappings {
		if _, ok := a[m.Owner]; !ok {
			return PoolMembership
		}
	}
	for _, m := range next.Mappings {
		if _, ok := b[m.Owner]; !ok {
			return PoolMembership
		}
	}
	for k, h := range a {
		got, ok := b[k]
		if declared[k] || !ok || got != h {
			return PoolMembership
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok && !declared[k] {
			return PoolMembership
		}
	}
	for k := range declared {
		if _, ok := b[k]; !ok {
			return PoolMembership
		}
	}
	if !samePoolVersionOrder(old.Versions, next.Versions, a) {
		return PoolMembership
	}
	allowedFrameworks := map[string]bool{}
	for k := range declared {
		allowedFrameworks[k.Code] = true
	}
	if !sameGlobalPoolRecords(old.Frameworks, next.Frameworks, allowedFrameworks) {
		return PoolMembership
	}
	if code := comparePoolRecords(old.Membership, next.Membership, a, b, PoolMembership); code != "" {
		return code
	}
	if old.InvalidGaps || next.InvalidGaps {
		return PoolMembership
	}
	if len(declared) == 0 {
		if code := comparePoolRecords(old.Unresolved, next.Unresolved, a, b, PoolMembership); code != "" {
			return code
		}
	} else {
		if code := comparePoolRecords(old.Unresolved, old.Unresolved, a, a, PoolMembership); code != "" {
			return code
		}
		if code := comparePoolRecords(next.Unresolved, next.Unresolved, b, b, PoolMembership); code != "" {
			return code
		}
	}
	if !sameGlobalPoolRecords(old.LawBasis, next.LawBasis, nil) {
		return PoolControl
	}
	if old.InvalidMappings || next.InvalidMappings || !samePoolMappings(old.Mappings, next.Mappings, declared) {
		return PoolControl
	}
	if code := comparePoolRecords(old.Controls, next.Controls, a, b, PoolControl); code != "" {
		return code
	}
	return comparePoolRecords(chunkRecords(old.Chunks), chunkRecords(next.Chunks), a, b, PoolChunk)
}

func sameGlobalPoolRecords(old, next []PoolRecord, allowed map[string]bool) bool {
	collect := func(records []PoolRecord) (map[string]string, bool) {
		out := make(map[string]string, len(records))
		for _, r := range records {
			if _, exists := out[r.Key]; exists {
				return nil, false
			}
			out[r.Key] = r.Hash
		}
		return out, true
	}
	a, ok := collect(old)
	if !ok {
		return false
	}
	b, ok := collect(next)
	if !ok {
		return false
	}
	for k, h := range a {
		if other, exists := b[k]; !exists || h != other {
			return false
		}
	}
	for k := range b {
		if _, exists := a[k]; !exists && !allowed[k] {
			return false
		}
	}
	return true
}

func chunkRecords(chunks []PoolChunkRecord) []PoolRecord {
	out := make([]PoolRecord, 0, len(chunks))
	for _, c := range chunks {
		key, _ := json.Marshal(c.Key)
		out = append(out, PoolRecord{Version: c.Version, Key: string(key), Hash: c.Hash, VectorHash: c.VectorHash})
	}
	return out
}

func comparePoolRecords(old, next []PoolRecord, versions, newVersions map[VersionKey]string, code PoolCode) PoolCode {
	type key struct {
		version VersionKey
		id      string
	}
	a := map[key]PoolRecord{}
	b := map[key]PoolRecord{}
	for _, r := range old {
		id, valid := poolRecordIdentity(r.Key, code)
		if !valid {
			return code
		}
		k := key{r.Version, id}
		if _, ok := versions[r.Version]; !ok {
			return code
		}
		if _, ok := a[k]; ok {
			return code
		}
		a[k] = r
	}
	for _, r := range next {
		id, valid := poolRecordIdentity(r.Key, code)
		if !valid {
			return code
		}
		k := key{r.Version, id}
		if _, ok := newVersions[r.Version]; !ok {
			return code
		}
		if _, ok := b[k]; ok {
			return code
		}
		b[k] = r
	}
	keys := make([]key, 0, len(a))
	for k := range a {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].version.Code != keys[j].version.Code {
			return keys[i].version.Code < keys[j].version.Code
		}
		if keys[i].version.Version != keys[j].version.Version {
			return keys[i].version.Version < keys[j].version.Version
		}
		return keys[i].id < keys[j].id
	})
	vectorChanged := false
	for _, k := range keys {
		r := a[k]
		n, ok := b[k]
		if !ok || n.Hash != r.Hash {
			return code
		}
		if code == PoolChunk && n.VectorHash != r.VectorHash {
			vectorChanged = true
		}
	}
	for k := range b {
		if _, oldVersion := versions[k.version]; oldVersion {
			if _, ok := a[k]; !ok {
				return code
			}
		}
	}
	if vectorChanged {
		return PoolVector
	}
	return ""
}

func samePoolVersionOrder(old, next []PoolVersion, keys map[VersionKey]string) bool {
	filter := func(in []PoolVersion) []PoolVersion {
		out := make([]PoolVersion, 0, len(keys))
		for _, v := range in {
			if _, ok := keys[v.Key]; ok {
				out = append(out, v)
			}
		}
		sort.Slice(out, func(i, j int) bool {
			a, b := out[i], out[j]
			if a.Key.Code != b.Key.Code {
				return a.Key.Code < b.Key.Code
			}
			if a.Released != b.Released {
				return poolDateLess(a.Released, b.Released)
			}
			if a.Ordinal != b.Ordinal {
				return a.Ordinal < b.Ordinal
			}
			return a.Key.Version < b.Key.Version
		})
		return out
	}
	a, b := filter(old), filter(next)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Key != b[i].Key {
			return false
		}
	}
	return true
}

func poolDateLess(a, b string) bool {
	if a == "-infinity" || b == "infinity" {
		return true
	}
	if b == "-infinity" || a == "infinity" {
		return false
	}
	parts := func(s string) (int, string, bool) {
		last := strings.LastIndexByte(s, '-')
		if last < 0 {
			return 0, "", false
		}
		prior := strings.LastIndexByte(s[:last], '-')
		if prior < 0 {
			return 0, "", false
		}
		year, err := strconv.Atoi(s[:prior])
		return year, s[prior:], err == nil
	}
	ay, ar, aok := parts(a)
	by, br, bok := parts(b)
	if !aok || !bok {
		return a < b
	}
	if ay != by {
		return ay < by
	}
	return ar < br
}

func sortPoolSnapshot(s *PoolSnapshot) {
	less := func(a, b VersionKey) bool {
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Version < b.Version
	}
	sort.Slice(s.Versions, func(i, j int) bool { return less(s.Versions[i].Key, s.Versions[j].Key) })
	sort.Slice(s.Mappings, func(i, j int) bool {
		a, b := s.Mappings[i], s.Mappings[j]
		if a.Owner != b.Owner {
			return less(a.Owner, b.Owner)
		}
		return a.Key < b.Key
	})
	sort.Slice(s.Unresolved, func(i, j int) bool {
		a, b := s.Unresolved[i], s.Unresolved[j]
		if a.Version != b.Version {
			return less(a.Version, b.Version)
		}
		return a.Key < b.Key
	})
	sort.Slice(s.Frameworks, func(i, j int) bool { return s.Frameworks[i].Key < s.Frameworks[j].Key })
	sort.Slice(s.LawBasis, func(i, j int) bool { return s.LawBasis[i].Key < s.LawBasis[j].Key })
	sort.Slice(s.Membership, func(i, j int) bool {
		a, b := s.Membership[i], s.Membership[j]
		if a.Version != b.Version {
			return less(a.Version, b.Version)
		}
		return a.Key < b.Key
	})
	sort.Slice(s.Controls, func(i, j int) bool {
		a, b := s.Controls[i], s.Controls[j]
		if a.Version != b.Version {
			return less(a.Version, b.Version)
		}
		return a.Key < b.Key
	})
	sort.Slice(s.Chunks, func(i, j int) bool {
		a, b := s.Chunks[i], s.Chunks[j]
		if a.Version != b.Version {
			return less(a.Version, b.Version)
		}
		if a.Key.Handle != b.Key.Handle {
			return a.Key.Handle < b.Key.Handle
		}
		if a.Key.Index != b.Key.Index {
			return a.Key.Index < b.Key.Index
		}
		return a.Key.Ordinal < b.Key.Ordinal
	})
}
