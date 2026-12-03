package build

import (
	"fmt"

	"danny.vn/trachuan/internal/frameworks/linkcheck"
	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
	"danny.vn/trachuan/internal/knowledge"
)

type resolvedControlLineage struct {
	parent     *relate.Key
	supersedes *relate.Key
	amends     *relate.Key
}

func servedControlTitle(c Control) string {
	if c.Title == nil {
		return ""
	}
	return *c.Title
}

func resolveControlLineage[V any](c Control, versions []registry.Framework, known map[relate.Key]V) (resolvedControlLineage, error) {
	var out resolvedControlLineage
	targets := []struct {
		citation *string
		isAmends bool
		dest     **relate.Key
	}{
		{c.Parent, false, &out.parent},
		{c.Supersedes, false, &out.supersedes},
		{c.Amends, true, &out.amends},
	}
	for _, target := range targets {
		if target.citation == nil {
			continue
		}
		version := c.Version
		if target.isAmends {
			found := false
			for _, v := range versions {
				if v.Code == c.Code && v.Version == c.Version {
					version = v.Amends
					found = true
					break
				}
			}
			if !found {
				return resolvedControlLineage{}, fmt.Errorf("unknown database identity")
			}
		}
		key := relate.Key{Code: c.Code, Version: version, Citation: *target.citation}
		if _, ok := known[key]; !ok {
			return resolvedControlLineage{}, fmt.Errorf("unknown database identity")
		}
		*target.dest = &key
	}
	return out, nil
}

func linkCheckControls(controls []Control, versions []registry.Framework) ([]linkcheck.ArtifactControl, []linkcheck.VersionKey, error) {
	versionKeys := make([]linkcheck.VersionKey, len(versions))
	for i, v := range versions {
		versionKeys[i] = linkcheck.VersionKey{Code: v.Code, Version: v.Version}
	}
	known := make(map[relate.Key]struct{}, len(controls))
	for _, c := range controls {
		key := relate.Key{Code: c.Code, Version: c.Version, Citation: c.Citation}
		if _, ok := known[key]; ok {
			return nil, nil, fmt.Errorf("duplicate control identity")
		}
		known[key] = struct{}{}
	}
	out := make([]linkcheck.ArtifactControl, len(controls))
	for i, c := range controls {
		lineage, err := resolveControlLineage(c, versions, known)
		if err != nil {
			return nil, nil, err
		}
		out[i] = linkcheck.ArtifactControl{
			Code:       c.Code,
			Version:    c.Version,
			Citation:   c.Citation,
			Kind:       c.Kind,
			Parent:     c.Parent,
			Ordinal:    c.Ordinal,
			Status:     c.Status,
			Title:      servedControlTitle(c),
			Supersedes: toKnowledgeControlKey(lineage.supersedes),
			Amends:     toKnowledgeControlKey(lineage.amends),
		}
	}
	return out, versionKeys, nil
}

func toKnowledgeControlKey(key *relate.Key) *knowledge.ControlKey {
	if key == nil {
		return nil
	}
	return &knowledge.ControlKey{Code: key.Code, Version: key.Version, Citation: key.Citation}
}
