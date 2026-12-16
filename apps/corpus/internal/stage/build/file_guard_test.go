package build

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLawBuildFileAccessGuard(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "..", "apps", "corpus", "internal")
	allowed := map[string]string{
		"stage/build/artifact.go:artifactDirContext":                      "checks artifact member limits",
		"stage/build/metadata_reader.go:read":                             "verifies bounded metadata members",
		"stage/build/process.go:Process":                                  "writes the build record",
		"stage/build/record.go:verifyBuildArtifactContext":                "reads verified metadata and calls DecodeBuildRecord",
		"stage/build/detector_database.go:VerifyDetectorDatabase":         "reads verified artifact and calls DecodeBuildRecord",
		"stage/evidence/inputs.go:committedBuild":                         "checks artifact member presence",
		"stage/evidence/inputs.go:resolveInputs":                          "reads local record and calls DecodeBuildRecord",
		"stage/evidence/members.go:loadMembers":                           "reads local record and calls DecodeBuildRecord",
		"stage/evidence/projection.go:checkProjection":                    "reads local record and calls DecodeBuildRecord",
		"stage/evidence/schema3_authorities.go:prepareSchema3Authorities": "checks bounded verified member twice and calls DecodeBuildRecord",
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
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		tree, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if parseErr != nil {
			return parseErr
		}
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				ast.Inspect(decl, func(node ast.Node) bool {
					if lit, ok := node.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						value, _ := strconv.Unquote(lit.Value)
						if value == "build.json" {
							t.Errorf("%s declares an unguarded build file name", rel)
						}
					}
					return true
				})
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				lit, ok := node.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				value, unquoteErr := strconv.Unquote(lit.Value)
				if unquoteErr != nil || value != "build.json" {
					return true
				}
				key := filepath.ToSlash(rel) + ":" + fn.Name.Name
				if allowed[key] == "" {
					t.Errorf("%s references build.json outside an exact exception", key)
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
			t.Errorf("stale build file exception: %s", key)
		}
	}
}
