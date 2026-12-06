package releasechange

import (
	"fmt"
	"reflect"
	"regexp"

	"danny.vn/trachuan/apps/corpus/internal/detector"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

type GapProfileBinding struct {
	Version                int                 `json:"version"`
	ObservationContract    string              `json:"observation_contract"`
	GapPolicy              stage.GapPolicy     `json:"gap_policy"`
	EvidenceRecipeSHA256   string              `json:"evidence_recipe_sha256"`
	DetectorRegistrySHA256 string              `json:"detector_registry_sha256"`
	Detectors              []detector.Detector `json:"detectors"`
	KnowledgeSHA256        string              `json:"knowledge_sha256"`
	KnowledgeReportSHA256  string              `json:"knowledge_report_sha256"`
}

func VerifyGapProfileBinding(build GapProfileBinding, snapshot stage.Snapshot, findings FindingsFile, runPolicy *stage.GapPolicy) error {
	if build.Version != 1 || build.ObservationContract != "knowledge-stale-observation/1" || build.GapPolicy.Validate() != nil || len(build.GapPolicy.Migrations) != 1 {
		return fmt.Errorf("invalid build gap profile")
	}
	mode := build.GapPolicy.Migrations[0].Mode
	specs, err := detector.CheckedGapProfile(mode, build.DetectorRegistrySHA256, build.EvidenceRecipeSHA256)
	if err != nil || !reflect.DeepEqual(specs, build.Detectors) {
		return fmt.Errorf("build detector profile differs from reviewed profile")
	}
	digest := regexp.MustCompile(`^(none|[0-9a-f]{64})$`)
	if !digest.MatchString(build.KnowledgeSHA256) || !digest.MatchString(build.KnowledgeReportSHA256) || (build.KnowledgeSHA256 == "none") != (build.KnowledgeReportSHA256 == "none") {
		return fmt.Errorf("invalid knowledge digest pair")
	}
	if snapshot.ExtractRecordContract != stage.ExtractRecordV1 || snapshot.Recipes[stage.EvidenceStage] != build.EvidenceRecipeSHA256 || !reflect.DeepEqual(snapshot.GapPolicy, &build.GapPolicy) {
		return fmt.Errorf("snapshot differs from build gap profile")
	}
	if findings.Schema != 3 || !reflect.DeepEqual(findings.GapPolicy, &build.GapPolicy) || !reflect.DeepEqual(runPolicy, &build.GapPolicy) ||
		findings.Bindings.DetectorRegistrySHA256 != "sha256:"+build.DetectorRegistrySHA256 || findings.Bindings.EvidenceRecipeSHA256 != "sha256:"+build.EvidenceRecipeSHA256 {
		return fmt.Errorf("findings or run differs from build gap profile")
	}
	return nil
}
