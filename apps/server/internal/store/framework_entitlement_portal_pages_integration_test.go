//go:build integration

package store_test

import (
	"fmt"
	"testing"

	"danny.vn/trachuan/apps/server/internal/store"
)

func TestFrameworkEntitlementPortal_ListPageFallback(t *testing.T) {
	ctx, conn, _ := setup(t)
	portal := store.NewPortalEntitlements(conn)
	first, err := portal.ListPage(ctx, 0)
	if err != nil || len(first.Rows) != 0 || first.Redirect || first.LatestEvent != nil {
		t.Fatalf("empty first page=%+v error=%v", first, err)
	}
	entries := make([]store.InsertPortalFrameworkAllowanceRow, 60)
	for i := range entries {
		entries[i], err = portal.Allow(ctx, store.FrameworkAllowance{Email: fmt.Sprintf("user%02d@example.com", i), Scope: "alpha", By: "actor"})
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err = portal.ListPage(ctx, 0)
	if err != nil || len(first.Rows) != 51 || first.Redirect {
		t.Fatalf("first page rows=%d redirect=%t error=%v", len(first.Rows), first.Redirect, err)
	}
	for i := 56; i < len(entries); i++ {
		if revokeErr := portal.Revoke(ctx, entries[i].ID, "actor"); revokeErr != nil {
			t.Fatal(revokeErr)
		}
	}
	later, err := portal.ListPage(ctx, entries[59].ID)
	if err != nil || len(later.Rows) != 0 || !later.Redirect || later.RedirectAfter == 0 {
		t.Fatalf("empty later page=%+v error=%v", later, err)
	}
	lastPage, err := portal.ListPage(ctx, later.RedirectAfter)
	if err != nil || len(lastPage.Rows) != 50 || lastPage.Redirect {
		t.Fatalf("resolved last page rows=%d redirect=%t error=%v", len(lastPage.Rows), lastPage.Redirect, err)
	}
	for i := 6; i < 56; i++ {
		if revokeErr := portal.Revoke(ctx, entries[i].ID, "actor"); revokeErr != nil {
			t.Fatal(revokeErr)
		}
	}
	empty, err := portal.ListPage(ctx, entries[59].ID)
	if err != nil || !empty.Redirect || empty.RedirectAfter != 0 {
		t.Fatalf("empty final page=%+v error=%v", empty, err)
	}
}

func TestFrameworkEntitlementPortal_RevokeTargetLimitsOverlap(t *testing.T) {
	ctx, conn, _ := setup(t)
	portal := store.NewPortalEntitlements(conn)
	target, err := portal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "target", By: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 52; i++ {
		if _, allowErr := portal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: fmt.Sprintf("other-%02d", i), By: "actor"}); allowErr != nil {
			t.Fatal(allowErr)
		}
	}
	revokeTarget, err := portal.RevokeTarget(ctx, target.ID, 0)
	if err != nil || len(revokeTarget.OtherScopes) != 51 {
		t.Fatalf("other scopes=%d error=%v", len(revokeTarget.OtherScopes), err)
	}
}

func TestFrameworkEntitlementPortal_EmptyListLatestEvent(t *testing.T) {
	ctx, conn, _ := setup(t)
	portal := store.NewPortalEntitlements(conn)
	row, err := portal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "alpha", By: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	if revokeErr := portal.Revoke(ctx, row.ID, "actor"); revokeErr != nil {
		t.Fatal(revokeErr)
	}
	page, err := portal.ListPage(ctx, 0)
	if err != nil || len(page.Rows) != 0 || page.LatestEvent == nil || page.LatestEvent.Action != "revoke" || page.LatestEvent.Reason != "operator" {
		t.Fatalf("empty page=%+v error=%v", page, err)
	}
}

func TestFrameworkEntitlementPortal_RevokeTargetAndWildcard(t *testing.T) {
	ctx, conn, _ := setup(t)
	portal := store.NewPortalEntitlements(conn)
	wildcard, err := portal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "*", By: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	scope, err := portal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "alpha", By: "actor"})
	if err != nil {
		t.Fatal(err)
	}
	hasWildcard, err := portal.HasLiveWildcard(ctx, "owner@example.com")
	if err != nil || !hasWildcard {
		t.Fatalf("wildcard=%t error=%v", hasWildcard, err)
	}
	target, err := portal.RevokeTarget(ctx, scope.ID, wildcard.ID)
	if err != nil || target.Entry.ID != scope.ID || len(target.OtherScopes) != 1 || target.OtherScopes[0].ID != wildcard.ID {
		t.Fatalf("target=%+v error=%v", target, err)
	}
	if _, targetErr := portal.RevokeTarget(ctx, scope.ID, 999999); targetErr != store.ErrFrameworkAnchorNotFound {
		t.Fatalf("unknown anchor error=%v", targetErr)
	}
	if revokeErr := portal.Revoke(ctx, wildcard.ID, "actor"); revokeErr != nil {
		t.Fatal(revokeErr)
	}
	hasWildcard, err = portal.HasLiveWildcard(ctx, "owner@example.com")
	if err != nil || hasWildcard {
		t.Fatalf("revoked wildcard=%t error=%v", hasWildcard, err)
	}
}
