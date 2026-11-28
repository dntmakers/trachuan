//go:build integration && faultinject

package proof

import "testing"

func TestProof_CrashAfterCommit(t *testing.T) {
	proofBudget(t, true)
	proveCrash(t, "after_commit:7")
}
