package build

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"danny.vn/trachuan/internal/frameworks/businesskey"
	"danny.vn/trachuan/internal/frameworks/relate"
)

func relateRecipeV4() recipe {
	return recipe{
		Name:    "relate",
		Version: 4,
		Parameters: map[string]any{
			"schema":             "edges/1",
			"mapping_scope":      "cross-version/2",
			"gap_counts":         "kind-version-subject/1",
			"business_key_forms": businesskey.Forms(),
		},
	}
}

func relateRecipeV5() recipe {
	return recipe{
		Name:    "relate",
		Version: 5,
		Parameters: map[string]any{
			"schema":             "edges/2",
			"mapping_scope":      "cross-version/2",
			"gap_counts":         "kind-version-subject/1",
			"business_key_forms": businesskey.Forms(),
		},
	}
}

func validateExistingRelate(ctx context.Context, frozen *snapshotParseInputs, base string, inputs map[string]*string) error {
	state := frozen.artifactState()
	f, err := state.capture(base, "relate")
	if err != nil {
		return err
	}
	if f.manifest.Recipe.Name != "relate" {
		return fmt.Errorf("inputs or recipe changed")
	}
	schema, _ := f.manifest.Recipe.Parameters["schema"].(string)
	var expected recipe
	switch {
	case f.manifest.Recipe.Version == 4 && schema == "edges/1":
		expected = relateRecipeV4()
	case f.manifest.Recipe.Version == 5 && schema == "edges/2":
		expected = relateRecipeV5()
	case f.manifest.Recipe.Version == 6 && schema == "edges/3":
		expected = stepRecipe("relate")
	default:
		return fmt.Errorf("inputs or recipe changed")
	}
	if err = state.validateStep(base, "relate", expected, inputs); err != nil {
		return err
	}
	if expected.Version == 4 {
		_, err = readRelateRows(frozen, base)
		return err
	}
	return verifyRelateArtifact(ctx, frozen, base, expected.Version)
}

func verifyRelateArtifact(ctx context.Context, frozen *snapshotParseInputs, base string, recipeVersion int) error {
	if recipeVersion != 5 && recipeVersion != 6 {
		return fmt.Errorf("unsupported relate recipe")
	}
	state := frozen.artifactState()
	edgesRaw, err := state.read(base, "relate", "edges.jsonl")
	if err != nil {
		return err
	}
	gapsRaw, err := state.read(base, "relate", "gaps.jsonl")
	if err != nil {
		return err
	}
	reportRaw, err := state.read(base, "relate", knowledgeReportOutput)
	if err != nil {
		return err
	}
	return verifyRelateBytes(ctx, frozen, base, recipeVersion, edgesRaw, gapsRaw, reportRaw)
}

func verifyRelateBytes(ctx context.Context, frozen *snapshotParseInputs, base string, recipeVersion int, edgesRaw, gapsRaw, reportRaw []byte) error {
	var gotEdges []relate.TypedEdge
	var err error
	switch recipeVersion {
	case 5:
		gotEdges, err = decodeEdgesV2(edgesRaw)
	case 6:
		gotEdges, err = decodeEdgesV3(edgesRaw)
	default:
		return fmt.Errorf("unsupported relate recipe")
	}
	if err != nil {
		return err
	}
	want, err := deriveRelate(ctx, frozen, base)
	if err != nil {
		return err
	}
	if err = compareTypedEdges(gotEdges, want.edges, recipeVersion == 6); err != nil {
		return err
	}
	if recipeVersion == 6 && !bytes.Equal(edgesRaw, want.edgesBytes) {
		return fmt.Errorf("relate artifact edges bytes mismatch")
	}
	if !bytes.Equal(gapsRaw, want.gapsBytes) {
		return fmt.Errorf("relate artifact gaps mismatch")
	}
	if !bytes.Equal(reportRaw, want.reportBytes) {
		return fmt.Errorf("relate artifact knowledge report mismatch")
	}
	return nil
}

func compareTypedEdges(got, want []relate.TypedEdge, checkTextSource bool) error {
	wantByKey := make(map[string]relate.TypedEdge, len(want))
	for _, edge := range want {
		wantByKey[publicKeyID(edge.PublicKey())] = edge
	}
	gotByKey := make(map[string]relate.TypedEdge, len(got))
	for _, edge := range got {
		key := publicKeyID(edge.PublicKey())
		if _, ok := wantByKey[key]; !ok {
			return fmt.Errorf("relate artifact has extra edge key")
		}
		gotByKey[key] = edge
	}
	for _, edge := range want {
		if _, ok := gotByKey[publicKeyID(edge.PublicKey())]; !ok {
			return fmt.Errorf("relate artifact missing edge key")
		}
	}
	for i := range want {
		g, w := got[i], want[i]
		if publicKeyID(g.PublicKey()) != publicKeyID(w.PublicKey()) {
			return fmt.Errorf("edges out of order")
		}
		if g.Admission != w.Admission {
			return fmt.Errorf("relate artifact admission mismatch")
		}
		if g.Resolved != w.Resolved {
			return fmt.Errorf("relate artifact resolution mismatch")
		}
		if (g.Evidence == nil) != (w.Evidence == nil) {
			return fmt.Errorf("relate artifact evidence mismatch")
		}
		if g.Evidence == nil {
			continue
		}
		if g.Evidence.Value != w.Evidence.Value {
			return fmt.Errorf("relate artifact evidence mismatch")
		}
		if !slices.Equal(g.Evidence.Requires, w.Evidence.Requires) {
			return fmt.Errorf("relate artifact evidence requires mismatch")
		}
		if checkTextSource && !equalStringPtr(g.Evidence.TextSource, w.Evidence.TextSource) {
			return fmt.Errorf("relate artifact evidence text_source mismatch")
		}
	}
	return nil
}

func equalStringPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
