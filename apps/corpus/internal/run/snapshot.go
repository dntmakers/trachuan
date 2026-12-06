package run

import (
	"fmt"
	"regexp"

	"danny.vn/trachuan/apps/corpus/internal/source"
	"danny.vn/trachuan/apps/corpus/internal/stage"
)

func validateRel(rel string) error {
	matched, err := regexp.MatchString(`^[0-9]{8}(_[0-9]{1,2})?$`, rel)
	if err != nil {
		return fmt.Errorf("validate release: %w", err)
	}
	if !matched {
		return fmt.Errorf("invalid release %q", rel)
	}
	return nil
}

func CompareRel(a, b string) int { return stage.CompareRel(a, b) }

func extendSnapshot(snapshot stage.Snapshot, stages []string, recipes map[string]string) (stage.Snapshot, bool, error) {
	for _, name := range snapshot.Stages {
		recipe, ok := recipes[name]
		if !ok || snapshot.Recipes[name] != recipe {
			return stage.Snapshot{}, false, fmt.Errorf("frozen recipe differs for stage %q", name)
		}
	}
	result := snapshot
	result.Stages = append([]string(nil), snapshot.Stages...)
	result.Recipes = make(map[string]string, len(snapshot.Recipes))
	for name, recipe := range snapshot.Recipes {
		result.Recipes[name] = recipe
	}
	changed := false
	start := 0
	if len(snapshot.Stages) > 0 {
		start = len(stages)
		last := snapshot.Stages[len(snapshot.Stages)-1]
		for i, name := range stages {
			if name == last {
				start = i + 1
				break
			}
		}
	}
	for _, name := range stages[start:] {
		if name == stage.EvidenceStage && snapshot.PreviousReport == nil {
			continue
		}
		if name == "expand" {
			list, err := source.Parse(snapshot.SourceList)
			if err != nil {
				return stage.Snapshot{}, false, fmt.Errorf("parse frozen source list: %w", err)
			}
			if list.VBPL.SelectionVersion == 0 {
				continue
			}
		}
		if _, ok := result.Recipes[name]; ok {
			continue
		}
		recipe, ok := recipes[name]
		if !ok {
			return stage.Snapshot{}, false, fmt.Errorf("missing recipe for stage %q", name)
		}
		result.Stages = append(result.Stages, name)
		result.Recipes[name] = recipe
		changed = true
	}
	return result, changed, nil
}

func includedStages(stages []string, until string, previousCount int) []string {
	count := len(stages)
	if until != "" {
		for i, name := range stages {
			if name == until {
				count = i + 1
				break
			}
		}
	}
	if previousCount > count {
		count = previousCount
	}
	if count > len(stages) {
		count = len(stages)
	}
	return stages[:count]
}

func freezeStartSnapshot(snapshot stage.Snapshot, stages []string, existing bool, recipesFor func(stage.Snapshot) map[string]string) (stage.Snapshot, error) {
	if snapshot.GapPolicy != nil {
		if err := snapshot.GapPolicy.ValidateOptedIn(); err != nil {
			return stage.Snapshot{}, fmt.Errorf("validate frozen gap policy: %w", err)
		}
	}
	frozenRecipe, frozen := snapshot.Recipes["extract"]
	if frozen {
		if frozenRecipe == "" || !containsStage(snapshot.Stages, "extract") {
			return stage.Snapshot{}, fmt.Errorf("invalid frozen extract recipe")
		}
		if snapshot.ExtractRecordContract != stage.ExtractRecordLegacy && snapshot.ExtractRecordContract != stage.ExtractRecordV1 {
			return stage.Snapshot{}, fmt.Errorf("missing or unknown frozen extract record contract")
		}
	} else {
		if snapshot.ExtractRecordContract != "" || (existing && containsStage(snapshot.Stages, "extract")) {
			return stage.Snapshot{}, fmt.Errorf("extract record contract and recipe are not frozen together")
		}
		if containsStage(stages, "extract") {
			snapshot.ExtractRecordContract = stage.ExtractRecordV1
		}
	}
	if existing && snapshot.ExtractRecordContract == stage.ExtractRecordLegacy && snapshot.PreviousReport != nil && !containsStage(snapshot.Stages, stage.EvidenceStage) && containsStage(stages, stage.EvidenceStage) {
		return stage.Snapshot{}, fmt.Errorf("cannot add evidence to a legacy extract run")
	}
	recipes := recipesFor(snapshot)
	if containsStage(stages, "extract") && recipes["extract"] == "" {
		return stage.Snapshot{}, fmt.Errorf("missing recipe for stage %q", "extract")
	}
	if existing {
		updated, _, err := extendSnapshot(snapshot, stages, recipes)
		if err != nil {
			return stage.Snapshot{}, err
		}
		if updated.ExtractRecordContract != "" && (updated.Recipes["extract"] == "" || !containsStage(updated.Stages, "extract")) {
			return stage.Snapshot{}, fmt.Errorf("extract record contract and recipe are not frozen together")
		}
		return updated, nil
	}
	snapshot.Recipes = make(map[string]string, len(snapshot.Stages))
	for _, name := range snapshot.Stages {
		recipe, ok := recipes[name]
		if !ok {
			return stage.Snapshot{}, fmt.Errorf("missing recipe for stage %q", name)
		}
		snapshot.Recipes[name] = recipe
	}
	return snapshot, nil
}
