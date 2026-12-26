//go:build frameworksproof

package build

import (
	"errors"
	"reflect"

	"danny.vn/trachuan/internal/exactjson"
)

type ProofPreviousDiff = previousComparison

type ProofPairedAbstention = pairedEvidence

type ProofComparedRelease struct {
	Report []byte
	Golden []byte
	Cases  []GoldenCase
}

type ProofReportBinding struct {
	Release        string
	RecipeSHA256   string
	DumpSHA256     string
	CaseFileSHA256 string
	ReportSHA256   string
	QualityPass    bool
}

type ProofComparison struct {
	Before     ProofReportBinding
	After      ProofReportBinding
	Diff       ProofPreviousDiff
	Abstention ProofPairedAbstention
	Filter     map[string]FilterGate
	Changes    ProofCaseChanges
}

func CompareProofLocal(before, after ProofComparedRelease) (ProofComparison, error) {
	old, err := before.report("evidence")
	if err != nil {
		return ProofComparison{}, err
	}
	current, err := after.report("evidence")
	if err != nil {
		return ProofComparison{}, err
	}
	if old.Release == current.Release {
		return ProofComparison{}, proofFailure("binding", errors.New("compared releases are equal"))
	}
	current.Previous = &previousReference{Rel: old.Release, ReportSHA256: digest(before.Report)}
	return compareProof(before, after, old, current), nil
}

func CompareProofSigned(signed, after ProofComparedRelease, sidecar []byte) (ProofComparison, error) {
	current, err := after.report("evidence")
	if err != nil {
		return ProofComparison{}, err
	}
	reference, _, err := parsePreviousReport(signed.Report, current.Release)
	if err != nil {
		return ProofComparison{}, proofFailure("binding", err)
	}
	if reference == nil || !reflect.DeepEqual(reference, current.Previous) {
		return ProofComparison{}, proofFailure("binding", errors.New("previous report reference mismatch"))
	}
	old, err := signed.report("binding")
	if err != nil {
		return ProofComparison{}, err
	}
	comparison := compareProof(signed, after, old, current)
	if !reflect.DeepEqual(comparison.Diff, current.PreviousDiff) || !exactjson.MatchesJSON(sidecar, comparison.Abstention) {
		return ProofComparison{}, proofFailure("evidence", errors.New("stored comparison mismatch"))
	}
	return comparison, nil
}

func compareProof(before, after ProofComparedRelease, old, current EvaluationReport) ProofComparison {
	result := ProofComparison{
		Before:  proofReportBinding(old, before.Report),
		After:   proofReportBinding(current, after.Report),
		Filter:  map[string]FilterGate{},
		Changes: proofCaseChanges(before.Cases, after.Cases),
	}
	for _, set := range []string{"public", "licensed"} {
		result.Filter[set] = ComputeMetrics(current.Cases, set, nil).Filter
	}
	frozen := &snapshotParseInputs{}
	if old.CaseFileSHA256 != current.CaseFileSHA256 {
		frozen.loaded = map[string]bool{previousGoldenInput: true}
		frozen.outputs = map[string]string{previousGoldenInput: old.CaseFileSHA256}
		frozen.files = map[string][]byte{previousGoldenInput: before.Golden}
	}
	previous := previousReport{
		CaseFileSHA256: old.CaseFileSHA256,
		Version:        old.Version,
		Rel:            old.Release,
		QualityPass:    old.QualityPass,
		Cases:          old.Cases,
		CaseCounts:     old.CaseCounts,
	}
	result.Abstention = *compareRelease(frozen, previous, &current, after.Cases, true)
	result.Diff = current.PreviousDiff
	return result
}
