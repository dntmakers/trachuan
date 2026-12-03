package build

import (
	"fmt"
	"sort"
	"strconv"
)

func gapDetail(gap Gap) (string, error) {
	if _, ok := gapKinds()[gap.Kind]; !ok {
		return "", fmt.Errorf("unknown gap kind")
	}
	if gap.Count <= 0 {
		return "", fmt.Errorf("invalid gap count")
	}
	if gap.Kind == "knowledge_stale" {
		if gap.Count != 1 {
			return "", fmt.Errorf("knowledge_stale gap count must be 1")
		}
		if gap.Citation == nil || *gap.Citation == "" {
			return "", fmt.Errorf("knowledge_stale gap requires entry id subject")
		}
		switch gap.Detail {
		case "1:1", "1:2", "1:3", "1:4":
			return gap.Detail, nil
		default:
			return "", fmt.Errorf("invalid knowledge_stale gap detail")
		}
	}
	if gap.Detail != "" {
		return "", fmt.Errorf("unexpected gap detail")
	}
	return strconv.Itoa(gap.Count), nil
}

func validateAndSortGaps(gaps []Gap) error {
	for _, gap := range gaps {
		if _, err := gapDetail(gap); err != nil {
			return err
		}
	}
	sort.SliceStable(gaps, func(i, j int) bool {
		a, b := gaps[i], gaps[j]
		ac, bc := "", ""
		if a.Citation != nil {
			ac = *a.Citation
		}
		if b.Citation != nil {
			bc = *b.Citation
		}
		for _, pair := range [][2]string{{a.Kind, b.Kind}, {a.Code, b.Code}, {a.Version, b.Version}, {ac, bc}, {a.Detail, b.Detail}} {
			if pair[0] != pair[1] {
				return pair[0] < pair[1]
			}
		}
		return a.Count < b.Count
	})
	return nil
}

func writeGaps(dir string, gaps []Gap, stages ...*stagedOutputs) error {
	if err := validateAndSortGaps(gaps); err != nil {
		return err
	}
	return writeRows(dir, "gaps.jsonl", gaps, stages...)
}
