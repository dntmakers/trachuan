//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"

	"danny.vn/trachuan/apps/server/internal/store"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
)

func TestFrameworkEntitlementPortal_ConcurrentMutations(t *testing.T) {
	ctx, conn, q := setup(t)
	ctx, cancel := context.WithCancel(testwait.Context(t, ctx))
	defer cancel()
	peer, err := pgx.ConnectConfig(ctx, conn.Config().Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = peer.Close(context.Background()) }()
	p := store.FrameworkAllowance{Email: "owner@example.com", Scope: "alpha", By: "actor"}
	var id int64
	for _, action := range []string{"allow", "revoke"} {
		start := make(chan struct{})
		results := make(chan error, 2)
		ids := make(chan int64, 2)
		for _, queries := range []*store.Queries{q, store.New(peer)} {
			go func() {
				<-start
				if action == "allow" {
					row, e := queries.AllowPortalFrameworkEntitlement(ctx, p)
					ids <- row.ID
					results <- e
				} else {
					results <- queries.RevokePortalFrameworkEntitlement(ctx, id, "actor")
				}
			}()
		}
		close(start)
		success, conflict := 0, 0
		for range 2 {
			e := <-results
			if e == nil {
				success++
			} else if action == "allow" && errors.Is(e, store.ErrFrameworkAlreadyAllowed) || action == "revoke" && errors.Is(e, store.ErrFrameworkStale) {
				conflict++
			} else {
				t.Fatal(e)
			}
		}
		if action == "allow" {
			for range 2 {
				if v := <-ids; v != 0 {
					id = v
				}
			}
		}
		if success != 1 || conflict != 1 {
			t.Fatalf("%s: success=%d conflict=%d", action, success, conflict)
		}
		var n int
		if err = conn.QueryRow(ctx, `SELECT count(*) FROM framework_entitlement_event WHERE action=$1`, action).Scan(&n); err != nil || n != 1 {
			t.Fatalf("events=%d error=%v", n, err)
		}
	}
}

func TestFrameworkEntitlementPortal_EventFailureRollsBack(t *testing.T) {
	ctx, conn, q := setup(t)
	p := store.FrameworkAllowance{Email: "owner@example.com", Scope: "alpha", By: "actor"}
	row, err := q.AllowPortalFrameworkEntitlement(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.Exec(ctx, `CREATE FUNCTION reject_portal_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic failure'; END; $$; CREATE TRIGGER reject_portal_event BEFORE INSERT ON framework_entitlement_event FOR EACH ROW EXECUTE FUNCTION reject_portal_event()`)
	if err != nil {
		t.Fatal(err)
	}
	p.Scope = "beta"
	if _, err = q.AllowPortalFrameworkEntitlement(ctx, p); err == nil {
		t.Fatal("allow succeeded")
	}
	if err = q.RevokePortalFrameworkEntitlement(ctx, row.ID, "actor"); err == nil {
		t.Fatal("revoke succeeded")
	}
	var live, events int
	if err = conn.QueryRow(ctx, `SELECT (SELECT count(*) FROM framework_entitlement WHERE revoked_at IS NULL), (SELECT count(*) FROM framework_entitlement_event)`).Scan(&live, &events); err != nil || live != 1 || events != 1 {
		t.Fatalf("live=%d events=%d err=%v", live, events, err)
	}
}
