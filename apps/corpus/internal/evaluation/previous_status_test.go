package evaluation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/internal/retrieval"
)

var statusRows = []struct {
	status string
	want   bool
}{
	{retrieval.StatusProvisionalOldProduct, true},
	{retrieval.StatusOldProductDevelopment, true},
	{"", false},
	{"unknown", false},
	{"PROVISIONAL-OLD-PRODUCT", false},
	{"Old-Product+Development", false},
	{" old-product+development", false},
	{"old-product+development\n", false},
	{"old-product development", false},
}

func TestParseDecisionReport_AbstentionStatuses(t *testing.T) {
	for _, tc := range statusRows {
		recipe := retrieval.Recipe4()
		recipe.Abstention.Status = tc.status
		recipe.Abstention.Threshold = new(.53)
		recipe.Abstention.CalibrationSHA256 = "old"
		raw, err := recipe.JSON()
		if err != nil {
			t.Fatal(err)
		}
		data := decisionReport(t, func(r map[string]any) {
			r["version"] = 5
			r["scorer"] = "agent-eval/6"
			r["retrieval_recipe"] = json.RawMessage(raw)
			r["recipes"] = map[string]string{"retrieval": recipe.Hash()}
		})
		if _, err = ParseDecisionReport(data); (err == nil) != tc.want {
			t.Errorf("status %q: err=%v want accepted=%t", tc.status, err, tc.want)
		}
	}
}

func TestPreviousRecipe_AbstentionStatuses(t *testing.T) {
	for _, tc := range statusRows {
		recipe := retrieval.Recipe3()
		recipe.Abstention.Status = tc.status
		recipe.Abstention.Threshold = new(.53)
		recipe.Abstention.CalibrationSHA256 = "old"
		previous := withComparisonRecipe(t, toleranceReport(t, .7247), recipe)
		previous.Version, previous.Scorer, previous.Country, previous.Rel = 1, "agent-eval/4", "vn", "20990101_1"
		previous.RetrievalRecipe = nil
		record := NonRegression{Mode: "exact", Arms: "hybrid", Limit: 20, Name: "recall", Gating: true, Status: "pass"}
		for name, cohort := range previous.Cohorts {
			cohort.NonRegression = []NonRegression{record}
			previous.Cohorts[name] = cohort
		}
		previous.NonRegression = []NonRegression{record}
		data, err := json.Marshal(previous)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		reportPath, metadataPath := filepath.Join(dir, "report.json"), filepath.Join(dir, "release.json")
		raw, err := json.Marshal(map[string]any{"country": "vn", "rel": "20990101_1", "retrieval_recipe": recipe})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(reportPath, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(metadataPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		_, _, err = readPreviousReport(reportPath, metadataPath)
		if (err == nil) != tc.want {
			t.Errorf("status %q: err=%v want accepted=%t", tc.status, err, tc.want)
		}
	}
}
