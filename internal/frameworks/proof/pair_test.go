//go:build frameworksproof

package proof

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/releaserow"
	"danny.vn/trachuan/internal/frameworks/steprecipe"
	"danny.vn/trachuan/internal/retrieval"
	"github.com/stretchr/testify/require"
)

func anotherPair() retrieval.DenseRecipe {
	other := steprecipe.Dense()
	other.Query.Language = "invented"
	other.QueryHash = other.Query.Hash()
	return other
}

func TestExtractSignedActive_RefusesAnotherPair(t *testing.T) {
	selected := stagedActive{Rel: activeRel, Sequence: 7}
	buildJSON := []byte(`{"retrieval_recipe":{}}`)
	manifest := signedManifest(t, nil, nil, []byte("dump"), buildJSON)
	_, pair, err := extractSignedActive(manifest, selected)
	require.NoError(t, err)
	require.JSONEq(t, string(denseBytes(t)), string(pair))
	raw, err := json.Marshal(anotherPair())
	require.NoError(t, err)
	manifest["recipes"].(map[string]any)["dense"] = json.RawMessage(raw)
	_, _, err = extractSignedActive(manifest, selected)
	require.Equal(t, CodeFreeze, Code(err))
}

func TestNewPinnedQueryCache_RefusesAnotherPair(t *testing.T) {
	source := validVectorSource()
	source.recipe = anotherPair().Query
	raw, err := json.Marshal(anotherPair())
	require.NoError(t, err)
	_, err = NewPinnedQueryCache(t.Context(), raw, source)
	require.Equal(t, CodeFreeze, Code(err))
}

func TestEnvDense_RefusesAnotherPair(t *testing.T) {
	_, err := Env{}.dense()
	require.NoError(t, err)
	_, err = Env{denseFn: anotherPair}.dense()
	require.Equal(t, CodeFreeze, Code(err))
}

func TestCheckGrowthRow_RefusesAnotherPair(t *testing.T) {
	row := &releaserow.Row{Rel: activeRel, Index: steprecipe.Index{Dense: steprecipe.Dense(), Retrieval: steprecipe.Retrieval{Version: 2, Status: "measured"}}}
	_, err := checkGrowthRow(row, activeRel, 2, nil)
	require.NoError(t, err)
	row.Index.Dense = anotherPair()
	_, err = checkGrowthRow(row, activeRel, 2, nil)
	require.Equal(t, CodeFreeze, Code(err))
}

func TestRestoredDifference_NamesAnotherPair(t *testing.T) {
	row := &releaserow.Row{Rel: activeRel, Retrieval: json.RawMessage(`{}`), Index: steprecipe.Index{Dense: steprecipe.Dense(), Retrieval: steprecipe.Retrieval{Version: 2}}}
	want := ReleaseBinding{Rel: activeRel, Recipe: 2, RetrievalRecipe: json.RawMessage(`{}`)}
	require.Equal(t, "step recipes", restoredDifference(row, want))
	row.Index.Dense = anotherPair()
	require.Equal(t, "embedding pair", restoredDifference(row, want))
}

func TestProofPair_EveryReaderChecksTheWriterPair(t *testing.T) {
	want := map[string][]string{
		"internal/frameworks/build/proof_historical.go": {"ReadProofRecordedRun: recordedPair", "decodeProofBuild: recordedPair"},
		"internal/frameworks/build/proof_pair.go":       {"DecodeProofPair: CheckProofPair", "DecodeProofPair: DecodeDenseRecipe", "ProofDumpPair: DecodeProofPair", "recordedPair: ProofDumpPair"},
		"internal/frameworks/proof/baseline.go":         {"extractSignedActive: ProofDumpPair"},
		"internal/frameworks/proof/growth_builder.go":   {"checkGrowthRow: CheckProofPair", "verifyBuiltReleaseRow: Read"},
		"internal/frameworks/proof/policy.go":           {"dense: ProofDumpPair"},
		"internal/frameworks/proof/query_vectors.go":    {"NewPinnedQueryCache: DecodeProofPair"},
		"internal/frameworks/proof/run_binding.go":      {"CheckRestoredRelease: Read", "restoredDifference: CheckProofPair"},
		"internal/frameworks/proof/run_former_pool.go":  {"ReadFormerPool: Read"},
	}
	readers := map[string]string{
		"DecodeDense": "", "DecodeIndex": "", "DecodeDenseRecipe": "", "DecodeProofPair": "", "ProofDumpPair": "", "CheckProofPair": "", "recordedPair": "",
		"Read": "releaserow", "ReadListed": "releaserow",
	}
	got := map[string][]string{}
	for _, name := range ImplementationFiles() {
		file, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "..", name), nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		calls := map[string]bool{}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			for node := range ast.Preorder(fn.Body) {
				var pkg, called string
				switch node := node.(type) {
				case *ast.SelectorExpr:
					if x, isIdent := node.X.(*ast.Ident); isIdent {
						pkg = x.Name
					}
					called = node.Sel.Name
				case *ast.CallExpr:
					if x, isIdent := node.Fun.(*ast.Ident); isIdent {
						called = x.Name
					}
				}
				if needed, listed := readers[called]; listed && strings.HasPrefix(pkg, needed) {
					calls[fn.Name.Name+": "+called] = true
				}
			}
		}
		if len(calls) > 0 {
			got[name] = slices.Sorted(maps.Keys(calls))
		}
	}
	require.Equal(t, want, got)
}
