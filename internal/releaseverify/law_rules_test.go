package releaseverify

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLaw_UsesPolicyRepositories(t *testing.T) {
	d := json.NewDecoder(strings.NewReader(string(testManifest(t))))
	d.UseNumber()
	var m map[string]any
	if err := d.Decode(&m); err != nil {
		t.Fatal(err)
	}
	m["repository"] = "alternate/repo"
	p := policy{corpusIdentity: map[string]string{"alternate/repo": "^test$"}}
	if err := validateLaw(m, "vn", "20990101_1", p); err != nil {
		t.Fatal(err)
	}
	delete(p.corpusIdentity, "alternate/repo")
	if err := validateLaw(m, "vn", "20990101_1", p); err == nil {
		t.Fatal("accepted repository absent from policy")
	}
}

func TestLaw_RefusesInvalidFields(t *testing.T) {
	h := strings.Repeat("b", 64)
	cases := []struct {
		name   string
		change func(map[string]any)
	}{
		{"missing", func(m map[string]any) { delete(m, "report") }},
		{"repository", func(m map[string]any) { m["repository"] = "other/repo" }},
		{"kind", func(m map[string]any) { m["kind"] = "other" }},
		{"version", func(m map[string]any) { m["version"] = 2 }},
		{"country", func(m map[string]any) { m["country"] = "xx" }},
		{"commit", func(m map[string]any) { m["commit"] = "bad" }},
		{"sequence", func(m map[string]any) { m["sequence"] = 0 }},
		{"schema", func(m map[string]any) { m["schema_version"] = 10 }},
		{"database", func(m map[string]any) { m["database"] = "bad" }},
		{"dump object", func(m map[string]any) { m["dump"].(map[string]any)["object"] = "bad" }},
		{"dump hash", func(m map[string]any) { m["dump"].(map[string]any)["sha256"] = "bad" }},
		{"dump size", func(m map[string]any) { m["dump"].(map[string]any)["size"] = 0 }},
		{"dump unknown", func(m map[string]any) { m["dump"].(map[string]any)["unknown"] = true }},
		{"report failed", func(m map[string]any) { m["report"].(map[string]any)["quality_pass"] = false }},
		{"report hash", func(m map[string]any) { m["report"].(map[string]any)["sha256"] = "bad" }},
		{"build hash", func(m map[string]any) { m["build_artifact_sha256"] = "bad" }},
		{"extension missing", func(m map[string]any) { delete(m["extensions"].(map[string]any), "ltree") }},
		{"extension version", func(m map[string]any) { m["extensions"].(map[string]any)["ltree"] = "bad" }},
		{"recipe missing", func(m map[string]any) { delete(m["recipes"].(map[string]any), "chunk") }},
		{"recipe unknown", func(m map[string]any) { m["recipes"].(map[string]any)["extra"] = map[string]any{"x": 1} }},
		{"query missing", func(m map[string]any) { delete(m["recipes"].(map[string]any)["dense"].(map[string]any), "query_hash") }},
		{"evidence bad", func(m map[string]any) { m["evidence"] = map[string]any{"findings_sha256": h} }},
		{"heading before schema 8", func(m map[string]any) {
			m["heading_evidence"] = map[string]any{"projection": 1, "scan_sha256": h, "exclusions_sha256": h}
		}},
		{"missing heading schema 8", func(m map[string]any) { m["schema_version"] = 8 }},
		{"missing projection schema 9", func(m map[string]any) {
			m["schema_version"] = 9
			m["heading_evidence"] = map[string]any{"projection": 1, "scan_sha256": h, "exclusions_sha256": h}
		}},
		{"bad review", func(m map[string]any) {
			m["heading_review"] = map[string]any{"projection": 1, "scan_sha256": h, "exclusions_sha256": h, "reviewer": "x", "date": "2099-02-30"}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(testManifest(t), &m); err != nil {
				t.Fatal(err)
			}
			tc.change(m)
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = parseManifest(b, Law, "vn", "20990101_1"); err == nil {
				t.Fatal("accepted invalid manifest")
			}
		})
	}
}

func TestLaw_SchemaVersions(t *testing.T) {
	h := strings.Repeat("b", 64)
	for _, version := range []int{4, 5, 6, 7, 8, 9} {
		t.Run(string(rune('0'+version)), func(t *testing.T) {
			var m map[string]any
			if err := json.Unmarshal(testManifest(t), &m); err != nil {
				t.Fatal(err)
			}
			m["schema_version"] = version
			if version >= 8 {
				m["heading_evidence"] = map[string]any{"projection": 1, "scan_sha256": h, "exclusions_sha256": h}
			}
			if version == 9 {
				m["changes_projection"] = map[string]any{"version": 2, "sha256": h}
				m["evidence"] = map[string]any{"findings_sha256": h, "identity_sha256": h, "changes_sha256": h}
			}
			b, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = parseManifest(b, Law, "vn", "20990101_1"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
