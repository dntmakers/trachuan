//go:build integration

package store_test

import (
	"errors"
	"fmt"
	"testing"

	"danny.vn/trachuan/apps/server/internal/store"
)

func TestFrameworkEntitlementPortal_WildcardLifecycle(t *testing.T) {
	ctx, _, q := setup(t)
	row, err := q.AllowPortalFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "*", By: "allow-actor"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := q.ListPortalFrameworkEntitlements(ctx, 0)
	if err != nil || len(rows) != 1 || rows[0].ID != row.ID || rows[0].Scope != "*" {
		t.Fatalf("live rows=%v error=%v", rows, err)
	}
	if err = q.RevokePortalFrameworkEntitlement(ctx, row.ID, "revoke-actor"); err != nil {
		t.Fatal(err)
	}
	rows, err = q.ListPortalFrameworkEntitlements(ctx, 0)
	if err != nil || len(rows) != 0 {
		t.Fatalf("live rows=%v error=%v", rows, err)
	}
	events, err := q.ListPortalFrameworkEvents(ctx, store.FrameworkEventFilter{Scope: "*", Entry: row.ID})
	if err != nil || len(events) != 2 {
		t.Fatalf("events=%v error=%v", events, err)
	}
	if events[0].Action != "revoke" || events[0].Actor != "revoke-actor" || events[0].Reason == nil || *events[0].Reason != "operator" || events[1].Action != "allow" || events[1].Actor != "allow-actor" || events[1].Reason != nil {
		t.Fatalf("unexpected events=%v", events)
	}
}

func TestFrameworkEntitlementPortal_PagingSameEmailScopes(t *testing.T) {
	ctx, _, q := setup(t)
	for i := 0; i < 53; i++ {
		_, err := q.AllowPortalFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: fmt.Sprintf("scope-%02d", i), By: "actor"})
		if err != nil {
			t.Fatal(err)
		}
	}
	first, err := q.ListPortalFrameworkEntitlements(ctx, 0)
	if err != nil || len(first) != 51 {
		t.Fatalf("first page rows=%d error=%v", len(first), err)
	}
	anchor := first[49].ID
	if err = q.RevokePortalFrameworkEntitlement(ctx, anchor, "actor"); err != nil {
		t.Fatal(err)
	}
	second, err := q.ListPortalFrameworkEntitlements(ctx, anchor)
	if err != nil || len(second) != 3 {
		t.Fatalf("second page rows=%d error=%v", len(second), err)
	}
	seen := make(map[int64]bool)
	rows := append(first[:50:50], second...)
	for i, row := range rows {
		if row.Email != "owner@example.com" || row.Scope != fmt.Sprintf("scope-%02d", i) || seen[row.ID] {
			t.Fatalf("row %d=%+v repeated=%v", i, row, seen[row.ID])
		}
		seen[row.ID] = true
	}
}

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
