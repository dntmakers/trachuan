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
		return fmt.Errorf("unsupported relate recipe")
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
		return fmt.Errorf("unsupported relate recipe")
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
	var reportRaw []byte
	if recipeVersion == 6 {
		reportRaw, err = state.read(base, "relate", knowledgeReportOutput)
		if err != nil {
			return err
		}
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
	if recipeVersion == 5 {
		for _, g := range want.gaps {
			if g.Kind == "knowledge_stale" {
				return fmt.Errorf("recipe 5 artifact cannot carry knowledge_stale gaps")
			}
		}
		if len(want.records) > 0 {
			return fmt.Errorf("recipe 5 artifact cannot carry knowledge report records")
		}
		if err = compareTypedEdges(gotEdges, want.edges, false); err != nil {
			return err
		}
		var gotGaps []Gap
		gotGaps, err = decodeRows[Gap](gapsRaw)
		if err != nil {
			return err
		}
		if !equalGaps(gotGaps, want.gaps) {
			return fmt.Errorf("relate artifact gaps mismatch")
		}
		return nil
	}
	if err = compareTypedEdges(gotEdges, want.edges, true); err != nil {
		return err
	}
	if !bytes.Equal(edgesRaw, want.edgesBytes) {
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

type keyCompareMessages struct {
	dupWant  string
	dupGot   string
	extra    string
	missing  string
	count    string
	order    string
	asStatic bool
}

func compareOrderedKeys(gotKeys, wantKeys []string, msgs keyCompareMessages) error {
	fail := func(msg string) error {
		if msgs.asStatic {
			return staticEvaluationError(msg)
		}
		return fmt.Errorf("%s", msg)
	}
	wantSet := make(map[string]struct{}, len(wantKeys))
	for _, key := range wantKeys {
		if msgs.dupWant != "" {
			if _, dup := wantSet[key]; dup {
				return fail(msgs.dupWant)
			}
		}
		wantSet[key] = struct{}{}
	}
	gotSet := make(map[string]struct{}, len(gotKeys))
	for _, key := range gotKeys {
		if _, dup := gotSet[key]; dup {
			return fail(msgs.dupGot)
		}
		if _, ok := wantSet[key]; !ok {
			return fail(msgs.extra)
		}
		gotSet[key] = struct{}{}
	}
	for _, key := range wantKeys {
		if _, ok := gotSet[key]; !ok {
			return fail(msgs.missing)
		}
	}
	if len(gotKeys) != len(wantKeys) {
		return fail(msgs.count)
	}
	for i := range wantKeys {
		if gotKeys[i] != wantKeys[i] {
			return fail(msgs.order)
		}
	}
	return nil
}

func compareTypedEdges(got, want []relate.TypedEdge, checkTextSource bool) error {
	wantKeys := make([]string, len(want))
	for i, edge := range want {
		wantKeys[i] = publicKeyID(edge.PublicKey())
	}
	gotKeys := make([]string, len(got))
	for i, edge := range got {
		gotKeys[i] = publicKeyID(edge.PublicKey())
	}
	err := compareOrderedKeys(gotKeys, wantKeys, keyCompareMessages{
		dupGot:  "relate artifact has duplicate edge key",
		extra:   "relate artifact has extra edge key",
		missing: "relate artifact missing edge key",
		count:   "relate artifact edge count mismatch",
		order:   "edges out of order",
	})
	if err != nil {
		return err
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Kind != w.Kind {
			return fmt.Errorf("relate artifact kind mismatch")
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

func equalGaps(got, want []Gap) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Kind != w.Kind || g.Code != w.Code || g.Version != w.Version || !equalStringPtr(g.Citation, w.Citation) || g.Count != w.Count || g.Detail != w.Detail {
			return false
		}
	}
	return true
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
