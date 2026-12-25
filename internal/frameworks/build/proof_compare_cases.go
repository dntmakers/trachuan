//go:build frameworksproof

package build

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/releaseverify"
)

type ProofCaseChanges struct {
	Membership map[string][]string `json:"membership"`
	Label      []string            `json:"label"`
	Target     []string            `json:"target"`
	Question   []string            `json:"question"`
}

func (r ProofComparedRelease) report(invalidCode string) (EvaluationReport, error) {
	var report EvaluationReport
	if json.Unmarshal(r.Report, &report) != nil || !exactjson.MatchesJSON(r.Report, report) || report.Version != 1 ||
		!releaseverify.ValidFrameworksRelease(report.Release) || !isLowerHex64(report.RecipeHashes["build"]) || !isLowerHex64(report.DumpSHA256) ||
		report.QualityPass != qualityPass(report) {
		return EvaluationReport{}, proofFailure(invalidCode, errors.New("invalid compared report"))
	}
	if len(r.Golden) == 0 || digest(r.Golden) != report.CaseFileSHA256 {
		return EvaluationReport{}, proofFailure("binding", errors.New("compared golden CSV digest mismatch"))
	}
	if !reflect.DeepEqual(report.CaseCounts, CountGoldenCases(r.Cases)) || !matchesEvaluatedCases(report.Cases, r.Cases) || !matchesGoldenQuestions(r.Golden, r.Cases) {
		return EvaluationReport{}, proofFailure("evidence", errors.New("compared release evidence mismatch"))
	}
	return report, nil
}

func matchesGoldenQuestions(golden []byte, cases []GoldenCase) bool {
	questions := goldenQuestions(golden)
	if questions == nil || len(questions) != len(cases) {
		return false
	}
	for _, c := range cases {
		if c.Question == "" || questions[c.ID] != c.Question {
			return false
		}
		delete(questions, c.ID)
	}
	return true
}

func proofReportBinding(report EvaluationReport, raw []byte) ProofReportBinding {
	return ProofReportBinding{
		Release:        report.Release,
		RecipeSHA256:   report.RecipeHashes["build"],
		DumpSHA256:     report.DumpSHA256,
		CaseFileSHA256: report.CaseFileSHA256,
		ReportSHA256:   digest(raw),
		QualityPass:    report.QualityPass,
	}
}

func proofCaseChanges(before, after []GoldenCase) ProofCaseChanges {
	changes := ProofCaseChanges{Membership: map[string][]string{"public": {}, "licensed": {}}, Label: []string{}, Target: []string{}, Question: []string{}}
	old, current := map[string]GoldenCase{}, map[string]GoldenCase{}
	ids := []string{}
	for _, c := range before {
		old[c.ID] = c
		ids = append(ids, c.ID)
	}
	for _, c := range after {
		current[c.ID] = c
		ids = append(ids, c.ID)
	}
	slices.Sort(ids)
	member := func(c GoldenCase, set string) bool {
		return caseSetMember(CaseResult{Adjudication: c.Adjudication, Access: c.Access, Negative: c.Negative}, set)
	}
	for _, id := range slices.Compact(ids) {
		p, inOld := old[id]
		c, inCurrent := current[id]
		for _, set := range []string{"public", "licensed"} {
			if member(p, set) != member(c, set) {
				changes.Membership[set] = append(changes.Membership[set], id)
			}
		}
		if !inOld || !inCurrent {
			continue
		}
		if p.Adjudication != c.Adjudication || p.Negative != c.Negative {
			changes.Label = append(changes.Label, id)
		}
		if p.Target != c.Target {
			changes.Target = append(changes.Target, id)
		}
		if p.Question != c.Question {
			changes.Question = append(changes.Question, id)
		}
	}
	return changes
}
