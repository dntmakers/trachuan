//go:build integration && faultinject

package proof

import (
	"testing"
	"time"
)

type budgetTest interface {
	Helper()
	Cleanup(func())
	Error(...any)
}

func startProofBudget(t budgetTest, now func() time.Time) {
	t.Helper()
	start := now()
	t.Cleanup(func() {
		if now().Sub(start) > 60*time.Second {
			t.Error("proof exceeded its 60-second budget")
		}
	})
}

func proofBudget(t *testing.T, parallel bool) {
	t.Helper()
	if parallel {
		t.Parallel()
	}
	startProofBudget(t, time.Now)
}

type fakeBudgetTest struct {
	cleanup  func()
	messages []any
}

func (*fakeBudgetTest) Helper()             {}
func (t *fakeBudgetTest) Cleanup(fn func()) { t.cleanup = fn }
func (t *fakeBudgetTest) Error(args ...any) { t.messages = append(t.messages, args...) }

func TestBudget_FailsOnlyAfterSixtySeconds(t *testing.T) {
	for _, tc := range []struct {
		elapsed time.Duration
		fail    bool
	}{{60 * time.Second, false}, {60*time.Second + time.Nanosecond, true}} {
		fake := &fakeBudgetTest{}
		now := time.Unix(0, 0)
		startProofBudget(fake, func() time.Time { return now })
		now = now.Add(tc.elapsed)
		fake.cleanup()
		if (len(fake.messages) > 0) != tc.fail {
			t.Fatalf("elapsed=%s messages=%v", tc.elapsed, fake.messages)
		}
		if tc.fail && fake.messages[0] != "proof exceeded its 60-second budget" {
			t.Fatalf("unexpected message: %v", fake.messages)
		}
	}
}
