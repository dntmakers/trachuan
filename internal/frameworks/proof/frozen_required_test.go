//go:build frameworksproof

package proof

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
	"github.com/stretchr/testify/require"
)

func frozenFunctions(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	var names []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !fn.Name.IsExported() {
				continue
			}
			for _, param := range fn.Type.Params.List {
				star, isPointer := param.Type.(*ast.StarExpr)
				if !isPointer {
					continue
				}
				if x, isIdent := star.X.(*ast.Ident); isIdent && x.Name == "Frozen" {
					names = append(names, fn.Name.Name)
				}
			}
		}
	}
	slices.Sort(names)
	return names
}

func TestExportedFunctions_NeedAFreeze(t *testing.T) {
	s := newStoredRun(t)
	raw, encodeErr := EncodeRecord(s.record)
	require.NoError(t, encodeErr)
	evidence := s.evidence(t)
	calls := map[string]func() error{
		"AssembleRun":     func() error { _, err := AssembleRun(nil, evidence); return err },
		"BuildPairs":      func() error { _, err := BuildPairs(t.Context(), Env{}, nil, nil, nil, nil); return err },
		"CollectRun":      func() error { _, err := CollectRun(t.Context(), Env{}, nil, nil, nil, nil); return err },
		"ComparePoolRows": func() error { _, err := ComparePoolRows(nil, evidence.Pools); return err },
		"CompareReleases": func() error { _, err := CompareReleases(nil, build.ProofComparedRelease{}, nil); return err },
		"DecodeComparisons": func() error {
			_, err := DecodeComparisons(strings.NewReader(""), nil, nil)
			return err
		},
		"DecodeRunRecord":  func() error { _, err := DecodeRunRecord(raw, nil, s.pairs, s.files); return err },
		"OpenRunServices":  func() error { _, err := OpenRunServices(t.Context(), nil, validVectorSource(), nil); return err },
		"ReconcileReplays": func() error { _, err := ReconcileReplays(nil, nil); return err },
		"ReplayReleases":   func() error { _, err := ReplayReleases(nil, s.pairs); return err },
	}
	require.Equal(t, frozenFunctions(t), slices.Sorted(maps.Keys(calls)))
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			var err error
			require.NotPanics(t, func() { err = call() })
			require.Equal(t, CodeInternal, Code(err))
		})
	}
}
