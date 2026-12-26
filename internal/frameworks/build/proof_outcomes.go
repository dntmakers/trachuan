//go:build frameworksproof

package build

func ProofOutcomesComplete(results map[string]map[string]CaseOutcome, negative bool) bool {
	return len(results) == 2 && completeOutcomes(results[callerFor("public")], negative) && completeOutcomes(results[callerFor("licensed")], negative)
}
