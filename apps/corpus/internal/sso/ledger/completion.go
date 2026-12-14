package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func validOutcome(outcome Outcome) bool {
	switch outcome {
	case OutcomeSuccess, OutcomeFailure, OutcomeRefused, OutcomeInterrupted, OutcomeDenied:
		return true
	default:
		return false
	}
}

func (l *Ledger) Finish(ctx context.Context, id string, c Completion) error {
	if !validID(id) || !validOutcome(c.Outcome) || c.Elapsed < 0 || c.WireBytes < 0 || c.ExpandedBytes < 0 || (c.Status != nil && (!c.Sent || *c.Status < 100 || *c.Status > 599)) {
		return fmt.Errorf("invalid completion")
	}
	err := pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		var scope string
		if err := tx.QueryRow(ctx, `SELECT scope FROM sso_attempt WHERE id=$1`, id).Scan(&scope); err != nil {
			return err
		}
		var ignored string
		if err := tx.QueryRow(ctx, `SELECT scope FROM sso_budget WHERE scope=$1 FOR UPDATE`, scope).Scan(&ignored); err != nil {
			return err
		}
		var maxBytes int64
		var finished bool
		var same *bool
		if err := tx.QueryRow(ctx, `SELECT max_bytes, outcome IS NOT NULL, sent=$2 AND status IS NOT DISTINCT FROM $3 AND outcome=$4 AND elapsed_ns=$5 AND wire_bytes=$6 AND expanded_bytes=$7 AND paused=$8 AND overrun=$9 FROM sso_attempt WHERE id=$1 FOR UPDATE`, id, c.Sent, c.Status, c.Outcome, c.Elapsed.Nanoseconds(), c.WireBytes, c.ExpandedBytes, c.Paused, c.Overrun).Scan(&maxBytes, &finished, &same); err != nil {
			return err
		}
		if finished {
			if same != nil && *same {
				return nil
			}
			return ErrConflict
		}
		if c.Overrun && (!c.Paused || (c.Outcome != OutcomeFailure && c.Outcome != OutcomeDenied)) {
			return ErrBudget
		}
		refund := int64(0)
		if !c.Overrun {
			if c.WireBytes > maxBytes || c.ExpandedBytes > maxBytes-c.WireBytes {
				return ErrBudget
			}
			refund = maxBytes - c.WireBytes - c.ExpandedBytes
		}
		_, err := tx.Exec(ctx, `UPDATE sso_attempt SET sent=$2,status=$3,outcome=$4,elapsed_ns=$5,wire_bytes=$6,expanded_bytes=$7,paused=$8,overrun=$9 WHERE id=$1`, id, c.Sent, c.Status, c.Outcome, c.Elapsed.Nanoseconds(), c.WireBytes, c.ExpandedBytes, c.Paused, c.Overrun)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE sso_budget SET charged_bytes=charged_bytes-$2, sends=sends+$3, wire_bytes=wire_bytes+$4::bigint, expanded_bytes=expanded_bytes+$5::bigint, pauses=pauses+$6, overrun=overrun OR $7 WHERE scope=$1`, scope, refund, boolCount(c.Sent), c.WireBytes, c.ExpandedBytes, boolCount(c.Paused), c.Overrun)
		return err
	})
	if err != nil {
		return fmt.Errorf("finish attempt: %w", err)
	}
	return nil
}

func boolCount(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func (l *Ledger) Summary(ctx context.Context, scope string) (Summary, error) {
	var s Summary
	if !validScope(scope) {
		return s, fmt.Errorf("invalid scope")
	}
	var wire, expanded string
	err := l.pool.QueryRow(ctx, `SELECT b.attempts,b.charged_bytes,u.incomplete,u.uncertain_bytes,
		b.sends,b.wire_bytes::text,b.expanded_bytes::text,b.pauses,b.overrun FROM sso_budget b
		CROSS JOIN LATERAL (SELECT count(*) AS incomplete,COALESCE(sum(a.max_bytes),0) AS uncertain_bytes
		FROM sso_attempt a WHERE a.scope=b.scope AND a.outcome IS NULL) u WHERE b.scope=$1`, scope).
		Scan(&s.Attempts, &s.ChargedBytes, &s.Incomplete, &s.UncertainBytes, &s.Sends, &wire, &expanded, &s.Pauses, &s.Overrun)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("summarize attempts: %w", err)
	}
	if _, ok := s.WireBytes.SetString(wire, 10); !ok {
		return s, fmt.Errorf("invalid wire byte total")
	}
	if _, ok := s.ExpandedBytes.SetString(expanded, 10); !ok {
		return s, fmt.Errorf("invalid expanded byte total")
	}
	return s, nil
}
