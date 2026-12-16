package evaluate

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/build"
)

func TestInvariant_UsesValidatedVersion(t *testing.T) {
	calls := 0
	engine := twoPathEngine{calls: &calls}
	req := EvaluationRequest{Cases: []GoldenCase{{ID: "p", Adjudication: "accepted", Question: "p", Access: "free"}, {ID: "n", Adjudication: "accepted", Question: "n", Negative: true}}}
	public, err := build.CalibrateCases(t.Context(), engine, req.Cases, req.CaseFileSHA256)
	if err != nil {
		t.Fatal(err)
	}
	req.Calibration, req.EntitledCalibration = &public, &public
	if err = checkCalibration(t.Context(), engine, req, 2); err != nil || calls != 0 {
		t.Fatalf("version 2: calls=%d err=%v", calls, err)
	}
}
