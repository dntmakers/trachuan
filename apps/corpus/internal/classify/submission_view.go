package classify

import (
	"errors"
	"os"
)

type SubmissionView struct {
	Submission           Submission
	WorkshopLag          bool
	SettlementUnreadable bool
}

func (r *Runner) SubmissionViews(rows []Submission) []SubmissionView {
	views := make([]SubmissionView, len(rows))
	for i, row := range rows {
		views[i].Submission = row
	}
	_, err := r.verifyStore(nil, func(store retainedStore) error {
		for i, row := range rows {
			if !validID(row.ID) {
				views[i].SettlementUnreadable = true
				continue
			}
			record, found := store.settlements[row.ID]
			if !found {
				continue
			}
			normalized := row
			normalized.State, normalized.CostMicroUSD, normalized.Settled = record.State, record.Cost, true
			if err := r.verifyLedgerRows([]Submission{normalized}, &store); err != nil {
				views[i].SettlementUnreadable = true
				continue
			}
			views[i].WorkshopLag = row.State != record.State || row.CostMicroUSD != record.Cost || !row.Settled
			views[i].Submission = normalized
		}
		return nil
	})
	if err != nil {
		for i, row := range rows {
			if !validID(row.ID) {
				views[i].SettlementUnreadable = true
				continue
			}
			_, statErr := os.Lstat(r.settlementPath(row))
			views[i].SettlementUnreadable = !errors.Is(statErr, os.ErrNotExist)
		}
	}
	return views
}
