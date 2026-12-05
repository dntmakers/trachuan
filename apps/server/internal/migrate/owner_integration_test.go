//go:build integration

package migrate_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/server/internal/migrate"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

func TestMigrate_RequiresDatabaseOwner(t *testing.T) {
	ctx := context.Background()
	dsn := testpg.NewDatabase(t)
	if err := migrate.Up(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(ctx) })
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	role := "test_migrate_" + strings.TrimPrefix(parsed.Path, "/test_")
	ident := pgx.Identifier{role}.Sanitize()
	if _, err = conn.Exec(ctx, "CREATE ROLE "+ident+" LOGIN PASSWORD 'synthetic-2099-password'"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, operationErr := conn.Exec(ctx, "DROP OWNED BY "+ident); operationErr != nil {
			t.Errorf("remove role grants: %v", operationErr)
		}
		if _, operationErr := conn.Exec(ctx, "DROP ROLE "+ident); operationErr != nil {
			t.Errorf("drop role: %v", operationErr)
		}
	})
	if _, err = conn.Exec(ctx, "GRANT USAGE, CREATE ON SCHEMA public TO "+ident+"; GRANT ALL ON ALL TABLES IN SCHEMA public TO "+ident+"; GRANT ALL ON ALL SEQUENCES IN SCHEMA public TO "+ident); err != nil {
		t.Fatal(err)
	}
	parsed.User = url.UserPassword(role, "synthetic-2099-password")
	if err = migrate.Up(ctx, parsed.String()); err == nil || !strings.Contains(err.Error(), "auth migration requires database owner") {
		t.Fatalf("non-owner migration error = %v, want owner refusal", err)
	}
}
