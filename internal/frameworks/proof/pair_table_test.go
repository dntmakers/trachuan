//go:build frameworksproof

package proof

import (
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const pairModule = "danny.vn/trachuan/"

var pairWatched = map[string][]string{
	"internal/embedding":             {"DocumentRecipe1", "EmbeddedRegistry", "QueryRecipe1"},
	"internal/retrieval":             {"DecodeDenseRecipe"},
	"internal/frameworks/build":      {"CheckProofPair", "DecodeProofPair", "ProofDumpPair", "ProofWriterPair", "canonicalPair", "denseRecipe", "recordedPair"},
	"internal/frameworks/proof":      {"checkStoredPair", "readStoredRelease"},
	"internal/frameworks/releaserow": {"Read", "ReadListed"},
	"internal/frameworks/serve":      {"Open"},
	"internal/frameworks/steprecipe": {"DecodeDense", "DecodeIndex", "Dense"},
}

var pairQueries = map[string]*regexp.Regexp{
	"stored vectors": regexp.MustCompile(`\bvector_send\b`),
	"release row":    regexp.MustCompile(`(?i)\b(?:from|join)\s+(?:public\.)?release\b`),
}

func pairUses(t *testing.T, name, source string) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), name, source, parser.SkipObjectResolution)
	require.NoError(t, err)
	imports := map[string]string{}
	for _, spec := range file.Imports {
		imported, unquoteErr := strconv.Unquote(spec.Path.Value)
		require.NoError(t, unquoteErr)
		watched, ours := strings.CutPrefix(imported, pairModule)
		if !ours || pairWatched[watched] == nil {
			continue
		}
		local := path.Base(watched)
		if spec.Name != nil {
			local = spec.Name.Name
		}
		require.NotEqual(t, ".", local, "%s imports %s into its own scope", name, watched)
		imports[local] = watched
	}
	uses := []string{}
	for _, decl := range file.Decls {
		owner := "package"
		fn, isFunc := decl.(*ast.FuncDecl)
		if isFunc {
			owner = fn.Name.Name
		}
		selected := map[*ast.Ident]bool{}
		for node := range ast.Preorder(decl) {
			switch node := node.(type) {
			case *ast.SelectorExpr:
				selected[node.Sel] = true
				if x, ok := node.X.(*ast.Ident); ok && slices.Contains(pairWatched[imports[x.Name]], node.Sel.Name) {
					uses = append(uses, owner+": "+path.Base(imports[x.Name])+"."+node.Sel.Name)
				}
			case *ast.Ident:
				if !selected[node] && (!isFunc || node != fn.Name) && slices.Contains(pairWatched[path.Dir(name)], node.Name) {
					uses = append(uses, owner+": "+node.Name)
				}
			case *ast.BasicLit:
				if node.Kind != token.STRING {
					continue
				}
				text, unquoteErr := strconv.Unquote(node.Value)
				require.NoError(t, unquoteErr)
				for query, pattern := range pairQueries {
					if pattern.MatchString(text) {
						uses = append(uses, owner+": "+query)
					}
				}
			}
		}
	}
	slices.Sort(uses)
	return uses
}

func proofOnly(source string) bool {
	for line := range strings.Lines(source) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			return false
		}
		if !constraint.IsGoBuild(line) {
			continue
		}
		expr, err := constraint.Parse(line)
		return err == nil && expr.Eval(func(string) bool { return true }) && !expr.Eval(func(tag string) bool { return tag != "frameworksproof" })
	}
	return false
}

