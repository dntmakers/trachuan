package evaluation

import (
	"encoding/json"
	"fmt"
	"regexp"
)

var currentRecipeDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

var currentReportRecipeVersions = map[int]map[int]bool{
	2: {2: true, 3: true},
	3: {2: true, 3: true},
	4: {2: true, 3: true},
	5: {4: true},
}

func DecodeCurrentReport(data []byte) (Report, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) == nil {
		var version int
		if json.Unmarshal(fields["version"], &version) == nil && version == 1 {
			if _, present := fields["retrieval_recipe"]; present {
				return Report{}, fmt.Errorf("version 1 current report must not contain retrieval recipe")
			}
		}
	}
	report, err := DecodeReport(data)
	if err != nil {
		return Report{}, err
	}
	if report.Version < 1 || report.Version > 5 {
		return Report{}, fmt.Errorf("invalid current report version")
	}
	if report.Version >= 2 && len(report.RetrievalRecipe) == 0 {
		return Report{}, fmt.Errorf("current report retrieval recipe missing")
	}
	if report.Version >= 2 {
		var recipe struct {
			Version int `json:"version"`
		}
		if err := json.Unmarshal(report.RetrievalRecipe, &recipe); err != nil || !currentReportRecipeVersions[report.Version][recipe.Version] {
			return Report{}, fmt.Errorf("report version and retrieval recipe version differ")
		}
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
