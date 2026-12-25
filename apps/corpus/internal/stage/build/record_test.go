package build

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestCalibration_RejectsCaseAliasedThreshold(t *testing.T) {
	calibration := []byte(`{"Threshold":0.75000000000000001,"threshold":0.75}`)
	recipe := []byte(fmt.Sprintf(`{"abstention":{"threshold":0.75,"calibration_sha256":"%x"}}`, sha256.Sum256(calibration)))
	if err := verifyCalibration(recipe, calibration); err == nil {
		t.Fatal("accepted case-aliased threshold")
	}
}

func TestCalibration_RejectsDuplicateThreshold(t *testing.T) {
	calibration := []byte(`{"threshold":0.50000000000000001,"threshold":0.5}`)
	recipe := []byte(fmt.Sprintf(`{"abstention":{"threshold":0.5,"calibration_sha256":"%x"}}`, sha256.Sum256(calibration)))
	if err := verifyCalibration(recipe, calibration); err == nil {
		t.Fatal("accepted duplicate threshold")
	}
}

func TestCalibration_RejectsThresholdMismatch(t *testing.T) {
	calibration := []byte(`{"threshold":0.2}`)
	recipe := []byte(fmt.Sprintf(`{"abstention":{"threshold":0.7,"calibration_sha256":"%x"}}`, sha256.Sum256(calibration)))
	if err := verifyCalibration(recipe, calibration); err == nil {
		t.Fatal("accepted threshold mismatch")
	}
}

func TestCalibration_RejectsRoundedThresholds(t *testing.T) {
	for _, values := range [][2]string{{"0.75", "0.75000000000000001"}, {"0.75000000000000001", "0.75"}} {
		calibration := []byte(fmt.Sprintf(`{"threshold":%s}`, values[1]))
		recipe := []byte(fmt.Sprintf(`{"abstention":{"threshold":%s,"calibration_sha256":"%x"}}`, values[0], sha256.Sum256(calibration)))
		if err := verifyCalibration(recipe, calibration); err == nil {
			t.Errorf("accepted thresholds %v", values)
		}
	}
}

func TestCalibration_CalibratedStatusMustMatchTheArtifact(t *testing.T) {
	for _, tc := range []struct {
		name, recipeStatus, artifactStatus string
		want                               bool
	}{
		{"calibrated agrees", "old-product+development", "old-product+development", true},
		{"calibrated artifact provisional", "old-product+development", "provisional-old-product", false},
		{"calibrated artifact missing", "old-product+development", "", false},
		{"retained provisional with provisional artifact", "provisional-old-product", "provisional-old-product", true},
		{"retained provisional with combined artifact", "provisional-old-product", "old-product+development", true},
		{"retained provisional without artifact status", "provisional-old-product", "", true},
	} {
		calibration := []byte(fmt.Sprintf(`{"status":%q,"threshold":0.2}`, tc.artifactStatus))
		recipe := []byte(fmt.Sprintf(`{"abstention":{"threshold":0.2,"status":%q,"calibration_sha256":"%x"}}`, tc.recipeStatus, sha256.Sum256(calibration)))
		if err := verifyCalibration(recipe, calibration); (err == nil) != tc.want {
			t.Errorf("%s: err=%v want accepted=%t", tc.name, err, tc.want)
		}
	}
}

func TestRecord_ValidityCounts(t *testing.T) {
	counts := map[string]int64{"document": 2}
	addValidityCounts(counts, validityCounts{basis: map[string]int{"source_status": 1, "derived_from_text": 1}, ruleA: 1, ruleB: 2, ruleC: 3, review: map[string]int{"rule_b_skipped": 4}})
	for k, want := range map[string]int64{"documents_by_status_basis_source_status": 1, "documents_by_status_basis_derived_from_text": 1, "rule_a_corrections": 1, "rule_b_events": 2, "rule_c_conflicts": 3, "validity_review_rule_b_skipped": 4} {
		if counts[k] != want {
			t.Errorf("%s=%d want %d", k, counts[k], want)
		}
	}
}
