package build

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestPredecessorFileNameGuard(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "..", "apps", "corpus", "internal")
	allowed := map[string]string{
		"run/previous_report.go:freezeChoice:PreviousReportFile":                                           "writes frozen previous report",
		"run/previous_report_verified.go:prepareSignedPredecessor:PredecessorManifestFile":                 "reads signed manifest before verification",
		"run/previous_report_verified.go:freezeSignedPredecessor:PreviousReportFile":                       "writes verified report bytes",
		"run/previous_report_verified.go:freezeSignedPredecessor:PredecessorManifestFile":                  "writes verified manifest bytes",
		"stage/eval/previous_reader.go:stagePrevious:PreviousReportFile":                                   "reads and hashes frozen report bytes",
		"stage/releasechange/predecessor.go:FrozenReportRelease:PreviousReportFile":                        "reads and hashes frozen report bytes",
		"stage/releasechange/predecessor_capsule.go:LoadVerifiedPredecessor:PreviousReportFile":            "verifies and retains capsule report bytes",
		"stage/releasechange/predecessor_capsule.go:LoadVerifiedPredecessor:PredecessorManifestFile":       "verifies and retains capsule manifest bytes",
		"stage/releasechange/predecessor_names.go:declaration:PredecessorManifestFile":                     "declares capsule manifest name",
		"stage/releasechange/predecessor_names.go:CapsuleManifestSHA256:PreviousReportFile":                "computes capsule member digest",
		"stage/releasechange/predecessor_names.go:CapsuleManifestSHA256:PredecessorManifestFile":           "computes capsule member digest",
		"stage/releasechange/predecessor_verify.go:CapsuleMembers:PreviousReportFile":                      "lists verified capsule digest",
		"stage/releasechange/predecessor_verify.go:CapsuleMembers:PredecessorManifestFile":                 "lists verified capsule digest",
		"stage/releasechange/predecessor_verify.go:buildVerifiedSignedPredecessor:PreviousReportFile":      "binds verified report digest",
		"stage/releasechange/predecessor_verify.go:buildVerifiedSignedPredecessor:PredecessorManifestFile": "binds verified manifest digest",
		"stage/types.go:declaration:PreviousReportFile":                                                    "declares frozen report name",
	}
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		tree, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			label := "declaration"
			if ok {
				label = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok || id.Name != "PreviousReportFile" && id.Name != "PredecessorManifestFile" {
					return true
				}
				key := filepath.ToSlash(rel) + ":" + label + ":" + id.Name
				if allowed[key] == "" {
					t.Errorf("unguarded predecessor file reference %s", key)
				} else {
					seen[key] = true
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range allowed {
		if !seen[key] {
			t.Errorf("stale predecessor file exception %s", key)
		}
	}
}
