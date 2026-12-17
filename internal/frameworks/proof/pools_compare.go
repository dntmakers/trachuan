//go:build frameworksproof

package proof

import "sort"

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
type PoolSnapshot struct {
	Versions []PoolVersion `json:"versions"`
	Controls []PoolRecord  `json:"controls"`
	Chunks   []PoolRecord  `json:"chunks"`
}
type PoolCode string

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
	if code := comparePoolRecords(old.Controls, next.Controls, a, b, PoolControl); code != "" {
		return code
	}
	return comparePoolRecords(old.Chunks, next.Chunks, a, b, PoolChunk)
}

func comparePoolRecords(old, next []PoolRecord, versions, newVersions map[VersionKey]string, code PoolCode) PoolCode {
	type key struct {
		version VersionKey
		id      string
	}
	a := map[key]PoolRecord{}
	b := map[key]PoolRecord{}
	for _, r := range old {
		k := key{r.Version, r.Key}
		if _, ok := versions[r.Version]; !ok {
			return code
		}
		if _, ok := a[k]; ok {
			return code
		}
		a[k] = r
	}
	for _, r := range next {
		k := key{r.Version, r.Key}
		if _, ok := newVersions[r.Version]; !ok {
			return code
		}
		if _, ok := b[k]; ok {
			return code
		}
		b[k] = r
	}
	for k, r := range a {
		n, ok := b[k]
		if !ok || n.Hash != r.Hash {
			return code
		}
		if code == PoolChunk && n.VectorHash != r.VectorHash {
			return PoolVector
		}
	}
	for k := range b {
		if _, oldVersion := versions[k.version]; oldVersion {
			if _, ok := a[k]; !ok {
				return code
			}
		}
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
				return a.Released < b.Released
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

func sortPoolSnapshot(s *PoolSnapshot) {
	less := func(a, b VersionKey) bool {
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Version < b.Version
	}
	sort.Slice(s.Versions, func(i, j int) bool { return less(s.Versions[i].Key, s.Versions[j].Key) })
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
		return a.Key < b.Key
	})
}
