package releaseverify

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestManifest_SharedSchemaFixtures(t *testing.T) {
	for _, tc := range []struct {
		name         string
		kind         Kind
		country, rel string
		accept       bool
	}{
		{"law-9-2", Law, "vn", "20990101_1", true},
		{"law-10-2", Law, "vn", "20990101_1", true},
		{"law-10-3", Law, "vn", "20990101_1", true},
		{"law-11-2", Law, "vn", "20990101_1", true},
		{"law-11-3", Law, "vn", "20990101_1", true},
		{"frameworks-valid", Frameworks, "", "20990101", true},
		{"frameworks-schema-1", Frameworks, "", "20990101", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", tc.name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "frameworks-valid" {
				shared, readErr := os.ReadFile("../../deploy/testdata/release-manifests/frameworks/valid.json")
				if readErr != nil {
					t.Fatal(readErr)
				}
				if !bytes.Equal(data, shared) {
					t.Fatal("frameworks manifest fixtures differ")
				}
			}
			_, err = parseManifest(data, tc.kind, tc.country, tc.rel)
			if (err == nil) != tc.accept {
				t.Fatalf("acceptance = %v, error %v", err == nil, err)
			}
		})
	}
}

func TestLaw_RejectsUnmappedSchemaProjection(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "law-10-2.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name               string
		schema, projection any
		omit               string
	}{
		{"schema 3", 3, 2, ""}, {"schema 12", 12, 2, ""}, {"schema fractional", 10.5, 2, ""},
		{"schema 9 projection 3", 9, 3, ""}, {"schema 10 projection 1", 10, 1, ""},
		{"schema 11 projection 4", 11, 4, ""}, {"boolean projection", 10, true, ""},
		{"object projection", 10, map[string]any{}, ""}, {"array projection", 10, []any{}, ""},
		{"missing projection", 10, 2, "changes_projection"}, {"missing heading evidence", 11, 3, "heading_evidence"},
		{"missing evidence schema 9", 9, 2, "evidence"}, {"missing evidence schema 10", 10, 2, "evidence"},
		{"missing evidence schema 11", 11, 3, "evidence"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				t.Fatal(err)
			}
			m["schema_version"] = tc.schema
			m["changes_projection"].(map[string]any)["version"] = tc.projection
			delete(m, tc.omit)
			encoded, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = parseManifest(encoded, Law, "vn", "20990101_1"); err == nil {
				t.Fatal("accepted unsupported manifest")
			}
		})
	}
}
