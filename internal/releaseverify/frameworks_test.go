package releaseverify

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrameworksManifest_ClosedShape(t *testing.T) {
	for _, name := range []string{"valid", "wrong-kind", "unknown-field", "bad-digest", "missing-downstream", "wrong-version", "bad-recipe", "schema-1"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("../../deploy/testdata/release-manifests/frameworks", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = parseManifest(data, Frameworks, "", "20990101")
			if (err == nil) != (name == "valid") {
				t.Fatalf("manifest acceptance: %v", err)
			}
			if name == "schema-1" && err.Error() != "invalid frameworks manifest" {
				t.Fatalf("schema-1 error = %q, want %q", err.Error(), "invalid frameworks manifest")
			}
			if _, err = parseManifest(data, Law, "vn", "20990101"); err == nil {
				t.Fatal("frameworks accepted as law")
			}
		})
	}
	if _, err := parseManifest(testManifest(t), Frameworks, "", "20990101_1"); err == nil {
		t.Fatal("law accepted as frameworks")
	}
}

func TestFrameworksVerify_BindsSignerAndRelease(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("../../deploy/testdata/release-manifests/frameworks", "valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	called := false
	runner := func(_ context.Context, _ string, args []string, _ []byte, _ []string) error {
		called = true
		want := `^https://github\.com/dntmakers/trachuan/\.github/workflows/frameworks-release\.yml@refs/heads/main$`
		if !strings.Contains(strings.Join(args, " "), want) {
			t.Fatal("wrong signer identity")
		}
		return nil
	}
	load := func() ([]byte, error) { return []byte("root"), nil }
	executable := func(string) (string, error) { return "/cosign", nil }
	if _, err = verifyBytes(context.Background(), Frameworks, "", "20990101", data, testBundle(t), load, t.TempDir(), executable, runner); err != nil || !called {
		t.Fatalf("verify failed: %v", err)
	}
	called = false
	if _, err = verifyBytes(context.Background(), Frameworks, "", "20990102", data, testBundle(t), load, t.TempDir(), executable, runner); err == nil || called {
		t.Fatal("accepted wrong release")
	}
}

func TestFrameworksManifest_RejectsInvalidFields(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("../../deploy/testdata/release-manifests/frameworks", "valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		path  []string
		value any
	}{
		{"dump", []string{"dump", "extra"}, true}, {"report", []string{"report", "extra"}, true}, {"extensions", []string{"extensions", "extra"}, true}, {"counts", []string{"counts", "extra"}, true}, {"downstream", []string{"downstream", "extra"}, true}, {"recipes", []string{"recipes", "extra"}, true},
		{"dense", []string{"recipes", "dense", "extra"}, true}, {"document", []string{"recipes", "dense", "document", "extra"}, true}, {"query", []string{"recipes", "dense", "query", "extra"}, true}, {"chunk", []string{"recipes", "chunk", "extra"}, true}, {"parameters", []string{"recipes", "chunk", "parameters", "extra"}, true}, {"lexical", []string{"recipes", "lexical", "extra"}, true}, {"retrieval", []string{"recipes", "retrieval", "extra"}, true}, {"rrf", []string{"recipes", "retrieval", "rrf", "extra"}, true}, {"abstention", []string{"recipes", "retrieval", "abstention", "extra"}, true}, {"source", []string{"recipes", "retrieval", "source", "extra"}, true},
		{"rounded integer", []string{"recipes", "lexical", "k1"}, json.Number("9007199254740993")},
		{"schema version 1", []string{"schema_version"}, json.Number("1")},
		{"schema version 4", []string{"schema_version"}, json.Number("4")},
		{"schema version text", []string{"schema_version"}, "3"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := json.NewDecoder(bytes.NewReader(data))
			d.UseNumber()
			var m map[string]any
			if err := d.Decode(&m); err != nil {
				t.Fatal(err)
			}
			v := m
			for _, part := range tc.path[:len(tc.path)-1] {
				v = v[part].(map[string]any)
			}
			v[tc.path[len(tc.path)-1]] = tc.value
			encoded, err := canonical(m)
			if err != nil {
				t.Fatal(err)
			}
			_, err = parseManifest(encoded, Frameworks, "", "20990101")
			if err == nil {
				t.Fatal("accepted invalid field")
			}
			if tc.name == "schema version 1" && err.Error() != "invalid frameworks manifest" {
				t.Fatalf("schema version 1 error = %q, want %q", err.Error(), "invalid frameworks manifest")
			}
		})
	}
}
func TestFrameworksManifest_ReleaseGrammar(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("../../deploy/testdata/release-manifests/frameworks", "valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"20990101_100", "20990101_0", "20990101_01", "20990230", "00000101"} {
		t.Run(rel, func(t *testing.T) {
			for _, field := range []string{"rel", "previous"} {
				d := json.NewDecoder(bytes.NewReader(data))
				d.UseNumber()
				var m map[string]any
				if err = d.Decode(&m); err != nil {
					t.Fatal(err)
				}
				m[field] = rel
				requested := "20990101"
				if field == "rel" {
					requested = rel
					m["database"] = "frameworks_" + rel
					m["dump"].(map[string]any)["object"] = "frameworks/" + rel + "/frameworks.dump"
				}
				encoded, e := canonical(m)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = parseManifest(encoded, Frameworks, "", requested); e == nil {
					t.Fatalf("accepted invalid %s", field)
				}
			}
		})
	}
}
