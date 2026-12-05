//go:build integration

package store_test

import (
	"errors"
	"fmt"
	"testing"

	"danny.vn/trachuan/apps/server/internal/store"
)

func TestFrameworkEntitlementPortal_PagingAndStale(t *testing.T) {
	ctx, _, q := setup(t)
	var first int64
	for i := 0; i < 52; i++ {
		row, err := q.AllowPortalFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: fmt.Sprintf("user%02d@example.com", i), Scope: "alpha", By: "actor"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = row.ID
		}
	}
	rows, err := q.ListPortalFrameworkEntitlements(ctx, 0)
	if err != nil || len(rows) != 51 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	if err = q.RevokePortalFrameworkEntitlement(ctx, first, "actor"); err != nil {
		t.Fatal(err)
	}
	if _, err = q.AllowPortalFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: "user00@example.com", Scope: "alpha", By: "actor"}); err != nil {
		t.Fatal(err)
	}
	if err = q.RevokePortalFrameworkEntitlement(ctx, first, "actor"); !errors.Is(err, store.ErrFrameworkStale) {
		t.Fatalf("stale=%v", err)
	}
	rows, err = q.ListPortalFrameworkEntitlements(ctx, first)
	if err != nil || len(rows) != 51 || rows[0].Email != "user01@example.com" {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	if _, err = q.ListPortalFrameworkEntitlements(ctx, 9999999); !errors.Is(err, store.ErrFrameworkAnchorNotFound) {
		t.Fatalf("anchor=%v", err)
	}
	events, err := q.ListPortalFrameworkEvents(ctx, store.FrameworkEventFilter{})
	if err != nil || len(events) != 51 {
		t.Fatalf("events=%d err=%v", len(events), err)
	}
	next, err := q.ListPortalFrameworkEvents(ctx, store.FrameworkEventFilter{Before: events[50].ID})
	if err != nil || len(next) != 3 {
		t.Fatalf("next=%d err=%v", len(next), err)
	}
}
