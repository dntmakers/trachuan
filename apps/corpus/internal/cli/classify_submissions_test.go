package cli

import (
	"bytes"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/classify"
)

func TestPrintSubmissionView(t *testing.T) {
	row := classify.Submission{ID: "abc", Country: "vn", Release: "20990101", State: "submitted", CreatedAt: time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC), ReserveMicroUSD: 10}
	base := "id=abc release=vn/20990101 state=submitted requests=0 created_at=2099-01-01T00:00:00Z window_end=2099-01-01T00:10:00Z reserved_micro_usd=10 reservation_is_estimate=true cost_micro_usd=0 settled=false"
	for _, tc := range []struct {
		name string
		view classify.SubmissionView
		want string
	}{
		{"unchanged", classify.SubmissionView{Submission: row}, base + "\n"},
		{"lag", classify.SubmissionView{Submission: row, WorkshopLag: true}, base + " workshop_lags_settlement=true\n"},
		{"unreadable", classify.SubmissionView{Submission: row, SettlementUnreadable: true}, base + " settlement_unreadable=true\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := printSubmissionView(&out, tc.view); err != nil || out.String() != tc.want {
				t.Fatalf("output %q, error %v, want %q", out.String(), err, tc.want)
			}
		})
	}
}
