package build

import (
	"fmt"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/corpus/internal/taxonomy"
)

func cohortFragments(n int) []taxonomy.ArticleID {
	out := make([]taxonomy.ArticleID, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, taxonomy.ArticleID{Key: "vn:vbpl:f", Anchor: fmt.Sprintf("dieu-%d", i)})
	}
	return out
}

func cohortGate(articles int, gated, all [3][2]int, fragments int) inheritanceGate {
	gate := withFragments(referenceGateFixture(strings.Repeat("a", 64), articles, gated), all, cohortFragments(fragments)...)
	finishReferenceGate(&gate, false)
	return gate
}

func TestInheritanceGate_CohortRelations(t *testing.T) {
	for _, tc := range []struct {
		name  string
		gate  inheritanceGate
		valid bool
	}{
		{"one fragment", cohortGate(100, [3][2]int{{99, 99}, {99, 99}, {99, 99}}, [3][2]int{{100, 100}, {100, 100}, {100, 100}}, 1), true},
		{"multi-family fragment", cohortGate(100, [3][2]int{{99, 99}, {99, 99}, {99, 99}}, [3][2]int{{100, 101}, {100, 101}, {100, 101}}, 1), true},
		{"fragment absent from deeper rows", cohortGate(100, [3][2]int{{99, 99}, {99, 99}, {99, 99}}, [3][2]int{{100, 100}, {99, 99}, {99, 99}}, 1), true},
		{"gated level 2 below non-fragment entries", cohortGate(100, [3][2]int{{94, 94}, {90, 100}, {85, 100}}, [3][2]int{{94, 100}, {90, 100}, {85, 100}}, 1), false},
		{"removed level 2 below fragments", cohortGate(100, [3][2]int{{99, 100}, {90, 100}, {85, 100}}, [3][2]int{{100, 101}, {91, 101}, {86, 101}}, 2), false},
		{"gated numerator above denominator", cohortGate(100, [3][2]int{{100, 99}, {90, 100}, {85, 100}}, [3][2]int{{101, 101}, {91, 101}, {86, 101}}, 1), false},
		{"removed denominator negative", cohortGate(100, [3][2]int{{99, 99}, {90, 101}, {85, 100}}, [3][2]int{{100, 100}, {91, 100}, {86, 101}}, 1), false},
		{"removed numerator above removed denominator", cohortGate(100, [3][2]int{{95, 99}, {90, 100}, {85, 100}}, [3][2]int{{100, 100}, {90, 100}, {85, 100}}, 1), false},
		{"removed numerator negative", cohortGate(100, [3][2]int{{99, 99}, {90, 100}, {86, 100}}, [3][2]int{{100, 100}, {90, 100}, {85, 101}}, 1), false},
		{"empty non-fragment cohort", cohortGate(2, [3][2]int{{1, 1}, {0, 0}, {0, 0}}, [3][2]int{{2, 2}, {0, 0}, {0, 0}}, 2), false},
		{"empty non-fragment cohort with zero rows", cohortGate(2, [3][2]int{}, [3][2]int{{2, 2}, {2, 2}, {2, 2}}, 2), true},
		{"no fragments differ", cohortGate(100, [3][2]int{{100, 100}, {90, 100}, {85, 100}}, [3][2]int{{100, 101}, {90, 100}, {85, 100}}, 0), false},
		{"no fragments equal", cohortGate(100, [3][2]int{{100, 100}, {90, 100}, {85, 100}}, [3][2]int{{100, 100}, {90, 100}, {85, 100}}, 0), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validInheritanceGate(tc.gate); got != tc.valid {
				t.Fatalf("valid=%t, want %t: rows %v all %v", got, tc.valid, rowCounts(tc.gate), *tc.gate.AllEntryRows)
			}
		})
	}
}
