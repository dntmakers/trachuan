package detector

import (
	"fmt"
	"slices"
)

func GapProfilePins(mode string) (string, string, error) {
	switch mode {
	case "observe":
		return "b93756aaff196ca4778064ef244306adba7a9b598b582710cd4f6ad834861856", "33319f4677b884ad4af6f9086581c2d99401f2ac1e5abf60402ff46c303dd6f8", nil
	case "enforce":
		return "b0b75ce397a8afed441ef8d9e6ba6f6d1396731b1bf27820d10203c97ca23058", "0e4627b4a6e81ff2ea8692f4b2a0aa6b4a55bd83b508e0c9d5b64474fbb50d6d", nil
	default:
		return "", "", fmt.Errorf("unknown gap profile mode")
	}
}

func CheckedGapProfile(mode, registry, recipe string) ([]Detector, error) {
	wantRegistry, wantRecipe, err := GapProfilePins(mode)
	if err != nil {
		return nil, err
	}
	severity := Review
	if mode == "enforce" {
		severity = Blocking
	}
	if registry != wantRegistry || recipe != wantRecipe {
		return nil, fmt.Errorf("gap profile pin mismatch")
	}
	specs := frozenGapCrossSignal()
	specs = append(specs, Detector{ID: "knowledge_stale", Version: 2, Semantics: 2, Subject: SubjectStageItem,
		Inputs: []string{"build.knowledge-report.json", "eval.gap-inventory.json"}, Severity: severity,
		Fingerprint: []string{"stage", "item_key", "kind", "detail", "C", "O"}, Discriminator: DiscriminatorGapDetail,
		Completeness: "knowledge_report_and_gap_inventory_fully_read"})
	slices.SortFunc(specs, compareByID)
	if hashOf(specs) != wantRegistry {
		return nil, fmt.Errorf("compiled gap profile differs from reviewed pin")
	}
	return specs, nil
}
