//go:build integration

package buildtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/evaluation"
)

func TestFixture_ProducesComparableOldProductMetrics(t *testing.T) {
	f := New(t, nil)
	_, _, art := CommitEval(t, &f)
	data, err := os.ReadFile(filepath.Join(f.Env.Artifacts.Abs(art.Path), "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report evaluation.Report
	if err = json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"exact", "ann"} {
		for _, spec := range []struct {
			name  string
			limit int
		}{{"recall", 20}, {"mrr", 8}} {
			found := false
			for _, m := range report.Cohorts["old_product"].Metrics {
				if string(m.Mode) == mode && m.Arms == "hybrid" && m.Name == spec.name && m.Limit == spec.limit && m.Denominator > 0 && m.Value != nil {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing scored old_product %s %s@%d", mode, spec.name, spec.limit)
			}
		}
	}
}
