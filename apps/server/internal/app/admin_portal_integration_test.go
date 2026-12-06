//go:build integration

package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/adminportal"
	"danny.vn/trachuan/apps/server/internal/migrate"
	"danny.vn/trachuan/apps/server/internal/store"
	"danny.vn/trachuan/internal/testpg"
	"danny.vn/trachuan/internal/testwait"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func restrictedPortalRole(t *testing.T, database string) (string, string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := conn.Close(ctx); closeErr != nil {
			t.Error(closeErr)
		}
	})
	var random [16]byte
	if _, randomErr := rand.Read(random[:]); randomErr != nil {
		t.Fatal(randomErr)
	}
	suffix := hex.EncodeToString(random[:])
	role := "portal_test_" + suffix
	ident := pgx.Identifier{role}.Sanitize()
	password := "test_" + suffix
	if _, seedErr := store.New(conn).AllowFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: "owner@example.com", Scope: "fixture-scope", By: "fixture"}); seedErr != nil {
		t.Fatal(seedErr)
	}
	if _, createErr := conn.Exec(ctx, fmt.Sprintf("CREATE ROLE %s LOGIN PASSWORD '%s'", ident, password)); createErr != nil {
		t.Fatal(createErr)
	}
	t.Cleanup(func() {
		for _, sql := range []string{"DROP OWNED BY " + ident, "DROP ROLE " + ident} {
			if _, cleanupErr := conn.Exec(ctx, sql); cleanupErr != nil {
				t.Error(cleanupErr)
			}
		}
	})
	roleSQL, err := os.ReadFile("../store/testdata/admin_portal_role.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ReplaceAll(string(roleSQL), "CREATE ROLE __ADMIN_PORTAL_ROLE__ NOLOGIN;", "")
	sql = strings.ReplaceAll(sql, "__ADMIN_PORTAL_ROLE__", ident)
	if _, grantErr := conn.Exec(ctx, sql); grantErr != nil {
		t.Fatal(grantErr)
	}
	u, err := url.Parse(database)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, password)
	return u.String(), role
}

type adminIntegrationKeys struct{ key *rsa.PublicKey }

func (k adminIntegrationKeys) Key(string) (*rsa.PublicKey, error) { return k.key, nil }
func (k adminIntegrationKeys) Usable() bool                       { return true }

func TestAdminPool_RejectsConnectedRoleMismatch(t *testing.T) {
	ctx, cancel := context.WithCancel(testwait.Context(t, context.Background()))
	defer cancel()
	database := testpg.NewDatabase(t)
	conn, err := pgx.Connect(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	cfg, err := adminPoolConfig("postgres://auth_admin_portal:secret@localhost/auth")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AfterConnect == nil {
		t.Fatal("missing connected role validation")
	}
	verify := cfg.AfterConnect
	cfg.ConnConfig = conn.Config().Copy()
	checked := make(chan error, 1)
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		verifyErr := verify(ctx, conn)
		checked <- verifyErr
		cancel()
		return verifyErr
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	acquired, acquireErr := pool.Acquire(ctx)
	if acquireErr == nil {
		acquired.Release()
		t.Fatal("accepted wrong connected role")
	}
	select {
	case checkErr := <-checked:
		if checkErr == nil {
			t.Fatal("role verification accepted wrong user")
		}
	case <-testwait.Context(t, context.Background()).Done():
		t.Fatal("role verification did not run")
	}
}

func TestPortal_Wiring(t *testing.T) {
	ctx := context.Background()
	database := testpg.NewDatabase(t)
	if err := migrate.Up(ctx, database); err != nil {
		t.Fatal(err)
	}
	roleURL, roleName := restrictedPortalRole(t, database)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfg := adminConfig{enabled: true, database: roleURL, portal: adminportal.Config{Host: "admin.example.com", Socket: filepath.Join(dir, "admin.sock"), HoldsDir: t.TempDir(), TeamDomain: "example.cloudflareaccess.com", Audience: "aud", OwnerEmail: "owner@example.com"}}
	if _, configErr := adminPoolConfigForRole(roleURL, roleName); configErr != nil {
		t.Fatalf("pool config: %v", configErr)
	}
	probe, err := adminportal.Listen(cfg.portal.Socket)
	if err != nil {
		t.Fatalf("socket probe: %v", err)
	}
	if closeErr := probe.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	runtime := startAdminPortalWithPool(ctx, cfg, nil, filepath.Join(dir, "health.json"), nil, func(context.Context, string) (adminportal.KeyProvider, error) {
		return adminIntegrationKeys{&key.PublicKey}, nil
	}, logger, func(raw string) (*pgxpool.Config, error) { return adminPoolConfigForRole(raw, roleName) })
	defer func() {
		if shutdownErr := runtime.shutdown(context.Background()); shutdownErr != nil {
			t.Error(shutdownErr)
		}
	}()
	if runtime.server == nil {
		t.Fatal("portal did not start")
	}
	var connectedRole string
	if queryErr := runtime.pool.QueryRow(ctx, "SELECT current_user").Scan(&connectedRole); queryErr != nil || connectedRole != roleName {
		t.Fatalf("unexpected database role %q: %v", connectedRole, queryErr)
	}
	_, deniedErr := runtime.pool.Exec(ctx, "UPDATE framework_entitlement SET note = 'forbidden'")
	var pgErr *pgconn.PgError
	if !errors.As(deniedErr, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("expected permission denial: %v", deniedErr)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	token, err := jwt.Signed(signer).Claims(map[string]any{"iss": "https://example.cloudflareaccess.com", "aud": []string{"aud"}, "sub": "subject", "email": "owner@example.com", "type": "app", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", cfg.portal.Socket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://admin.example.com/allowlist", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = cfg.portal.Host
	req.Header.Set("Cf-Access-Jwt-Assertion", token)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "fixture-scope") {
		t.Fatalf("status=%d body=%s", resp.StatusCode, body)
	}
	if shutdownErr := runtime.shutdown(ctx); shutdownErr != nil {
		t.Fatal(shutdownErr)
	}
	if !strings.Contains(logs.String(), `"name":"trachuan_admin_requests_total"`) {
		t.Fatal("request metric was not logged")
	}
}
