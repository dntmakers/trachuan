//go:build frameworksproof

package proof

import "slices"

var growthRetrievalGroups = []string{"cis:kubernetes", "cis:linux"}

const growthMinGroupCodes = 8

func requireGrowthRetrievalGroups(families [][2]string) error {
	members := map[string]int{}
	for _, pair := range families {
		members[pair[1]]++
	}
	var grouped []string
	for name, count := range members {
		if count > 1 {
			grouped = append(grouped, name)
		}
	}
	slices.Sort(grouped)
	if !slices.Equal(grouped, growthRetrievalGroups) {
		return errGrowthRetrievalGroups
	}
	for _, name := range grouped {
		if members[name] <= growthMinGroupCodes {
			return errGrowthRetrievalGroups
		}
	}
	return nil
}
