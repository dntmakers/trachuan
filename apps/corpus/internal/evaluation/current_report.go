package evaluation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	"danny.vn/trachuan/internal/retrieval"
)

var currentRecipeDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)
var currentReportKey = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func DecodeCurrentReport(data []byte) (Report, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return Report{}, fmt.Errorf("decode report: %w", err)
	}
	for key := range fields {
		if !currentReportKey.MatchString(key) {
			return Report{}, fmt.Errorf("invalid report field name %q", key)
		}
	}
	if _, present := fields["retrieval_recipe"]; present {
		var version int
		if json.Unmarshal(fields["version"], &version) == nil && version == 1 {
			return Report{}, fmt.Errorf("version 1 current report must not contain retrieval recipe")
		}
	}
	report, err := DecodeReport(data)
	if err != nil {
		return Report{}, err
	}
	if report.Version < 1 || report.Version > 5 {
		return Report{}, fmt.Errorf("invalid current report version")
	}
	if report.Version == 1 && len(report.RetrievalRecipe) != 0 {
		return Report{}, fmt.Errorf("version 1 current report must not contain retrieval recipe")
	}
	if report.Version >= 2 && len(report.RetrievalRecipe) == 0 {
		return Report{}, fmt.Errorf("current report retrieval recipe missing")
	}
	if len(report.Recipes) != 5 {
		return Report{}, fmt.Errorf("current report recipe digests missing")
	}
	for _, name := range []string{"query", "document", "chunk", "lexical", "retrieval"} {
		if !currentRecipeDigest.MatchString(report.Recipes[name]) {
			return Report{}, fmt.Errorf("invalid current report %s digest", name)
		}
	}
	return report, nil
}

func ValidateReportSigningPolicy(report Report) error {
	scorers := map[int][]string{
		1: {"agent-eval/1", "agent-eval/2", "agent-eval/3", "agent-eval/4"},
		2: {"agent-eval/5"},
		3: {"agent-eval/6"},
		4: {"agent-eval/6"},
		5: {"agent-eval/6"},
	}
	allowed, ok := scorers[report.Version]
	if !ok {
		return fmt.Errorf("invalid report version")
	}
	if !slices.Contains(allowed, report.Scorer) {
		return fmt.Errorf("invalid scorer version")
	}
	if report.Version < 2 {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(report.RetrievalRecipe, &fields) != nil || fields == nil {
		return fmt.Errorf("version %d requires the full retrieval recipe", report.Version)
	}
	var abstention map[string]json.RawMessage
	if json.Unmarshal(fields["abstention"], &abstention) != nil || abstention == nil {
		return fmt.Errorf("version %d requires the full retrieval recipe", report.Version)
	}
	var status string
	if json.Unmarshal(abstention["status"], &status) != nil || (status != retrieval.StatusProvisionalOldProduct && status != retrieval.StatusOldProductDevelopment) {
		return fmt.Errorf("unsupported abstention status")
	}
	var version int
	if json.Unmarshal(fields["version"], &version) != nil || (version != 2 && version != 3 && version != 4) || (report.Version == 5) != (version == 4) {
		return fmt.Errorf("report version and retrieval recipe version differ")
	}
	var gate string
	if version == 4 && (json.Unmarshal(fields["query_gate"], &gate) != nil || gate != "vn-restore/1") {
		return fmt.Errorf("retrieval recipe 4 requires vn-restore/1")
	}
	return nil
}
