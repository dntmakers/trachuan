package steprecipe_test

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/frameworks/testfixture"
	"github.com/stretchr/testify/require"
)

func TestEmbeddingPairs_SharedVectors(t *testing.T) {
	generated, err := json.MarshalIndent(testfixture.PairCases(t), "", "  ")
	require.NoError(t, err)
	path := filepath.Join("testdata", "embedding-pairs.json")
	if os.Getenv("UPDATE_FRAMEWORKS_RECIPE_VECTORS") == "1" {
		require.NoError(t, os.WriteFile(path, append(generated, '\n'), 0o644))
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(generated)+"\n", string(data), "regenerate with UPDATE_FRAMEWORKS_RECIPE_VECTORS=1")
}

func TestDecodeDense_AcceptsEveryWellFormedPair(t *testing.T) {
	for _, tc := range testfixture.PairCases(t) {
		t.Run(tc.Name, func(t *testing.T) {
			dense, err := steprecipe.DecodeDense([]byte(tc.Dense))
			if tc.Verdict == testfixture.PairBadDense {
				require.Error(t, err)
				require.Zero(t, dense)
				return
			}
			require.NoError(t, err)
			encoded, err := json.Marshal(dense)
			require.NoError(t, err)
			require.JSONEq(t, tc.Dense, string(encoded))
		})
	}
}

func TestDecodeDense_RejectsDuplicateKeys(t *testing.T) {
	reference, _ := testfixture.ListedPairs(t)
	raw, err := json.Marshal(testfixture.DenseFor(reference.Document, reference.Query))
	require.NoError(t, err)
	_, err = steprecipe.DecodeDense(raw)
	require.NoError(t, err)
	_, err = steprecipe.DecodeDense([]byte(strings.Replace(string(raw), `"version":1`, `"version":1,"version":1`, 1)))
	require.Error(t, err)
}

func TestDecodeDense_FollowsTheRegistryPairRules(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "embedding", "testdata", "registry-cases.json"))
	require.NoError(t, err)
	var shared struct {
		Files      map[string]string            `json:"files"`
		Registries map[string]map[string]string `json:"registries"`
		Documents  []struct {
			Name     string `json:"name"`
			Registry string `json:"registry"`
			Reason   string `json:"reason"`
			Edits    []struct {
				File string `json:"file"`
				Old  string `json:"old"`
				New  string `json:"new"`
			} `json:"edits"`
		} `json:"documents"`
	}
	require.NoError(t, json.Unmarshal(raw, &shared))
	refusals := func(t *testing.T, before, files map[string]string) []string {
		t.Helper()
		reports := map[string]string{}
		for _, version := range []map[string]string{before, files} {
			for name, text := range version {
				if name != "compatibility.json" {
					reports[fmt.Sprintf("%x", sha256.Sum256([]byte(text)))] = files[name]
				}
			}
		}
		type listed struct {
			Pairs []struct {
				Document string `json:"document_hash"`
				Query    string `json:"query_hash"`
			} `json:"pairs"`
		}
		var original, registry listed
		require.NoError(t, json.Unmarshal([]byte(before["compatibility.json"]), &original))
		require.NoError(t, json.Unmarshal([]byte(files["compatibility.json"]), &registry))
		require.Len(t, registry.Pairs, len(original.Pairs))
		var refused []string
		for i, pair := range registry.Pairs {
			document := cmp.Or(reports[pair.Document], reports[original.Pairs[i].Document])
			query := cmp.Or(reports[pair.Query], reports[original.Pairs[i].Query])
			require.NotEmpty(t, document)
			require.NotEmpty(t, query)
			fields := struct {
				Model      json.RawMessage `json:"model"`
				Dimensions json.RawMessage `json:"dimensions"`
			}{json.RawMessage("null"), json.RawMessage("null")}
			if json.Valid([]byte(document)) {
				require.NoError(t, json.Unmarshal([]byte(document), &fields))
			}
			_, decodeErr := steprecipe.DecodeDense(fmt.Appendf(nil, `{"version":1,"model":%s,"dimensions":%s,"document":%s,"document_hash":"%x","query":%s,"query_hash":"%x"}`,
				fields.Model, fields.Dimensions, document, sha256.Sum256([]byte(document)), query, sha256.Sum256([]byte(query))))
			if decodeErr != nil {
				refused = append(refused, decodeErr.Error())
			}
		}
		return refused
	}
	load := func(registry string) map[string]string {
		files := map[string]string{}
		for name, file := range shared.Registries[registry] {
			files[name] = shared.Files[file]
		}
		return files
	}
	for registry := range shared.Registries {
		t.Run(registry, func(t *testing.T) {
			require.Empty(t, refusals(t, load(registry), load(registry)))
		})
	}
	reasons := []string{"report_text", "report_component", "digest", "report_number", "report_fixed", "report_runtime", "report_side", "shared_fields"}
	seen := map[string]bool{}
	for _, tc := range shared.Documents {
		editsReport := false
		for _, edit := range tc.Edits {
			editsReport = editsReport || edit.File != "compatibility.json"
		}
		if !slices.Contains(reasons, tc.Reason) || tc.Reason == "digest" && !editsReport {
			continue
		}
		seen[tc.Reason] = true
		t.Run(tc.Name, func(t *testing.T) {
			files := load(tc.Registry)
			for _, edit := range tc.Edits {
				require.Equal(t, 1, strings.Count(files[edit.File], edit.Old))
				files[edit.File] = strings.Replace(files[edit.File], edit.Old, edit.New, 1)
			}
			require.Contains(t, strings.Join(refusals(t, load(tc.Registry), files), "\n"), tc.Reason)
		})
	}
	require.Len(t, seen, len(reasons))
}

func TestWriterRecipes_KeepTheReferencePair(t *testing.T) {
	registry, err := embedding.EmbeddedRegistry()
	require.NoError(t, err)
	reference, _ := testfixture.ListedPairs(t)
	require.Equal(t, reference, registry.Writer())
	require.Equal(t, testfixture.DenseFor(reference.Document, reference.Query), steprecipe.Dense())
	require.Equal(t, testfixture.EmbedStepFor(reference.Document), steprecipe.Embed())
	require.Equal(t, map[string]any{
		"embedding_recipe_hash": "13a832d5b076a4ecac77ea73c35c5fae8fe735c7aa2763c6b74dfef65d14d5ec",
		"law_stage_recipe_hash": "11496930ffabf11a1ffd3b3f31cf155f616d15ef6272a5ff35373ba917a2338d",
	}, steprecipe.Embed().Parameters)
}

func TestDecodeStep_EmbedAcceptsOnlyTheWriter(t *testing.T) {
	for _, tc := range testfixture.PairCases(t) {
		if tc.Verdict != testfixture.PairReadable {
			continue
		}
		t.Run(tc.Name, func(t *testing.T) {
			_, err := steprecipe.DecodeStep("embed", []byte(tc.Embed), parse.Default())
			if tc.Name == "reference" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}
