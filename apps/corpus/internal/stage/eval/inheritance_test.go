package eval

import (
	"encoding/json"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

func TestInheritanceQuality_NoAssignmentsDoesNotBlock(t *testing.T) {
	r := evaluation.Report{QualityPass: true}
	applyInheritance(&r, build.TaxonomyStats{}, false)
	if !r.QualityPass {
		t.Fatal("no inherited assignments blocked quality")
	}
}

func TestInheritanceQuality_GatesServedAssignments(t *testing.T) {
	for _, tc := range []struct {
		status    string
		inherited int64
		want      bool
	}{{"pass", 1, true}, {"fail", 1, false}, {"unavailable", 1, false}, {"fail", 0, true}, {"unavailable", 0, true}} {
		stats := build.TaxonomyStats{Inherited: tc.inherited}
		stats.Inheritance.Status = tc.status
		r := evaluation.Report{QualityPass: true, NotRun: map[string]string{"taxonomy": "out_of_scope"}}
		applyInheritance(&r, stats, false)
		if r.QualityPass != tc.want || r.Inheritance == nil {
			t.Fatalf("status %s count %d: %+v", tc.status, tc.inherited, r)
		}
	}
}

func TestInheritanceQuality_NoTaxonomyIsOutOfScope(t *testing.T) {
	r := evaluation.Report{QualityPass: true, NotRun: map[string]string{"taxonomy": "out_of_scope"}}
	applyInheritance(&r, build.TaxonomyStats{}, false)
	if r.Inheritance != nil || r.NotRun["taxonomy"] != "out_of_scope" {
		t.Fatalf("unexpected inheritance report: %+v", r.Inheritance)
	}
}

func TestInheritanceQuality_DiagnosticDoesNotChangeOutOfScope(t *testing.T) {
	for _, status := range []string{"pass", "fail", "unavailable"} {
		t.Run(status, func(t *testing.T) {
			stats := build.TaxonomyStats{Seeds: 2, Overrides: 1}
			stats.Inheritance.Status = status
			r := evaluation.Report{QualityPass: true, NotRun: map[string]string{"taxonomy": "out_of_scope"}}
			applyInheritance(&r, stats, false)
			if r.NotRun["taxonomy"] != "out_of_scope" || r.Inheritance == nil || !r.QualityPass {
				t.Fatalf("diagnostic=%v taxonomy=%q quality=%t", r.Inheritance, r.NotRun["taxonomy"], r.QualityPass)
			}
		})
	}
}

func TestInheritanceQuality_LLMIsInScope(t *testing.T) {
	stats := build.TaxonomyStats{}
	stats.Inheritance.Status = "unavailable"
	r := evaluation.Report{QualityPass: true, NotRun: map[string]string{"taxonomy": "out_of_scope"}}
	applyInheritance(&r, stats, true)
	if _, ok := r.NotRun["taxonomy"]; ok || r.Inheritance == nil {
		t.Fatalf("taxonomy=%v diagnostic=%v", r.NotRun, r.Inheritance)
	}
}

func referenceStats(status string, inherited int64, digest *string) build.TaxonomyStats {
	stats := build.TaxonomyStats{Inherited: inherited}
	stats.Inheritance.Articles, stats.Inheritance.Status, stats.Inheritance.ReferenceSHA256 = 100, status, digest
	stats.Inheritance.Rows[0].Name, stats.Inheritance.Rows[0].Numerator, stats.Inheritance.Rows[0].Denominator = "level_2", 97, 99
	if digest != nil {
		all := stats.Inheritance.Rows
		all[0].Numerator, all[0].Denominator = 98, 100
		fragments := []taxonomy.ArticleID{{Key: "vn:vbpl:1", Anchor: "dieu-1"}}
		stats.Inheritance.AllEntryRows, stats.Inheritance.ExcludedFragments = &all, &fragments
	}
	return stats
}

func TestInheritanceAdmission_RepeatsBuildResultAndDigest(t *testing.T) {
	digest := strings.Repeat("c", 64)
	for _, tc := range []struct {
		status    string
		inherited int64
		want      bool
	}{{"pass", 3, true}, {"fail", 0, true}, {"unavailable", 0, true}, {"fail", 3, false}} {
		stats := referenceStats(tc.status, tc.inherited, &digest)
		r := evaluation.Report{QualityPass: true, NotRun: map[string]string{"taxonomy": "out_of_scope"}}
		if err := applyInheritanceAdmission(&r, stats, false, digest); err != nil {
			t.Fatal(err)
		}
		got, err := json.Marshal(r.Inheritance)
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(stats.Inheritance)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) || !strings.Contains(string(got), `"reference_sha256":"`+digest+`"`) || !strings.Contains(string(got), `"all_entry_rows":[{"name":"level_2","numerator":98,"denominator":100`) || !strings.Contains(string(got), `"excluded_fragments":[{"document_key":"vn:vbpl:1","anchor":"dieu-1"}]`) || r.QualityPass != tc.want {
			t.Fatalf("%s/%d: report %s quality %t, want %s quality %t", tc.status, tc.inherited, got, r.QualityPass, want, tc.want)
		}
	}
}

func TestInheritanceAdmission_RequiresDigestAgreement(t *testing.T) {
	digest, empty := strings.Repeat("c", 64), ""
	for _, tc := range []struct {
		name  string
		stats build.TaxonomyStats
		eval  string
		ok    bool
	}{
		{"same digest", referenceStats("pass", 1, &digest), digest, true},
		{"same absence", referenceStats("unavailable", 0, &empty), "", true},
		{"no taxonomy layer", build.TaxonomyStats{}, digest, true},
		{"different digest", referenceStats("pass", 1, &digest), strings.Repeat("d", 64), false},
		{"build absent eval present", referenceStats("unavailable", 0, &empty), digest, false},
		{"build present eval absent", referenceStats("pass", 1, &digest), "", false},
		{"legacy seed gate", referenceStats("pass", 1, nil), digest, false},
		{"legacy seed gate without reference", referenceStats("unavailable", 0, nil), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := evaluation.Report{QualityPass: true}
			err := applyInheritanceAdmission(&r, tc.stats, false, tc.eval)
			if (err == nil) != tc.ok {
				t.Fatalf("err=%v, want ok=%t", err, tc.ok)
			}
		})
	}
}

func TestInheritanceQuality_LegacyRecordKeepsReportKeys(t *testing.T) {
	stats := referenceStats("pass", 1, nil)
	r := evaluation.Report{QualityPass: true}
	applyInheritance(&r, stats, false)
	data, err := json.Marshal(r.Inheritance)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "reference_sha256") || !r.QualityPass {
		t.Fatalf("legacy report %s quality %t", data, r.QualityPass)
	}
}

func TestInheritanceQuality_LLMWithoutDiagnosticIsInScope(t *testing.T) {
	r := evaluation.Report{QualityPass: true, NotRun: map[string]string{"taxonomy": "out_of_scope"}}
	applyInheritance(&r, build.TaxonomyStats{}, true)
	if _, ok := r.NotRun["taxonomy"]; ok {
		t.Fatal("LLM assignments marked out of scope")
	}
}
