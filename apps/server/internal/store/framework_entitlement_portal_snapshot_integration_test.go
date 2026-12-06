//go:build integration

package store_test

import (
	"context"
	"testing"

	"danny.vn/trachuan/apps/server/internal/store"
	"github.com/jackc/pgx/v5"
)

type snapshotDB struct {
	*pgx.Conn
	between func()
}

func (db snapshotDB) BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error) {
	tx, err := db.Conn.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &snapshotTx{Tx: tx, between: db.between}, nil
}

type snapshotTx struct {
	pgx.Tx
	queries int
	between func()
}

func (tx *snapshotTx) beforeQuery() {
	tx.queries++
	if tx.queries == 2 {
		tx.between()
	}
}

func (tx *snapshotTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	tx.beforeQuery()
	return tx.Tx.Query(ctx, sql, args...)
}

func (tx *snapshotTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	tx.beforeQuery()
	return tx.Tx.QueryRow(ctx, sql, args...)
}

func TestFrameworkEntitlementPortal_Snapshots(t *testing.T) {
	for _, scenario := range []string{"list", "revoke"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, conn, _ := setup(t)
			writer, err := pgx.ConnectConfig(ctx, conn.Config().Copy())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = writer.Close(ctx) })
			writePortal := store.NewPortalEntitlements(writer)
			var target int64
			if scenario == "revoke" {
				row, allowErr := writePortal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "target", By: "actor"})
				if allowErr != nil {
					t.Fatal(allowErr)
				}
				target = row.ID
			}
			called := false
			portal := store.NewPortalEntitlements(snapshotDB{Conn: conn, between: func() {
				called = true
				if _, allowErr := writePortal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "other", By: "actor"}); allowErr != nil {
					t.Fatal(allowErr)
				}
			}})
			if scenario == "list" {
				page, listErr := portal.ListPage(ctx, 0)
				if listErr != nil || len(page.Rows) != 0 || page.LatestEvent != nil {
					t.Fatalf("page=%+v error=%v", page, listErr)
				}
			} else {
				result, revokeErr := portal.RevokeTarget(ctx, target, 0)
				if revokeErr != nil || result.Entry.ID != target || len(result.OtherScopes) != 0 {
					t.Fatalf("target=%+v error=%v", result, revokeErr)
				}
			}
			if !called {
				t.Fatal("write did not run between queries")
			}
		})
	}
}
