package build

import (
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/registry"
)

func orderedVersions(versions []registry.Framework) ([]registry.Framework, error) {
	byKey := make(map[string]registry.Framework, len(versions))
	for _, v := range versions {
		key := versionKey(v.Code, v.Version)
		if _, exists := byKey[key]; exists {
			return nil, fmt.Errorf("duplicate version identity")
		}
		byKey[key] = v
	}
	state := make(map[string]int, len(versions))
	ordered := make([]registry.Framework, 0, len(versions))
	var visit func(registry.Framework) error
	visit = func(v registry.Framework) error {
		key := versionKey(v.Code, v.Version)
		if state[key] == 1 {
			return fmt.Errorf("cyclic version lineage")
		}
		if state[key] == 2 {
			return nil
		}
		state[key] = 1
		if v.Amends != "" {
			base, ok := byKey[versionKey(v.Code, v.Amends)]
			if !ok {
				return fmt.Errorf("amended version missing")
			}
			if err := visit(base); err != nil {
				return err
			}
		}
		state[key] = 2
		ordered = append(ordered, v)
		return nil
	}
	for _, v := range versions {
		if err := visit(v); err != nil {
			return nil, err
		}
	}
	return ordered, nil
}

func validateAmendments(versions []registry.Framework, controls []Control, tables ...parse.Table) error {
	var table parse.Table
	if len(tables) > 0 {
		table = tables[0]
	}
	if err := table.Validate(); err != nil {
		return err
	}
	if _, err := orderedVersions(versions); err != nil {
		return err
	}
	bases := map[string]string{}
	for _, v := range versions {
		entry, ok := table.Requirements(v.Parser)
		if ok && !entry.MatchesEdition(v.Code, v.Version, v.Amends) {
			return fmt.Errorf("amendment parser target mismatch")
		}
		bases[versionKey(v.Code, v.Version)] = v.Amends
	}
	type key struct{ code, version, citation string }
	byKey := map[key]Control{}
	for _, c := range controls {
		k := key{c.Code, c.Version, c.Citation}
		if _, exists := byKey[k]; exists {
			return fmt.Errorf("duplicate control identity")
		}
		byKey[k] = c
	}
	for _, c := range controls {
		base, exists := bases[versionKey(c.Code, c.Version)]
		if !exists {
			return fmt.Errorf("control version missing")
		}
		if c.Kind != "amendment" && c.Amends == nil {
			continue
		}
		if c.Kind != "amendment" || base == "" || c.Amends == nil || *c.Amends != c.Citation || c.Supersedes != nil {
			return fmt.Errorf("invalid amendment control lineage")
		}
		target, ok := byKey[key{c.Code, base, *c.Amends}]
		if !ok || target.Kind != "clause" {
			return fmt.Errorf("amendment target missing or invalid")
		}
	}
	return nil
}
