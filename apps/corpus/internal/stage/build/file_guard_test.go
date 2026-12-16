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
	allowed := map[string]string{
		"stage/build/artifact.go:artifactDirContext":                      "checks artifact member limits",
		"stage/build/metadata_reader.go:read":                             "verifies bounded metadata members",
		"stage/build/process.go:Process":                                  "writes the build record",
		"stage/build/record.go:verifyBuildArtifactContext":                "reads verified metadata and calls DecodeBuildRecord",
		"stage/build/detector_database.go:VerifyDetectorDatabase":         "reads verified artifact and calls DecodeBuildRecord",
		"stage/evidence/inputs.go:committedBuild":                         "checks artifact member presence",
		"stage/evidence/inputs.go:resolveInputs":                          "reads local record and calls DecodeBuildRecord",
		"stage/evidence/schema3_authorities.go:prepareSchema3Authorities": "checks bounded verified member twice and calls DecodeBuildRecord",
	}
	guardLawArtifactFile(t, "build.json", allowed)
}

func TestLawReleaseFileAccessGuard(t *testing.T) {
	guardLawArtifactFile(t, "release.json", map[string]string{
		"cli/frameworks_release_row.go:runFrameworksReleaseRowWith": "writes a separate frameworks release row",
	})
}

func TestLawManifestFileAccessGuard(t *testing.T) {
	guardLawArtifactFile(t, "manifest.json", map[string]string{
		"artifact/capsule.go:declaration":                      "sets capsule member limits",
		"artifact/capsule.go:VerifyCapsule":                    "verifies capsule members",
		"batchapi/contract_input.go:layout":                    "declares an unrelated batch input manifest",
		"intake/batch.go:ReadBatch":                            "reads an unrelated intake manifest",
		"stage/releasechange/predecessor_names.go:declaration": "names the predecessor capsule manifest",
	})
}

func TestLawReportFileAccessGuard(t *testing.T) {
	guardLawArtifactFile(t, "report.json", map[string]string{
		"artifact/capsule.go:VerifyCapsule":                            "verifies capsule report member",
		"artifact/capsule.go:declaration":                              "sets capsule report size limit",
		"cli/release_gap_inventory.go:verifyReleaseGapInventory":       "reads verified report for gap inventory",
		"cli/release_row_decision.go:applyReleaseDecision":             "reads verified report for release decision",
		"evaluation/cache.go:checkArtifactSize":                        "checks report file size",
		"evaluation/report.go:WriteFiles":                              "writes evaluation report",
		"pinned/verify.go:InspectArtifact":                             "other stage report",
		"run/pinned_status.go:loadPinStatus":                           "other stage report",
		"run/status.go:artifactQuality":                                "reads report for status display",
		"stage/discover/central.go:central":                            "other stage report",
		"stage/discover/discover.go:Process":                           "other stage report",
		"stage/discover/discover.go:Resolve":                           "other stage report",
		"stage/discover/named.go:named":                                "other stage report",
		"stage/discover/resolve_scope.go:resolveScope":                 "other stage report",
		"stage/discover/seed_history.go:legacyMembership":              "other stage report",
		"stage/discover/seed_history.go:readObservation":               "other stage report",
		"stage/discover/seed_named.go:supplementNamed":                 "other stage report",
		"stage/embed/artifact.go:readReport":                           "other stage report",
		"stage/embed/embed.go:Process":                                 "other stage report",
		"stage/eval/eval.go:Process":                                   "checks written report size",
		"stage/eval/eval.go:Resolve":                                   "reads and decodes verified evaluation report",
		"stage/eval/gap_inventory.go:ReadVerifiedEvalInputs":           "returns verified report bytes",
		"stage/eval/gap_inventory.go:ReadVerifiedMemberContext":        "allows verified report member",
		"stage/evidence/inputs.go:resolveInputs":                       "reads verified report for evidence input",
		"stage/extract/component_process.go:processComponents":         "other stage report",
		"stage/extract/extract.go:Process":                             "other stage report",
		"stage/extract/extract.go:Resolve":                             "other stage report",
		"stage/fetch/bundle.go:Resolve":                                "other stage report",
		"stage/fetch/bundle.go:writeBundleWithBaseline":                "other stage report",
		"stage/fetch/bundle_chinhphu.go:writeChinhphuEvidence":         "other stage report",
		"stage/fetch/component_members.go:readComponentMembersContext": "other stage report",
		"stage/fetch/control.go:compareControl":                        "other stage report",
		"stage/fetch/fetch.go:processItem":                             "other stage report",
		"stage/fetch/resolve_chinhphu.go:resolveChinhphu":              "other stage report",
		"stage/fetch/reuse.go:loadBaseline":                            "other stage report",
		"stage/fetch/reuse_copy.go:publishReuse":                       "other stage report",
		"stage/relate/relate.go:Process":                               "other stage report",
		"stage/relate/relate.go:Resolve":                               "other stage report",
		"stage/relate/text.go:textRelationsWithResolver":               "other stage report",
		"stage/types.go:declaration":                                   "declares previous report member name",
	})
}

func TestLawCalibrationFileAccessGuard(t *testing.T) {
	guardLawArtifactFile(t, "calibration.json", map[string]string{
		"stage/build/artifact.go:artifactDirContext":       "checks artifact member limits",
		"stage/build/metadata_reader.go:read":              "verifies bounded metadata members",
		"stage/build/process.go:Process":                   "writes calibration",
		"stage/build/record.go:verifyBuildArtifactContext": "reads and validates calibration before retaining its bytes",
	})
}

func guardLawArtifactFile(t *testing.T, name string, allowed map[string]string) {
	t.Helper()
	root := filepath.Join("..", "..", "..", "..", "..", "apps", "corpus", "internal")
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
						if value == name {
							key := filepath.ToSlash(rel) + ":declaration"
							if allowed[key] == "" {
								t.Errorf("%s declares an unguarded %s file name", rel, name)
							} else {
								seen[key] = true
							}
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
				if unquoteErr != nil || value != name {
					return true
				}
				key := filepath.ToSlash(rel) + ":" + fn.Name.Name
				if allowed[key] == "" {
					t.Errorf("%s references %s outside an exact exception", key, name)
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
