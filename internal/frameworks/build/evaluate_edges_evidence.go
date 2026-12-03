package build

import (
	"slices"
	"sort"

	"danny.vn/trachuan/internal/frameworks/registry"
	"danny.vn/trachuan/internal/frameworks/relate"
)

func compareRestoredEvidence(wantEdges []relate.TypedEdge, wantVersions []registry.Framework, relateVersion int, gotMappings []restoredMappingRow, gotEvidence []restoredEvidenceRow, mappingByID map[int64]restoredMappingRow, versionsByID map[int64]restoredVersion) error {
	evByMappingID := make(map[int64][]restoredEvidenceRow, len(gotEvidence))
	for _, ev := range gotEvidence {
		if _, ok := mappingByID[ev.mappingID]; !ok {
			return staticEvaluationError("restored evidence orphan row")
		}
		evByMappingID[ev.mappingID] = append(evByMappingID[ev.mappingID], ev)
	}
	for i, wantEdge := range wantEdges {
		gotRow := gotMappings[i]
		evs := evByMappingID[gotRow.id]
		if gotRow.kind == "control_law" {
			if len(evs) == 0 {
				return staticEvaluationError("restored control_law edge missing evidence")
			}
			if len(evs) > 1 {
				return staticEvaluationError("restored control_law edge multiple evidence rows")
			}
			if len(evs[0].licensedVersionIDs) != 0 {
				return staticEvaluationError("restored control_law evidence dependency mismatch")
			}
			if evs[0].textSource != nil {
				return staticEvaluationError("restored control_law evidence text_source mismatch")
			}
		}
		if len(evs) > 1 {
			return staticEvaluationError("restored edge multiple evidence rows")
		}
		if wantEdge.Evidence == nil {
			if len(evs) != 0 {
				return staticEvaluationError("restored evidence unexpected row")
			}
			continue
		}
		if len(evs) == 0 {
			return staticEvaluationError("restored evidence missing row")
		}
		ev := evs[0]
		if ev.kind != gotRow.kind {
			return staticEvaluationError("restored evidence kind mismatch")
		}
		if ev.evidence != wantEdge.Evidence.Value {
			return staticEvaluationError("restored evidence value mismatch")
		}
		gotRequires, depErr := canonicalDependencyHandles(ev.licensedVersionIDs, versionsByID)
		if depErr != nil {
			return depErr
		}
		wantRequires, _, reqErr := expectedEvidenceRequires(wantVersions, relateVersion, wantEdge)
		if reqErr != nil || !slices.Equal(gotRequires, wantRequires) {
			return staticEvaluationError("restored evidence dependency mismatch")
		}
		if !equalStringPtr(ev.textSource, wantEdge.Evidence.TextSource) {
			return staticEvaluationError("restored evidence text_source mismatch")
		}
	}
	return nil
}

func canonicalDependencyHandles(ids []int64, versionsByID map[int64]restoredVersion) ([]string, error) {
	handles := make([]string, 0, len(ids))
	for i, id := range ids {
		if i > 0 && id <= ids[i-1] {
			return nil, staticEvaluationError("restored evidence dependencies not canonical")
		}
		v, ok := versionsByID[id]
		if !ok || v.access != "licensed" {
			return nil, staticEvaluationError("restored evidence dependency mismatch")
		}
		handles = append(handles, "fw:"+versionKey(v.code, v.version))
	}
	sort.Strings(handles)
	return handles, nil
}

func compareRestoredLawBasis(wantLaw []lawRelease, gotMappings []restoredMappingRow, gotBasis []restoredLawBasis) error {
	wantByCountry := make(map[string]string, len(wantLaw))
	for _, entry := range wantLaw {
		wantByCountry[entry.Country] = entry.Rel
	}
	seen := make(map[string]bool, len(gotBasis))
	for _, row := range gotBasis {
		if seen[row.country] {
			return staticEvaluationError("restored mapping_law_basis duplicate country")
		}
		seen[row.country] = true
		wantRel, ok := wantByCountry[row.country]
		if !ok {
			return staticEvaluationError("restored mapping_law_basis extra row")
		}
		if row.rel != wantRel {
			return staticEvaluationError("restored mapping_law_basis release mismatch")
		}
	}
	for country := range wantByCountry {
		if !seen[country] {
			return staticEvaluationError("restored mapping_law_basis missing row")
		}
	}
	for _, row := range gotMappings {
		if row.kind == "control_law" {
			if row.lawCountry == nil || !seen[*row.lawCountry] {
				return staticEvaluationError("restored mapping_law_basis missing row")
			}
		}
	}
	return nil
}
