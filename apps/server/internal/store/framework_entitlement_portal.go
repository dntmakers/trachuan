package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	ErrFrameworkStale          frameworkFailure = "framework entitlement stale"
	ErrFrameworkAnchorNotFound frameworkFailure = "framework entitlement anchor not found"
)

type FrameworkEventFilter struct {
	Before, Entry         int64
	Action, Reason, Scope string
}

func (q *Queries) AllowPortalFrameworkEntitlement(ctx context.Context, p FrameworkAllowance) (InsertPortalFrameworkAllowanceRow, error) {
	email, err := frameworkEmail(p.Email, p.Scope, p.By)
	if err != nil {
		return InsertPortalFrameworkAllowanceRow{}, err
	}
	row, err := q.InsertPortalFrameworkAllowance(ctx, InsertPortalFrameworkAllowanceParams{Email: email, Scope: p.Scope, GrantedBy: p.By})
	if err != nil {
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "framework_entitlement_live_idx" {
			return InsertPortalFrameworkAllowanceRow{}, ErrFrameworkAlreadyAllowed
		}
		return InsertPortalFrameworkAllowanceRow{}, fmt.Errorf("allow portal framework entitlement: %w", err)
	}
	return row, nil
}

func (q *Queries) RevokePortalFrameworkEntitlement(ctx context.Context, id int64, actor string) error {
	if id <= 0 || strings.TrimSpace(actor) == "" {
		return errors.New("invalid portal revocation")
	}
	_, err := q.ApplyPortalFrameworkRevocation(ctx, ApplyPortalFrameworkRevocationParams{ID: id, Actor: &actor})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrFrameworkStale
	}
	if err != nil {
		return fmt.Errorf("revoke portal framework entitlement: %w", err)
	}
	return nil
}

func (q *Queries) ListPortalFrameworkEntitlements(ctx context.Context, after int64) ([]ReadPortalFrameworkEntitlementsRow, error) {
	p := ReadPortalFrameworkEntitlementsParams{FirstPage: after == 0}
	if after != 0 {
		anchor, err := q.GetPortalFrameworkAnchor(ctx, after)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrFrameworkAnchorNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("get framework anchor: %w", err)
		}
		p.AnchorEmail, p.AnchorScope = anchor.Email, anchor.Scope
	}
	rows, err := q.ReadPortalFrameworkEntitlements(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("list portal framework entitlements: %w", err)
	}
	return rows, nil
}

func (q *Queries) ListPortalFrameworkEvents(ctx context.Context, f FrameworkEventFilter) ([]ReadPortalFrameworkEventsRow, error) {
	rows, err := q.ReadPortalFrameworkEvents(ctx, ReadPortalFrameworkEventsParams{BeforeID: f.Before, FilterEntry: f.Entry, FilterAction: f.Action, FilterReason: f.Reason, FilterScope: f.Scope})
	if err != nil {
		return nil, fmt.Errorf("list portal framework events: %w", err)
	}
	return rows, nil
}
