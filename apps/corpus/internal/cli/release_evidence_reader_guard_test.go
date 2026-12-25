package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestEvidenceDigestsReaderGuard(t *testing.T) {
	tree, err := parser.ParseFile(token.NewFileSet(), "release_row_decision.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	foundVerify, foundDecode, foundReader := false, false, false
	for _, decl := range tree.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		if fn.Name.Name == "evidenceDigests" {
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "VerifyFilesCapturedBounded" {
						foundReader = true
					}
				}
				return true
			})
			continue
		}
		if fn.Name.Name != "evidenceDigestsWith" {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			switch f := call.Fun.(type) {
			case *ast.Ident:
				foundVerify = foundVerify || f.Name == "verify"
				foundDecode = foundDecode || f.Name == "checkReleaseEvidenceFindings"
			case *ast.SelectorExpr:
				if f.Sel.Name == "ReadFile" || f.Sel.Name == "Open" || f.Sel.Name == "VerifyFiles" {
					t.Errorf("evidenceDigestsWith reopens evidence using %s", f.Sel.Name)
				}
			}
			return true
		})
	}
	if !foundVerify || !foundDecode || !foundReader {
		t.Fatal("evidence reader must verify once and decode captured bytes")
	}
}
