package eval

import (
	"fmt"

	"danny.vn/trachuan/apps/corpus/internal/evaluation"
	"danny.vn/trachuan/apps/corpus/internal/stage/build"
)

func applyInheritance(report *evaluation.Report, stats build.TaxonomyStats, hasLLM bool) {
	if report.NotRun != nil && (stats.Inherited > 0 || hasLLM) {
		delete(report.NotRun, "taxonomy")
	}
	if stats.Inheritance.Status == "" {
		if stats.Inherited > 0 {
			report.QualityPass = false
		}
		return
	}
	report.Inheritance = stats.Inheritance
	if stats.Inherited > 0 && stats.Inheritance.Status != "pass" {
		report.QualityPass = false
	}
}

func applyInheritanceAdmission(report *evaluation.Report, stats build.TaxonomyStats, hasLLM bool, referenceSHA256 string) error {
	if stats.Inheritance.Status != "" {
		digest := stats.Inheritance.ReferenceSHA256
		if digest == nil {
			return fmt.Errorf("build inheritance gate is a legacy seed-gated record")
		}
		if *digest != referenceSHA256 {
			return fmt.Errorf("inheritance reference digest differs between build and eval")
		}
	}
	applyInheritance(report, stats, hasLLM)
	return nil
}
