//go:build frameworksproof

package build

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"danny.vn/trachuan/internal/frameworks/downstream"
)

type ProofSignedRun struct {
	Cases     []GoldenCase
	Report    EvaluationReport
	ReportRaw []byte
	Golden    []byte
}

type ProofSignedBuild struct {
	Controls        []Control
	RetrievalRecipe json.RawMessage
	LexicalRuntime  map[string]string
}

func ReadProofSignedBuild(raw, identity []byte) (ProofSignedBuild, error) {
	if _, err := recordedPair(raw, SelectedPair); err != nil {
		return ProofSignedBuild{}, err
	}
	manifest, runtime, err := decodeHistoricalBuildManifest(raw)
	if err != nil {
		return ProofSignedBuild{}, proofFailure("binding", err)
	}
	retrieval, err := canonicalValue(manifest.RetrievalRecipe)
	if err != nil {
		return ProofSignedBuild{}, proofFailure("binding", err)
	}
	bound, err := downstream.ReadIdentity(bytes.NewReader(identity))
	if err != nil {
		return ProofSignedBuild{}, proofFailure("binding", err)
	}
	controls := make([]Control, 0, len(bound.Controls))
	for _, record := range bound.Controls {
		control := Control{Code: record.ID.Code, Version: record.ID.Version, Citation: record.ID.Citation}
		if record.Parent != nil {
			parent := record.Parent.Citation
			control.Parent = &parent
		}
		controls = append(controls, control)
	}
	return ProofSignedBuild{Controls: controls, RetrievalRecipe: retrieval, LexicalRuntime: runtime}, nil
}

func ReadProofSignedCases(golden, raw []byte) (ProofSignedRun, error) {
	var report EvaluationReport
	if json.Unmarshal(raw, &report) != nil {
		return ProofSignedRun{}, proofFailure("binding", errors.New("signed evaluation report invalid"))
	}
	cases, err := joinSignedCases(golden, report)
	if err != nil {
		return ProofSignedRun{}, proofFailure("binding", err)
	}
	return ProofSignedRun{Cases: cases, Report: report, ReportRaw: raw, Golden: golden}, nil
}

func joinSignedCases(golden []byte, report EvaluationReport) ([]GoldenCase, error) {
	reader := csv.NewReader(bytes.NewReader(golden))
	columns, err := goldenColumns(reader)
	if err != nil {
		return nil, err
	}
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, hide("read golden rows", err)
	}
	if len(rows) != len(report.Cases) {
		return nil, errors.New("signed case roster mismatch")
	}
	seen := map[string]bool{}
	cases := make([]GoldenCase, 0, len(rows))
	for i, row := range rows {
		get := func(name string) string { return row[columns[name]] }
		result := report.Cases[i]
		negative, parseErr := strconv.ParseBool(get("expect_abstain"))
		if parseErr != nil || get("question") == "" || seen[result.ID] || get("id") != result.ID ||
			negative != result.Negative || get("framework_code") != result.Code || !signedTarget(result, get("adjudication")) {
			return nil, errors.New("signed case mismatch")
		}
		seen[result.ID] = true
		cases = append(cases, GoldenCase{
			ID: result.ID, Question: get("question"), Code: result.Code, Version: result.Version, Target: result.Target,
			Access: result.Access, Negative: result.Negative, Adjudication: result.Adjudication, Reason: get("reason"),
		})
	}
	return cases, nil
}

func signedTarget(result CaseResult, adjudication string) bool {
	if result.Adjudication == "out_of_release" {
		return !result.Negative && result.Target == ""
	}
	if result.Adjudication != adjudication {
		return false
	}
	if result.Negative {
		return result.Target == ""
	}
	return strings.HasPrefix(result.Target, fmt.Sprintf("fw:%s:%s#", result.Code, result.Version))
}