func TestProofPair_EveryReaderAndEngineIsListed(t *testing.T) {
	want := map[string][]string{
		"apps/corpus/internal/cli/frameworks_proof_database.go": {"openEngine: embedding.EmbeddedRegistry", "openEngine: serve.Open"},
		"internal/frameworks/build/proof_built.go":              {"readProofBuiltRun: recordedPair"},
		"internal/frameworks/build/proof_freeze.go":             {"proofRecipes: ProofWriterPair"},
		"internal/frameworks/build/proof_historical.go":         {"ReadProofRecordedRun: recordedPair", "decodeProofBuild: recordedPair"},
		"internal/frameworks/build/proof_pair.go": {
			"CheckProofPair: ProofWriterPair", "DecodeProofPair: CheckProofPair", "DecodeProofPair: retrieval.DecodeDenseRecipe", "ProofDumpPair: canonicalPair",
			"ProofWriterPair: embedding.EmbeddedRegistry", "canonicalPair: DecodeProofPair", "recordedPair: canonicalPair",
		},
		"internal/frameworks/build/proof_signed.go": {"ReadProofSignedBuild: recordedPair"},
		"internal/frameworks/proof/baseline.go":     {"extractSignedActive: build.ProofDumpPair"},
		"internal/frameworks/proof/growth_builder.go": {
			"BuildGrowthPrefix: embedding.EmbeddedRegistry", "BuildGrowthPrefix: serve.Open",
			"runGrowthBuild: embedding.EmbeddedRegistry", "runGrowthBuild: serve.Open", "verifyBuiltReleaseRow: readStoredRelease",
		},
		"internal/frameworks/proof/growth_decode.go": {"validateGrowthFixture: embedding.DocumentRecipe1"},
		"internal/frameworks/proof/growth_embedder.go": {
			"Embed: embedding.QueryRecipe1", "NewGrowthEmbedders: embedding.DocumentRecipe1", "NewGrowthEmbedders: embedding.QueryRecipe1",
			"Recipe: embedding.DocumentRecipe1", "Recipe: embedding.QueryRecipe1",
		},
		"internal/frameworks/proof/policy.go":          {"dense: build.ProofDumpPair", "dense: build.ProofWriterPair"},
		"internal/frameworks/proof/pools_read.go":      {"ReadPoolSnapshot: readStoredRelease", "ReadPoolSnapshot: stored vectors"},
		"internal/frameworks/proof/query_vectors.go":   {"NewPinnedQueryCache: build.DecodeProofPair"},
		"internal/frameworks/proof/run_binding.go":     {"CheckRestoredRelease: readStoredRelease"},
		"internal/frameworks/proof/run_build.go":       {"frozenDifference: build.ProofWriterPair"},
		"internal/frameworks/proof/run_former_pool.go": {"ReadFormerPool: readStoredRelease"},
		"internal/frameworks/proof/run_runtime.go":     {"OpenRunServices: build.ProofWriterPair"},
		"internal/frameworks/proof/stored_release.go":  {"checkStoredPair: build.CheckProofPair", "readStoredRelease: checkStoredPair", "readStoredRelease: releaserow.Read"},
		"internal/frameworks/proof/vector_rows.go":     {"NewVectorRow: build.ProofWriterPair", "validVectorRow: build.ProofWriterPair"},
	}
	root := filepath.Join("..", "..", "..")
	got, files := map[string][]string{}, 0
	for _, dir := range []string{"apps", "internal"} {
		require.NoError(t, filepath.WalkDir(filepath.Join(root, dir), func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				return err
			}
			raw, err := os.ReadFile(name)
			if err != nil || !proofOnly(string(raw)) {
				return err
			}
			files++
			relative, err := filepath.Rel(root, name)
			if uses := pairUses(t, filepath.ToSlash(relative), string(raw)); len(uses) > 0 {
				got[filepath.ToSlash(relative)] = uses
			}
			return err
		}))
	}
	require.Len(t, ImplementationFiles(), files)
	require.Equal(t, want, got)
}

func TestPairUses_FindsEveryShapeOfCaller(t *testing.T) {
	const head = "//go:build frameworksproof\n\npackage proof\n\n"
	for name, tc := range map[string]struct {
		source string
		want   []string
	}{
		"renamed import":   {`import row "danny.vn/trachuan/internal/frameworks/releaserow"` + "\nfunc read() { _, _ = row.Read(nil, nil, nil, 0) }", []string{"read: releaserow.Read"}},
		"package variable": {`import "danny.vn/trachuan/internal/frameworks/steprecipe"` + "\nvar pinned = steprecipe.Dense()", []string{"package: steprecipe.Dense"}},
		"function value":   {`import "danny.vn/trachuan/internal/frameworks/serve"` + "\nfunc opener() any { return serve.Open }", []string{"opener: serve.Open"}},
		"second call":      {`import "danny.vn/trachuan/internal/embedding"` + "\nfunc twice() { embedding.QueryRecipe1(); embedding.QueryRecipe1() }", []string{"twice: embedding.QueryRecipe1", "twice: embedding.QueryRecipe1"}},
		"document recipe":  {`import "danny.vn/trachuan/internal/embedding"` + "\nfunc document() { embedding.DocumentRecipe1() }", []string{"document: embedding.DocumentRecipe1"}},
		"own package":      {"func other() { readStoredRelease() }", []string{"other: readStoredRelease"}},
		"own declaration":  {"func readStoredRelease() {}", []string{}},
		"stored vectors":   {"func hash() string { return `SELECT vector_send(b.embedding) FROM body_chunk b` }", []string{"hash: stored vectors"}},
		"release row":      {"const query = `SELECT dense_recipe FROM public.release`", []string{"package: release row"}},
		"another package":  {`import "danny.vn/trachuan/internal/frameworks/parse"` + "\nfunc read() { parse.Read() }", []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			require.True(t, proofOnly(head+tc.source))
			require.Equal(t, tc.want, pairUses(t, "internal/frameworks/proof/invented.go", head+tc.source))
		})
	}
	require.False(t, proofOnly("//go:build !frameworksproof\n\npackage proof\n"))
	require.False(t, proofOnly("package proof\n"))
}
