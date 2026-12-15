package build

import (
	"fmt"
	"reflect"
	"slices"
)

func InvariantClasses() []string {
	return []string{"control_text", "body_index", "mapping_evidence", "text_gaps", "source_files"}
}

func InvariantCallers(licensed []string) ([]string, string) {
	codes := slices.Clone(licensed)
	slices.Sort(codes)
	codes = slices.Compact(codes)
	callers := []string{"free-only"}
	if len(codes) < 2 {
		return callers, "not_applicable"
	}
	return append(callers, codes...), "evaluated"
}

func validInvariant(result InvariantResult, licensed []string, four bool) bool {
	callers, coverage := InvariantCallers(licensed)
	if result.MixedCoverage != coverage || len(result.Callers) != len(callers) {
		return false
	}
	classes := InvariantClasses()
	pass := true
	for i, c := range result.Callers {
		if c.Caller != callers[i] || len(c.Classes) != len(classes) {
			return false
		}
		calibration := "pass"
		if len(licensed) == 0 && !four {
			calibration = "not_applicable"
		}
		if c.Calibration != calibration && c.Calibration != "fail" && c.Calibration != "unavailable" {
			return false
		}
		success := len(c.Failures) == 0 && c.Calibration == calibration
		for _, name := range classes {
			evidence, ok := c.Classes[name]
			if !ok {
				return false
			}
			if len(licensed) == 0 {
				if evidence.Status != "not_applicable" || evidence.PositiveControl || !evidence.Pass {
					return false
				}
			} else {
				if evidence.Status != "evaluated" && evidence.Status != "unavailable" {
					return false
				}
				classPass := evidence.Status == "evaluated" && evidence.PositiveControl
				for _, failure := range c.Failures {
					if failure.Class == name {
						classPass = false
					}
				}
				if evidence.Pass != classPass {
					return false
				}
			}
			success = success && evidence.Pass
		}
		if c.Pass != success {
			return false
		}
		pass = pass && success
	}
	return pass == result.Pass
}

func evidenceGates(frozen *snapshotParseInputs, r EvaluationReport, data databaseInputs, vb validatedBuild) error {
	if err := verifyEvaluationBindings(frozen, r, data, vb); err != nil {
		return err
	}
	four := vb.manifest.Recipe.Version == 4
	versions := map[string]int{}
	var licensed []string
	for _, v := range data.versions {
		versions[v.Code]++
		if v.Access == "licensed" {
			licensed = append(licensed, v.Code)
		}
	}
	if !validInvariant(r.Invariant, licensed, four) || len(r.CaseSets) != 2 || len(r.Floors) != 2 {
		return fmt.Errorf("incomplete evaluation evidence")
	}
	for _, set := range []string{"public", "licensed"} {
		expected := ComputeMetrics(r.Cases, set, versions)
		if !reflect.DeepEqual(expected, r.CaseSets[set]) {
			return fmt.Errorf("evaluation metric mismatch")
		}
		floor, err := frozen.evaluationFloor(set, expected)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(floor, r.Floors[set]) {
			return fmt.Errorf("evaluation floor mismatch")
		}
	}
	return nil
}

func (frozen *snapshotParseInputs) evaluationFloor(set string, metrics CaseSetMetrics) (FloorResult, error) {
	name := "sources/frameworks-floors.yaml"
	if set == "licensed" {
		name = "trachuan/floors.yaml"
	}
	file, err := frozen.read(name, true)
	if err != nil {
		return FloorResult{}, err
	}
	if file == nil {
		return checkFloors(nil, "", metrics), nil
	}
	baselines, err := parseFloors(file)
	if err != nil {
		return FloorResult{}, err
	}
	return checkFloors(baselines, digest(file), metrics), nil
}

func completeOutcomes(modes map[string]CaseOutcome, negative bool) bool {
	names := []string{"open", "filtered"}
	if negative {
		names = names[:1]
	}
	if len(modes) != len(names) {
		return false
	}
	for _, name := range names {
		o, ok := modes[name]
		if !ok || o.Rank < 0 || o.Rank > 8 || o.Miss != (!negative && o.Rank == 0) || negative && o.Rank != 0 {
			return false
		}
		if o.Error {
			if o.Abstention != "error" || o.Rank != 0 {
				return false
			}
		} else if !validAbstention(o) {
			return false
		}
	}
	return true
}
