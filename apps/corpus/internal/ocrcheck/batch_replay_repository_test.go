package ocrcheck

import "testing"

func TestSubmissionCatalog_RequiresOneConsistentBatchSubmission(t *testing.T) {
	const submission = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	member := func(id, entry int64, checker, mode, batch string) Attempt {
		return Attempt{ID: id, EntryID: entry, Checker: checker, Mode: mode, SubmissionID: submission, BatchID: batch, State: "submitted"}
	}
	for _, tc := range []struct {
		name    string
		members []Attempt
		valid   bool
	}{
		{"consistent", []Attempt{member(1, 10, "a", "batch", "batch_x"), member(2, 11, "a", "batch", "")}, true},
		{"empty", nil, false},
		{"mixed checker", []Attempt{member(1, 10, "a", "batch", ""), member(2, 11, "b", "batch", "")}, false},
		{"direct member", []Attempt{member(1, 10, "a", "direct", "")}, false},
		{"duplicate entry", []Attempt{member(1, 10, "a", "batch", ""), member(2, 10, "a", "batch", "")}, false},
		{"conflicting batch", []Attempt{member(1, 10, "a", "batch", "batch_x"), member(2, 11, "a", "batch", "batch_y")}, false},
		{"unordered", []Attempt{member(2, 10, "a", "batch", ""), member(1, 11, "a", "batch", "")}, false},
		{"other submission", []Attempt{{ID: 1, EntryID: 10, Checker: "a", Mode: "batch", SubmissionID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := newSubmissionCatalog(submission, tc.members)
			if (err == nil) != tc.valid {
				t.Fatalf("catalog %+v error %v", c, err)
			}
			if !tc.valid {
				return
			}
			if c.BatchID != "batch_x" || c.CustomIDs[0] != submission+"-10" || c.CustomIDs[1] != submission+"-11" {
				t.Fatalf("catalog %+v", c)
			}
			if c.matches(BatchReplay{SubmissionID: submission, AttemptIDs: []int64{1, 2}}) != nil {
				t.Fatal("exact membership rejected")
			}
			for _, ids := range [][]int64{{1}, {1, 2, 3}, {2, 1}} {
				if c.matches(BatchReplay{SubmissionID: submission, AttemptIDs: ids}) == nil {
					t.Fatalf("membership %v accepted", ids)
				}
			}
		})
	}
}
