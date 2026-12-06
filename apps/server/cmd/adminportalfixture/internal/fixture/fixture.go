package fixture

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"danny.vn/trachuan/apps/server/internal/accountemail"
	"danny.vn/trachuan/apps/server/internal/adminportal"
	"danny.vn/trachuan/apps/server/internal/app"
	"danny.vn/trachuan/apps/server/internal/migrate"
	"danny.vn/trachuan/apps/server/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	Listen, Control, StateDir, DatabaseURL string
	logger                                 *slog.Logger
}

type pagesGate struct {
	mu      sync.RWMutex
	handler http.Handler
	db      *database
	clock   *fixtureClock
}

func (p *pagesGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	p.handler.ServeHTTP(w, r)
}

func (p *pagesGate) reset(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pages, err := adminportal.NewPages(p.db.portal, "owner@example.com", false, p.clock.now, nil)
	if err != nil {
		return err
	}
	if err = p.db.reset(ctx); err != nil {
		return err
	}
	p.clock.reset()
	p.handler = pages
	return nil
}

func (p *pagesGate) restore(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.db.restore(ctx)
}

func validateListen(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || (host != "127.0.0.1" && host != "::1") {
		return errors.New("address must use loopback IP")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 0 || number > 65535 || strconv.Itoa(number) != port {
		return errors.New("invalid listen port")
	}
	return nil
}
func readyLine(w io.Writer, browser, control string) error {
	return json.NewEncoder(w).Encode(struct {
		URL     string `json:"url"`
		Control string `json:"control"`
	}{"http://" + browser, "http://" + control})
}
func Run(ctx context.Context, cfg Config, output io.Writer) (result error) {
	if validateListen(cfg.Listen) != nil || validateListen(cfg.Control) != nil {
		return errors.New("invalid listen address")
	}
	info, err := os.Lstat(cfg.StateDir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New("invalid private state directory")
	}
	state, err := os.MkdirTemp(cfg.StateDir, "admin-")
	if err != nil {
		return fmt.Errorf("create fixture state: %w", err)
	}
	defer func() { result = errors.Join(result, os.RemoveAll(state)) }()
	holds := filepath.Join(state, "holds")
	if mkdirErr := os.Mkdir(holds, 0700); mkdirErr != nil {
		return fmt.Errorf("create holds: %w", mkdirErr)
	}
	db, err := createDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, db.close()) }()
	clock := newFixtureClock()
	k, err := newKeys()
	if err != nil {
		return fmt.Errorf("create fixture keys: %w", err)
	}
	k.now = clock.now
	pages, err := adminportal.NewPages(db.portal, "owner@example.com", false, clock.now, nil)
	if err != nil {
		return fmt.Errorf("create fixture pages: %w", err)
	}
	gate := &pagesGate{handler: pages, db: db, clock: clock}
	socket := filepath.Join(state, "admin.sock")
	logger := cfg.logger
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(os.Stderr, nil))
	}
	portal, err := adminportal.New(adminportal.Config{Host: "admin.example.com", TeamDomain: "fixture.cloudflareaccess.com", Audience: "fixture", OwnerEmail: "owner@example.com", HoldsDir: holds, Socket: socket}, adminportal.Dependencies{Pages: gate, Stylesheet: adminportal.Stylesheet(), Keys: k, Ready: db.portal.Ready, Clock: clock.now, Metrics: app.NewAdminObserver(logger)})
	if err != nil {
		return fmt.Errorf("create fixture portal: %w", err)
	}
	if err = db.portal.Ready(ctx); err != nil {
		return fmt.Errorf("fixture readiness: %w", err)
	}
	unixListener, err := adminportal.Listen(socket)
	if err != nil {
		return fmt.Errorf("listen fixture socket: %w", err)
	}
	defer func() { _ = unixListener.Close() }()
	browser, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen bridge: %w", err)
	}
	defer func() { _ = browser.Close() }()
	control, err := net.Listen("tcp", cfg.Control)
	if err != nil {
		return fmt.Errorf("listen control: %w", err)
	}
	defer func() { _ = control.Close() }()
	ctl := newControls(k, db)
	ctl.holds = holds
	ctl.reset = gate.reset
	ctl.restore = gate.restore
	ctl.clock = clock
	servers := []*http.Server{portal.Server(), {Handler: bridge(socket, "http://"+browser.Addr().String(), k), ReadHeaderTimeout: 5 * time.Second}, {Handler: ctl, ReadHeaderTimeout: 5 * time.Second}}
	listeners := []net.Listener{unixListener, browser, control}
	failures := make(chan error, len(servers))
	for i, server := range servers {
		go func(s *http.Server, l net.Listener) { failures <- s.Serve(l) }(server, listeners[i])
	}
	if err = readyLine(output, browser.Addr().String(), control.Addr().String()); err != nil {
		return fmt.Errorf("publish fixture readiness: %w", err)
	}
	select {
	case <-ctx.Done():
	case err = <-failures:
		if !errors.Is(err, http.ErrServerClosed) {
			result = fmt.Errorf("fixture server: %w", err)
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, server := range servers {
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			result = errors.Join(result, err)
		}
	}
	return result
}

type database struct {
	admin      *pgx.Conn
	adminURL   string
	name, role string
	rolePool   *pgxpool.Pool
	portal     *store.PortalEntitlements
}

