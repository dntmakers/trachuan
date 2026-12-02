package linkcheck

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/knowledge"
)

type VersionKey struct {
	Code    string `json:"code"`
	Version string `json:"version"`
}

type ArtifactControl struct {
	Code       string
	Version    string
	Citation   string
	Kind       string
	Parent     *string
	Ordinal    int
	Status     string
	Title      string
	Supersedes *knowledge.ControlKey
	Amends     *knowledge.ControlKey
}

type indexedControl struct {
	record knowledge.ControlRecord
	sha256 string
}

type Controls struct {
	versions map[VersionKey]bool
	records  map[knowledge.ControlKey]indexedControl
}

var controlKeyValidator = businesskey.New()

func validControlText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func NewControls(controls []ArtifactControl, versions []VersionKey) (Controls, error) {
	versionSet := make(map[VersionKey]bool, len(versions))
	for i, v := range versions {
		if !controlKeyValidator.Valid(v.Code, v.Version, "a") {
			return Controls{}, fmt.Errorf("versions[%d]: invalid framework version", i)
		}
		if versionSet[v] {
			return Controls{}, fmt.Errorf("duplicate framework version %s:%s", v.Code, v.Version)
		}
		versionSet[v] = true
	}

	byKey := make(map[knowledge.ControlKey]ArtifactControl, len(controls))
	for i, c := range controls {
		if !controlKeyValidator.Valid(c.Code, c.Version, c.Citation) {
			return Controls{}, fmt.Errorf("controls[%d]: invalid control key", i)
		}
		vk := VersionKey{Code: c.Code, Version: c.Version}
		if !versionSet[vk] {
			return Controls{}, fmt.Errorf("control %s:%s#%s version not present", c.Code, c.Version, c.Citation)
		}
		if c.Ordinal < 0 {
			return Controls{}, fmt.Errorf("control %s:%s#%s has negative ordinal", c.Code, c.Version, c.Citation)
		}
		if !validControlText(c.Kind) {
			return Controls{}, fmt.Errorf("control %s:%s#%s has invalid kind", c.Code, c.Version, c.Citation)
		}
		if !validControlText(c.Status) {
			return Controls{}, fmt.Errorf("control %s:%s#%s has invalid status", c.Code, c.Version, c.Citation)
		}
		if !validControlText(c.Title) {
			return Controls{}, fmt.Errorf("control %s:%s#%s has invalid title", c.Code, c.Version, c.Citation)
		}
		if c.Supersedes != nil && !controlKeyValidator.Valid(c.Supersedes.Code, c.Supersedes.Version, c.Supersedes.Citation) {
			return Controls{}, fmt.Errorf("control %s:%s#%s has invalid supersedes key", c.Code, c.Version, c.Citation)
		}
		if c.Amends != nil && !controlKeyValidator.Valid(c.Amends.Code, c.Amends.Version, c.Amends.Citation) {
			return Controls{}, fmt.Errorf("control %s:%s#%s has invalid amends key", c.Code, c.Version, c.Citation)
		}
		key := knowledge.ControlKey{Code: c.Code, Version: c.Version, Citation: c.Citation}
		if _, exists := byKey[key]; exists {
			return Controls{}, fmt.Errorf("duplicate control key %s:%s#%s", c.Code, c.Version, c.Citation)
		}
		byKey[key] = c
	}

	records := make(map[knowledge.ControlKey]indexedControl, len(byKey))
	for _, c := range controls {
		key := knowledge.ControlKey{Code: c.Code, Version: c.Version, Citation: c.Citation}
		path, parentKey, err := resolveAncestors(key, byKey)
		if err != nil {
			return Controls{}, err
		}
		rec := knowledge.ControlRecord{
			ID:          key,
			ControlKind: c.Kind,
			Parent:      parentKey,
			Path:        path,
			Ordinal:     c.Ordinal + 1,
			Title:       c.Title,
			Status:      c.Status,
			Supersedes:  cloneControlKey(c.Supersedes),
			Amends:      cloneControlKey(c.Amends),
		}
		sha, err := knowledge.ControlSHA256(rec)
		if err != nil {
			return Controls{}, fmt.Errorf("hash control %s:%s#%s failed", key.Code, key.Version, key.Citation)
		}
		records[key] = indexedControl{record: rec, sha256: sha}
	}

	return Controls{versions: versionSet, records: records}, nil
}

func (c Controls) HasVersion(v VersionKey) bool {
	return c.versions[v]
}

func (c Controls) Lookup(key knowledge.ControlKey) (knowledge.ControlRecord, string, bool) {
	item, ok := c.records[key]
	if !ok {
		return knowledge.ControlRecord{}, "", false
	}
	rec := item.record
	rec.Parent = cloneControlKey(rec.Parent)
	rec.Path = slices.Clone(rec.Path)
	rec.Supersedes = cloneControlKey(rec.Supersedes)
	rec.Amends = cloneControlKey(rec.Amends)
	return rec, item.sha256, true
}

func resolveAncestors(key knowledge.ControlKey, byKey map[knowledge.ControlKey]ArtifactControl) ([]string, *knowledge.ControlKey, error) {
	cur := byKey[key]
	if cur.Parent == nil {
		return []string{}, nil, nil
	}
	parentKey := &knowledge.ControlKey{Code: key.Code, Version: key.Version, Citation: *cur.Parent}
	seen := map[knowledge.ControlKey]bool{key: true}
	path := []string{}
	for next := cur.Parent; next != nil; {
		pk := knowledge.ControlKey{Code: key.Code, Version: key.Version, Citation: *next}
		if seen[pk] {
			return nil, nil, fmt.Errorf("parent cycle for control %s:%s#%s", key.Code, key.Version, key.Citation)
		}
		parent, ok := byKey[pk]
		if !ok {
			return nil, nil, fmt.Errorf("missing parent for control %s:%s#%s", key.Code, key.Version, key.Citation)
		}
		seen[pk] = true
		path = append(path, parent.Citation)
		next = parent.Parent
	}
	slices.Reverse(path)
	return path, parentKey, nil
}

func cloneControlKey(k *knowledge.ControlKey) *knowledge.ControlKey {
	if k == nil {
		return nil
	}
	copied := *k
	return &copied
}
