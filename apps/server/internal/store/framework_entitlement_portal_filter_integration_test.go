//go:build integration

package store_test

import (
	"testing"

	"danny.vn/trachuan/apps/server/internal/store"
)

func TestFrameworkEntitlementPortal_FiltersAndOtherScopes(t *testing.T) {
	ctx, _, q := setup(t)
	p := store.FrameworkAllowance{Email: "owner@example.com", Scope: "alpha", By: "actor"}
	first, err := q.AllowPortalFrameworkEntitlement(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	p.Scope = "beta"
	second, err := q.AllowPortalFrameworkEntitlement(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.RevokePortalFrameworkEntitlement(ctx, first.ID, "actor"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		filter store.FrameworkEventFilter
		count  int
	}{
		{store.FrameworkEventFilter{Action: "allow"}, 2},
		{store.FrameworkEventFilter{Action: "revoke", Reason: "operator", Scope: "alpha", Entry: first.ID}, 1},
		{store.FrameworkEventFilter{Reason: "restore"}, 0},
		{store.FrameworkEventFilter{Entry: second.ID, Scope: "alpha"}, 0},
	} {
		rows, e := q.ListPortalFrameworkEvents(ctx, tc.filter)
		if e != nil || len(rows) != tc.count {
			t.Fatalf("filter=%+v count=%d err=%v", tc.filter, len(rows), e)
		}
	}
	p.Scope = "gamma"
	third, err := q.AllowPortalFrameworkEntitlement(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	others, err := q.ReadPortalFrameworkOtherScopes(ctx, store.ReadPortalFrameworkOtherScopesParams{Email: p.Email, EntryID: second.ID})
	if err != nil || len(others) != 1 || others[0].ID != third.ID {
		t.Fatalf("other scopes=%v err=%v", others, err)
	}
	live, err := q.GetPortalFrameworkLiveEntry(ctx, second.ID)
	if err != nil || live.ID != second.ID {
		t.Fatalf("live=%v err=%v", live, err)
	}
	if _, err = q.GetPortalFrameworkLiveEntry(ctx, first.ID); err == nil {
		t.Fatal("revoked entry returned")
	}
}
