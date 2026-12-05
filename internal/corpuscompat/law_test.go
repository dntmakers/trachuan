package corpuscompat

import (
	"strings"
	"testing"
)

func TestLawMap_Lookup(t *testing.T) {
	for schema := 4; schema <= 11; schema++ {
		row, err := LookupLaw(schema)
		if err != nil || row.Schema != schema {
			t.Fatalf("schema %d: row %+v, error %v", schema, row, err)
		}
		rules := "knowledge/1"
		if schema >= 10 {
			rules = "knowledge/2"
		}
		if row.KnowledgeRules != rules {
			t.Errorf("schema %d: rules %q", schema, row.KnowledgeRules)
		}
		if schema < 9 && (len(row.ProjectionVersions) != 0 || row.WriteProjection != nil) {
			t.Errorf("schema %d: unexpected projection %+v", schema, row)
		}
		if schema == 9 && (len(row.ProjectionVersions) != 1 || row.ProjectionVersions[0] != 2 || row.WriteProjection == nil || *row.WriteProjection != 2) {
			t.Errorf("schema 9: unexpected projection %+v", row)
		}
		if schema >= 10 && (len(row.ProjectionVersions) != 2 || row.ProjectionVersions[0] != 2 || row.ProjectionVersions[1] != 3 || row.WriteProjection == nil || *row.WriteProjection != 3) {
			t.Errorf("schema %d: unexpected projection %+v", schema, row)
		}
	}
	for _, schema := range []int{0, 3, 12, 100} {
		if _, err := LookupLaw(schema); err == nil {
			t.Errorf("schema %d accepted", schema)
		}
	}
}

func TestParseLaw_RejectsInvalid(t *testing.T) {
	valid := string(lawJSON)
	cases := map[string]string{
		"duplicate top key":    strings.Replace(valid, `"version": 1,`, `"version": 1, "version": 1,`, 1),
		"duplicate row key":    strings.Replace(valid, `"schema": 4,`, `"schema": 4, "schema": 4,`, 1),
		"unknown top field":    strings.Replace(valid, `"version": 1,`, `"version": 1, "other": 1,`, 1),
		"unknown row field":    strings.Replace(valid, `"schema": 4,`, `"schema": 4, "other": 1,`, 1),
		"unsupported version":  strings.Replace(valid, `"version": 1`, `"version": 2`, 1),
		"null version":         strings.Replace(valid, `"version": 1`, `"version": null`, 1),
		"missing field":        strings.Replace(valid, `"schema": 4, `, ``, 1),
		"null schema":          strings.Replace(valid, `"schema": 4`, `"schema": null`, 1),
		"null list":            strings.Replace(valid, `"projection_versions": []`, `"projection_versions": null`, 1),
		"null rules":           strings.Replace(valid, `"knowledge_rules": "knowledge/1"`, `"knowledge_rules": null`, 1),
		"wrong writer type":    strings.Replace(valid, `"write_projection": null`, `"write_projection": "2"`, 1),
		"duplicate schema":     strings.Replace(valid, `"schema": 5`, `"schema": 4`, 1),
		"unknown schema":       strings.Replace(valid, `"schema": 11`, `"schema": 12`, 1),
		"unsorted schema":      strings.Replace(valid, `"schema": 5`, `"schema": 3`, 1),
		"duplicate projection": strings.Replace(valid, `[2, 3]`, `[2, 2]`, 1),
		"unsorted projections": strings.Replace(valid, `[2, 3]`, `[3, 2]`, 1),
		"unknown projection":   strings.Replace(valid, `[2, 3]`, `[2, 4]`, 1),
		"writer not accepted":  strings.Replace(valid, `"write_projection": 2`, `"write_projection": 3`, 1),
		"unknown rules":        strings.Replace(valid, `knowledge/1`, `knowledge/3`, 1),
		"trailing json":        valid + `{}`,
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseLaw([]byte(data)); err == nil {
				t.Fatal("invalid map accepted")
			}
		})
	}
	if _, err := ParseLaw(lawJSON); err != nil {
		t.Fatalf("valid map rejected: %v", err)
	}
}
