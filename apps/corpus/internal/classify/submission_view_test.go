package classify

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
)

type failSettlementLedger struct{ *memoryLedger }

func (m failSettlementLedger) Save(ctx context.Context, s Submission) error {
	if s.Settled {
		return errors.New("synthetic settlement save failure")
	}
	return m.memoryLedger.Save(ctx, s)
}

func TestSubmissionView_DurableSettlement(t *testing.T) {
	r, ledger, _, opts := screenFixture(t)
	r.Repository = failSettlementLedger{ledger}
	if _, err := r.Screen(context.Background(), opts, documents(), families()); err == nil {
		t.Fatal("expected settlement save failure")
	}
	row := ledger.rows[0]
	before := row
	views := r.SubmissionViews([]Submission{row})
	if len(views) != 1 || !views[0].WorkshopLag || views[0].SettlementUnreadable || !views[0].Submission.Settled || views[0].Submission.CostMicroUSD != 8 || views[0].Submission.State != "completed" {
		t.Fatalf("view: %+v", views)
	}
	if !reflect.DeepEqual(ledger.rows[0], before) {
		t.Fatal("view changed workshop row")
	}
	settled := views[0].Submission
	views = r.SubmissionViews([]Submission{settled})
	if views[0].WorkshopLag || views[0].SettlementUnreadable || !reflect.DeepEqual(views[0].Submission, settled) {
		t.Fatalf("up-to-date view: %+v", views)
	}
	if err := os.WriteFile(r.settlementPath(row), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	views = r.SubmissionViews([]Submission{row})
	if len(views) != 1 || !views[0].SettlementUnreadable || views[0].WorkshopLag || !reflect.DeepEqual(views[0].Submission, row) {
		t.Fatalf("corrupt view: %+v", views)
	}
	if err := os.Remove(r.settlementPath(row)); err != nil {
		t.Fatal(err)
	}
	views = r.SubmissionViews([]Submission{row})
	if len(views) != 1 || views[0].SettlementUnreadable || views[0].WorkshopLag || !reflect.DeepEqual(views[0].Submission, row) {
		t.Fatalf("missing settlement view: %+v", views)
	}
}
