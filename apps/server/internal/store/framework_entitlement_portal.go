package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"danny.vn/trachuan/apps/server/internal/accountemail"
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

type PortalDB interface {
	DBTX
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

type PortalEntitlements struct {
	db PortalDB
}

func NewPortalEntitlements(db PortalDB) *PortalEntitlements {
	return &PortalEntitlements{db: db}
}

type PortalLatestEvent struct{ Action, Reason string }

type PortalListPage struct {
	Rows          []ReadPortalFrameworkEntitlementsRow
	Redirect      bool
	RedirectAfter int64
	LatestEvent   *PortalLatestEvent
}

type PortalRevokeTarget struct {
	Entry       GetPortalFrameworkLiveEntryRow
	OtherScopes []ReadPortalFrameworkOtherScopesRow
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

func (p *PortalEntitlements) Allow(ctx context.Context, a FrameworkAllowance) (InsertPortalFrameworkAllowanceRow, error) {
	return New(p.db).AllowPortalFrameworkEntitlement(ctx, a)
}

func (p *PortalEntitlements) Revoke(ctx context.Context, id int64, actor string) error {
	return New(p.db).RevokePortalFrameworkEntitlement(ctx, id, actor)
}

func (p *PortalEntitlements) ListPage(ctx context.Context, after int64) (PortalListPage, error) {
	tx, q, err := p.beginSnapshot(ctx)
	if err != nil {
		return PortalListPage{}, fmt.Errorf("begin portal list snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	page := PortalListPage{}
	params := ReadPortalFrameworkEntitlementsParams{FirstPage: after == 0}
	if after != 0 {
		anchor, queryErr := q.GetPortalFrameworkAnchor(ctx, after)
		if errors.Is(queryErr, pgx.ErrNoRows) {
			return PortalListPage{}, ErrFrameworkAnchorNotFound
		}
		if queryErr != nil {
			return PortalListPage{}, fmt.Errorf("resolve portal page anchor: %w", queryErr)
		}
		params.AnchorEmail, params.AnchorScope = anchor.Email, anchor.Scope
	}
	page.Rows, err = q.ReadPortalFrameworkEntitlements(ctx, params)
	if err != nil {
		return PortalListPage{}, fmt.Errorf("read portal list page: %w", err)
	}
	if len(page.Rows) == 0 && after != 0 {
		page.Redirect = true
		page.RedirectAfter, err = q.PortalLastFrameworkEntitlementPageAnchor(ctx)
		if errors.Is(err, pgx.ErrNoRows) {
			page.RedirectAfter, err = 0, nil
		}
		if err != nil {
			return PortalListPage{}, fmt.Errorf("resolve portal final page anchor: %w", err)
		}
	} else if len(page.Rows) == 0 {
		latest, queryErr := q.PortalLatestFrameworkEntitlementEvent(ctx)
		if !errors.Is(queryErr, pgx.ErrNoRows) {
			if queryErr != nil {
				return PortalListPage{}, fmt.Errorf("read latest portal event: %w", queryErr)
			}
			reason := ""
			if latest.Reason != nil {
				reason = *latest.Reason
			}
			page.LatestEvent = &PortalLatestEvent{Action: latest.Action, Reason: reason}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return PortalListPage{}, fmt.Errorf("commit portal list snapshot: %w", err)
	}
	return page, nil
}

func (p *PortalEntitlements) RevokeTarget(ctx context.Context, id, after int64) (PortalRevokeTarget, error) {
	tx, q, err := p.beginSnapshot(ctx)
	if err != nil {
		return PortalRevokeTarget{}, fmt.Errorf("begin portal revoke snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if after != 0 {
		if _, anchorErr := q.GetPortalFrameworkAnchor(ctx, after); errors.Is(anchorErr, pgx.ErrNoRows) {
			return PortalRevokeTarget{}, ErrFrameworkAnchorNotFound
		} else if anchorErr != nil {
			return PortalRevokeTarget{}, fmt.Errorf("validate portal revoke anchor: %w", anchorErr)
		}
	}
	entry, err := q.GetPortalFrameworkLiveEntry(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return PortalRevokeTarget{}, ErrFrameworkStale
	}
	if err != nil {
		return PortalRevokeTarget{}, fmt.Errorf("read portal revoke target: %w", err)
	}
	others, err := q.ReadPortalFrameworkOtherScopes(ctx, ReadPortalFrameworkOtherScopesParams{Email: entry.Email, EntryID: entry.ID})
	if err != nil {
		return PortalRevokeTarget{}, fmt.Errorf("read portal overlapping scopes: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return PortalRevokeTarget{}, fmt.Errorf("commit portal revoke snapshot: %w", err)
	}
	return PortalRevokeTarget{Entry: entry, OtherScopes: others}, nil
}

func (p *PortalEntitlements) Events(ctx context.Context, f FrameworkEventFilter) ([]ReadPortalFrameworkEventsRow, error) {
	return New(p.db).ListPortalFrameworkEvents(ctx, f)
}

func (p *PortalEntitlements) HasLiveWildcard(ctx context.Context, email string) (bool, error) {
	canonical, err := accountemail.Parse(email)
	if err != nil {
		return false, fmt.Errorf("validate portal wildcard email: %w", err)
	}
	has, err := New(p.db).HasLivePortalFrameworkScope(ctx, canonical)
	if err != nil {
		return false, fmt.Errorf("check live portal wildcard: %w", err)
	}
	return has, nil
}

func (p *PortalEntitlements) Ready(ctx context.Context) error {
	rows, err := New(p.db).PortalReady(ctx)
	if err != nil {
		return fmt.Errorf("check portal store readiness: %w", err)
	}
	if len(rows) != 0 {
		return errors.New("portal readiness projection returned rows")
	}
	return nil
}

func (p *PortalEntitlements) beginSnapshot(ctx context.Context) (pgx.Tx, *Queries, error) {
	tx, err := p.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, nil, err
	}
	return tx, New(tx), nil
}
