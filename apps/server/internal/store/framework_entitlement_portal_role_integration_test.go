//go:build integration

package store_test

import (
	"context"
	"embed"
	"errors"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/server/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

//go:embed testdata/admin_portal_role.sql
var adminPortalRoleSQL embed.FS

func TestFrameworkEntitlementPortal_PortalRoleGrants(t *testing.T) {
	ctx, conn, q := setup(t)
	var database string
	if err := conn.QueryRow(ctx, "SELECT current_database()").Scan(&database); err != nil {
		t.Fatal(err)
	}
	roleIdent := pgx.Identifier{"test_admin_portal_" + strings.TrimPrefix(database, "test_")}.Sanitize()
	seed, err := q.AllowFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "alpha", By: "owner", Note: "synthetic note"})
	if err != nil {
		t.Fatal(err)
	}
	roleSQL, err := adminPortalRoleSQL.ReadFile("testdata/admin_portal_role.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, strings.ReplaceAll(string(roleSQL), "__ADMIN_PORTAL_ROLE__", roleIdent)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		for _, statement := range []string{"RESET ROLE", "DROP OWNED BY " + roleIdent, "DROP ROLE " + roleIdent} {
			if _, cleanupErr := conn.Exec(cleanupCtx, statement); cleanupErr != nil {
				t.Errorf("cleanup portal role: %v", cleanupErr)
			}
		}
	})
	if _, roleErr := conn.Exec(ctx, "SET ROLE "+roleIdent); roleErr != nil {
		t.Fatal(roleErr)
	}
	portal := store.NewPortalEntitlements(conn)
	if readyErr := portal.Ready(ctx); readyErr != nil {
		t.Fatal(readyErr)
	}
	page, err := portal.ListPage(ctx, 0)
	if err != nil || len(page.Rows) != 1 || page.Rows[0].ID != seed.ID {
		t.Fatalf("page=%+v error=%v", page, err)
	}
	target, err := portal.RevokeTarget(ctx, seed.ID, 0)
	if err != nil || target.Entry.ID != seed.ID || len(target.OtherScopes) != 0 {
		t.Fatalf("target=%+v error=%v", target, err)
	}
	events, err := portal.Events(ctx, store.FrameworkEventFilter{Entry: seed.ID})
	if err != nil || len(events) != 1 || events[0].Action != "allow" {
		t.Fatalf("events=%+v error=%v", events, err)
	}
	hasWildcard, err := portal.HasLiveWildcard(ctx, "owner@example.com")
	if err != nil || hasWildcard {
		t.Fatalf("wildcard=%t error=%v", hasWildcard, err)
	}
	wildcard, err := portal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "*", By: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	hasWildcard, err = portal.HasLiveWildcard(ctx, "owner@example.com")
	if err != nil || !hasWildcard {
		t.Fatalf("wildcard=%t error=%v", hasWildcard, err)
	}
	if revokeErr := portal.Revoke(ctx, wildcard.ID, "portal"); revokeErr != nil {
		t.Fatal(revokeErr)
	}
	row, err := portal.Allow(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "beta", By: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	if err := portal.Revoke(ctx, row.ID, "portal"); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"SELECT note FROM framework_entitlement",
		"UPDATE framework_entitlement SET note = 'changed'",
		"SELECT * FROM account",
		"UPDATE framework_entitlement_event SET action = 'allow'",
		"CREATE TABLE portal_forbidden (id bigint)",
		"SELECT nextval('account_id_seq')",
		"SELECT nextval('framework_entitlement_id_seq')",
		"SELECT nextval('framework_entitlement_event_id_seq')",
	} {
		if err := portalRoleStatementDenied(ctx, conn, statement); err != nil {
			t.Errorf("statement %q: %v", statement, err)
		}
	}
}

func portalRoleStatementDenied(ctx context.Context, conn *pgx.Conn, statement string) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, statement)
	if err == nil {
		return errors.New("statement succeeded")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		return err
	}
	return nil
}
