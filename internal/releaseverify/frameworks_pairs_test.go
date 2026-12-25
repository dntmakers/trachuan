package releaseverify

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"

	"danny.vn/trachuan/internal/frameworks/testfixture"
)

func TestFrameworksManifest_EmbeddingPairs(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/testdata/release-manifests/frameworks/valid.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range testfixture.PairCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			decode := func(data []byte) map[string]any {
				decoder := json.NewDecoder(bytes.NewReader(data))
				decoder.UseNumber()
				var value map[string]any
				if err := decoder.Decode(&value); err != nil {
					t.Fatal(err)
				}
				return value
			}
			manifest := decode(raw)
			manifest["recipes"].(map[string]any)["dense"] = decode([]byte(tc.Dense))
			data, err := canonical(manifest)
			if err != nil {
				t.Fatal(err)
			}
			signatures := 0
			runner := func(context.Context, string, []string, []byte, []string) error {
				signatures++
				return nil
			}
			load := func() ([]byte, error) { return []byte("root"), nil }
			executable := func(string) (string, error) { return "/cosign", nil }
			_, err = verifyBytes(t.Context(), Frameworks, "", "20990101", data, testBundle(t), load, t.TempDir(), executable, runner)
			if want := tc.Verdict != testfixture.PairBadDense; (err == nil) != want || (signatures > 0) != want {
				t.Fatalf("verify = %v after %d signature checks, want accepted %v", err, signatures, want)
			}
		})
	}
}
