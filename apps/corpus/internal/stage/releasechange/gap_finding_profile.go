package releasechange

import (
	"fmt"
	"strconv"
	"strings"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/internal/releasechanges"
)

type VerifiedFindingPredecessor struct {
	Schema               int       `json:"schema"`
	Release              string    `json:"release"`
	RegistrySHA256       string    `json:"registry_sha256"`
	Mode                 string    `json:"mode"`
	EvidenceRecipeSHA256 string    `json:"evidence_recipe_sha256"`
	FindingsSHA256       string    `json:"findings_sha256"`
	Findings             []Finding `json:"findings"`
}

func releaseOrder(value string) (string, string, error) {
	return releasechanges.HistoricalReleaseParts(value)
}

func compareFindingReleases(left, right string) (int, error) {
	lday, lsuffix, err := releaseOrder(left)
	if err != nil {
		return 0, err
	}
	rday, rsuffix, err := releaseOrder(right)
	if err != nil {
		return 0, err
	}
	if cmp := strings.Compare(lday, rday); cmp != 0 {
		return cmp, nil
	}
	if len(lsuffix) < len(rsuffix) {
		return -1, nil
	}
	if len(lsuffix) > len(rsuffix) {
		return 1, nil
	}
	return strings.Compare(lsuffix, rsuffix), nil
}

func reviewedSpecs(mode, registry, recipe string) (map[string]detector.Detector, error) {
	specs, err := detector.CheckedGapProfile(mode, registry, recipe)
	if err != nil {
		return nil, err
	}
	out := make(map[string]detector.Detector, len(specs))
	for _, spec := range specs {
		out[spec.ID] = spec
	}
	return out, nil
}

func previousSpecs(previous VerifiedFindingPredecessor) (map[string]detector.Detector, error) {
	if previous.Findings == nil {
		return nil, fmt.Errorf("verified predecessor findings required")
	}
	if previous.Schema == 0 {
		if len(previous.Findings) != 0 || previous.RegistrySHA256 != "" || previous.Mode != "" || previous.EvidenceRecipeSHA256 != "" {
			return nil, fmt.Errorf("invalid signed predecessor absence")
		}
		return map[string]detector.Detector{}, nil
	}
	if previous.Schema == 3 {
		return reviewedSpecs(previous.Mode, previous.RegistrySHA256, previous.EvidenceRecipeSHA256)
	}
	if previous.Schema != 2 || previous.Mode != "" || previous.EvidenceRecipeSHA256 != "" {
		return nil, fmt.Errorf("invalid historical predecessor profile")
	}
	legacy6 := "53c5f4b2ba02ce3ffa7c98ec15b4efa4ba9878047f8af85d9ed41bdfdd639534"
	legacy8 := "26b1fc88be8a44fd4c63d51ce161794681e3fa8534530c95def3c56e5569e3f9"
	if previous.RegistrySHA256 != legacy6 && previous.RegistrySHA256 != legacy8 {
		return nil, fmt.Errorf("unknown historical predecessor profile")
	}
	specs, err := reviewedSpecs("observe", "b93756aaff196ca4778064ef244306adba7a9b598b582710cd4f6ad834861856", "33319f4677b884ad4af6f9086581c2d99401f2ac1e5abf60402ff46c303dd6f8")
	if err != nil {
		return nil, err
	}
	delete(specs, "knowledge_stale")
	if previous.RegistrySHA256 == legacy6 {
		delete(specs, detector.OCRLabelItemOutsideLabels)
		delete(specs, detector.TreeTranscriptionDivergence)
	}
	return specs, nil
}

func boundedSubjectOrdinal(value string, minimum int) bool {
	if value == "0" {
		return minimum == 0
	}
	if value == "" || value[0] < '1' || value[0] > '9' {
		return false
	}
	for i := 1; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	maximum := strconv.FormatInt(int64(^uint64(0)>>1), 10)
	return len(value) < len(maximum) || len(value) == len(maximum) && value <= maximum
}
