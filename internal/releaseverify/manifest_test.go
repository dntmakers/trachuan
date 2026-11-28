package releaseverify

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func testManifest(t *testing.T) []byte {
	t.Helper()
	h := strings.Repeat("a", 64)
	v := map[string]any{"kind": "trachuan.corpus-release", "version": 1, "repository": "dntmakers/trachuan", "commit": strings.Repeat("a", 40), "country": "vn", "rel": "20990101_1", "previous": "20981231", "database": "corpus_vn_20990101_1", "sequence": 1, "schema_version": 7, "dump": map[string]any{"object": "vn/20990101_1/corpus.dump", "sha256": h, "size": 1}, "report": map[string]any{"sha256": h, "quality_pass": true}, "build_artifact_sha256": h, "extensions": map[string]any{"vector": "1.0", "ltree": "1.0"}, "recipes": map[string]any{"dense": map[string]any{"query_hash": h}, "chunk": map[string]any{"version": 1}, "lexical": map[string]any{"version": 1}, "retrieval": map[string]any{"version": 1}}}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestManifest_LargePositiveSequence(t *testing.T) {
	data := []byte(strings.Replace(string(testManifest(t)), `"sequence":1`, `"sequence":100000000000000000000`, 1))
	if _, err := parseManifest(data, Law, "vn", "20990101_1"); err != nil {
		t.Fatal(err)
	}
}

func TestManifest_UnsupportedFrameworks(t *testing.T) {
	_, err := parseManifest([]byte(`{}`), Frameworks, "", "20990101")
	if !errors.Is(err, ErrUnsupportedKind) {
		t.Fatalf("got %v, want unsupported kind", err)
	}
}

func TestManifest_ValidAndRefusals(t *testing.T) {
	valid := testManifest(t)
	if _, err := parseManifest(valid, Law, "vn", "20990101_1"); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name         string
		data         []byte
		country, rel string
	}{
		{"duplicate", []byte(strings.Replace(string(valid), `"version":1`, `"version":1,"version":1`, 1)), "vn", "20990101_1"},
		{"noncanonical", append([]byte(" "), valid...), "vn", "20990101_1"},
		{"unknown", []byte(strings.Replace(string(valid), `"kind":`, `"extra":0,"kind":`, 1)), "vn", "20990101_1"},
		{"bad date", []byte(strings.ReplaceAll(string(valid), "20990101_1", "20990230_1")), "vn", "20990230_1"},
		{"bad previous", []byte(strings.Replace(string(valid), "20981231", "20981231_0", 1)), "vn", "20990101_1"},
		{"wrong selection", valid, "vn", "20990101"},
		{"object kind", []byte(strings.Replace(string(valid), `"kind":"trachuan.corpus-release"`, `"kind":{}`, 1)), "vn", "20990101_1"},
		{"noncanonical number", []byte(strings.Replace(string(valid), `"chunk":{"version":1}`, `"chunk":{"version":1e0}`, 1)), "vn", "20990101_1"},
		{"excessive integer", []byte(strings.Replace(string(valid), `"chunk":{"version":1}`, `"chunk":{"version":`+strings.Repeat("1", 4301)+`}`, 1)), "vn", "20990101_1"},
		{"excessive nesting", []byte(strings.Replace(string(valid), `"chunk":{"version":1}`, `"chunk":{"version":`+strings.Repeat("[", 1001)+`1`+strings.Repeat("]", 1001)+`}`, 1)), "vn", "20990101_1"},
		{"empty recipe", []byte(strings.Replace(string(valid), `"chunk":{"version":1}`, `"chunk":{}`, 1)), "vn", "20990101_1"},
		{"bad query hash", []byte(strings.Replace(string(valid), `"query_hash":"`+strings.Repeat("a", 64)+`"`, `"query_hash":"bad"`, 1)), "vn", "20990101_1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseManifest(tc.data, Law, tc.country, tc.rel); err == nil {
				t.Fatal("accepted invalid manifest")
			}
		})
	}
}
