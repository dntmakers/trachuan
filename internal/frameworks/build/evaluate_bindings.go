package build

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"danny.vn/trachuan/internal/frameworks/downstream"
)

func frozenGapTotals(data databaseInputs) ([]GapTotal, error) {
	access := map[string]string{}
	for _, v := range data.versions {
		access[versionKey(v.Code, v.Version)] = v.Access
	}
	counts := map[GapTotal]int{}
	for _, g := range data.gaps {
		class, blocks, err := classifyGap(g.Kind, access[versionKey(g.Code, g.Version)])
		if err != nil {
			return nil, err
		}
		key := GapTotal{Kind: g.Kind, Class: class, Blocks: blocks}
		if g.Count <= 0 || math.MaxInt-counts[key] < g.Count {
			return nil, fmt.Errorf("invalid evaluation gap count")
		}
		counts[key] += g.Count
	}
	totals := make([]GapTotal, 0, len(counts))
	for key, n := range counts {
		key.Count = n
		totals = append(totals, key)
	}
	slices.SortFunc(totals, func(a, b GapTotal) int {
		if a.Kind != b.Kind {
			return strings.Compare(a.Kind, b.Kind)
		}
		if a.Class != b.Class {
			return strings.Compare(a.Class, b.Class)
		}
		if a.Blocks == b.Blocks {
			return 0
		}
		if a.Blocks {
			return 1
		}
		return -1
	})
	return totals, nil
}

func expectedEdges(data databaseInputs) RestoredEdgesResult {
	result := RestoredEdgesResult{EdgeCount: len(data.edges), LawBasisCount: len(data.lawReleases), Pass: true}
	for _, edge := range data.edges {
		if edge.Evidence != nil {
			result.EvidenceCount++
		}
	}
	return result
}

func verifyEvaluationBindings(frozen *snapshotParseInputs, r EvaluationReport, data databaseInputs, vb validatedBuild) error {
	gaps, err := frozenGapTotals(data)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(gaps, r.Gaps) {
		return fmt.Errorf("evaluation gap totals mismatch")
	}
	if expectedEdges(data) != r.RestoredEdges {
		return fmt.Errorf("evaluation restored edges mismatch")
	}
	previous, binding, err := readFrozenPredecessor(frozen)
	if err != nil {
		return err
	}
	current, err := downstream.ReadIdentity(bytes.NewReader(vb.identityBytes))
	if err != nil || current.Header.Rel != r.Release {
		return fmt.Errorf("evaluation identity mismatch")
	}
	result, _, _, err := verifyEvaluatedDownstream(current, previous, binding, vb.manifest, vb.identityBytes, vb.changesBytes)
	if err != nil || !reflect.DeepEqual(result, r.Downstream) {
		return fmt.Errorf("evaluation downstream mismatch")
	}
	return nil
}

func CaseFilter(row CaseResult, set string) string {
	if row.Negative || !caseSetMember(row, set) {
		return "not_applicable"
	}
	modes := row.Results[callerFor(set)]
	open, filtered := modes["open"], modes["filtered"]
	if open.Error || filtered.Error {
		return "unavailable"
	}
	if open.Rank > 0 && filtered.Rank == 0 {
		return "fail"
	}
	return "pass"
}