func createDB(ctx context.Context, raw string) (db *database, result error) {
	if raw == "" {
		raw = os.Getenv("CORPUS_TEST_ADMIN_URL")
	}
	if raw == "" {
		raw = "postgres://trachuan@127.0.0.1:25433/postgres"
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		return nil, errors.New("invalid fixture database URL")
	}
	for _, key := range []string{"host", "hostaddr", "user", "password", "dbname"} {
		if parsed.Query().Has(key) {
			return nil, errors.New("invalid fixture database URL")
		}
	}
	config, err := pgx.ParseConfig(raw)
	if err != nil {
		return nil, errors.New("invalid fixture database URL")
	}
	isLocal := func(h string) bool { ip := net.ParseIP(h); return h == "localhost" || (ip != nil && ip.IsLoopback()) }
	if !isLocal(config.Host) {
		return nil, errors.New("fixture database must be local")
	}
	for _, fallback := range config.Fallbacks {
		if !isLocal(fallback.Host) {
			return nil, errors.New("fixture database must be local")
		}
	}
	admin, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		return nil, errors.New("connect fixture database")
	}
	db = &database{admin: admin, adminURL: raw}
	owned := db
	defer func() {
		if result != nil {
			result = errors.Join(result, owned.close())
		}
	}()
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return nil, err
	}
	suffix := hex.EncodeToString(random[:])
	name := "test_admin_" + suffix
	role := "test_portal_" + suffix
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		return nil, errors.New("create fixture database")
	}
	db.name = name
	parsed.Path = "/" + db.name
	if err = migrate.Up(ctx, parsed.String()); err != nil {
		return nil, fmt.Errorf("migrate fixture database: %w", err)
	}
	owner, err := pgx.Connect(ctx, parsed.String())
	if err != nil {
		return nil, errors.New("connect fixture owner")
	}
	defer func() { _ = owner.Close(context.Background()) }()
	ident := pgx.Identifier{role}.Sanitize()
	password := "test_" + suffix
	if _, err = admin.Exec(ctx, "CREATE ROLE "+ident+" LOGIN PASSWORD '"+password+"'"); err != nil {
		return nil, errors.New("create fixture role")
	}
	db.role = role
	grants := `GRANT USAGE ON SCHEMA public TO ROLE;
GRANT EXECUTE ON FUNCTION public.account_email(text) TO ROLE;
GRANT SELECT (id,email,scope,granted_at,granted_by,revoked_at,revoked_by,revoke_reason), INSERT (email,scope,granted_by), UPDATE (revoked_at,revoked_by,revoke_reason) ON public.framework_entitlement TO ROLE;
GRANT SELECT (id,entitlement_id,occurred_at,actor,action,email,scope,reason), INSERT (entitlement_id,occurred_at,actor,action,email,scope,reason) ON public.framework_entitlement_event TO ROLE;`
	if _, err = owner.Exec(ctx, strings.ReplaceAll(grants, "ROLE", ident)); err != nil {
		return nil, fmt.Errorf("grant fixture role: %w", err)
	}
	parsed.User = url.UserPassword(db.role, password)
	q := parsed.Query()
	q.Set("require_auth", "scram-sha-256")
	q.Set("pool_max_conns", "4")
	parsed.RawQuery = q.Encode()
	poolConfig, err := pgxpool.ParseConfig(parsed.String())
	if err != nil || poolConfig.ConnConfig.RequireAuth != "scram-sha-256" {
		return nil, errors.New("invalid fixture pool")
	}
	db.rolePool, err = pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, errors.New("create fixture pool")
	}
	db.portal = store.NewPortalEntitlements(db.rolePool)
	return db, nil
}
func (d *database) close() error {
	if d.rolePool != nil {
		d.rolePool.Close()
	}
	ctx := context.Background()
	var result error
	if d.name != "" {
		_, err := d.admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d.name}.Sanitize())
		result = errors.Join(result, err)
	}
	if d.role != "" {
		_, err := d.admin.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{d.role}.Sanitize())
		result = errors.Join(result, err)
	}
	return errors.Join(result, d.admin.Close(ctx))
}
func (d *database) seed(ctx context.Context, entries []entry) error {
	for _, e := range entries {
		email, err := accountemail.Parse(e.Email)
		if err != nil || email != e.Email || !strings.HasSuffix(email, "@example.com") {
			return errors.New("invalid synthetic email")
		}
		if _, err = store.ParseFrameworkScope(e.Scope); err != nil {
			return err
		}
	}
	tx, err := d.rolePool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, e := range entries {
		if _, err := store.New(tx).AllowPortalFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: e.Email, Scope: e.Scope, By: "access:fixture.cloudflareaccess.com/fixture"}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func (d *database) restore(ctx context.Context) error {
	u, err := url.Parse(d.adminURL)
	if err != nil {
		return fmt.Errorf("parse fixture owner URL: %w", err)
	}
	u.Path = "/" + d.name
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		return fmt.Errorf("connect fixture owner: %w", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if err := store.New(conn).RestoreFence(ctx); err != nil {
		return fmt.Errorf("apply fixture restore: %w", err)
	}
	return nil
}

func (d *database) reset(ctx context.Context) error {
	u, err := url.Parse(d.adminURL)
	if err != nil {
		return err
	}
	u.Path = "/" + d.name
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.Background()) }()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	for _, statement := range []string{
		"ALTER TABLE framework_entitlement_event DISABLE TRIGGER framework_entitlement_event_immutable",
		"TRUNCATE framework_entitlement_event, framework_entitlement RESTART IDENTITY",
		"ALTER TABLE framework_entitlement_event ENABLE TRIGGER framework_entitlement_event_immutable",
	} {
		if _, err = tx.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
