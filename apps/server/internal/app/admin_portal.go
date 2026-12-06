package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"danny.vn/trachuan/apps/server/internal/adminjwks"
	"danny.vn/trachuan/apps/server/internal/adminportal"
	"danny.vn/trachuan/apps/server/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func adminPoolConfig(raw string) (*pgxpool.Config, error) {
	return adminPoolConfigForRole(raw, "auth_admin_portal")
}

func adminPoolConfigForRole(raw, role string) (*pgxpool.Config, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" || u.Fragment != "" || u.User == nil || u.User.Username() != role {
		return nil, errors.New("invalid admin database URL")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("invalid admin database URL")
	}
	for key := range query {
		if strings.HasPrefix(key, "pool_") {
			return nil, errors.New("invalid admin pool setting")
		}
	}
	query.Set("require_auth", "scram-sha-256")
	u.RawQuery = query.Encode()
	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil || cfg.ConnConfig.RequireAuth != "scram-sha-256" || cfg.ConnConfig.User != role {
		return nil, errors.New("invalid admin database configuration")
	}
	cfg.MaxConns = 4
	cfg.MinConns = 0
	cfg.MinIdleConns = 0
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnLifetimeJitter = 0
	cfg.MaxConnIdleTime = 30 * time.Minute
	cfg.PingTimeout = 2 * time.Second
	cfg.HealthCheckPeriod = time.Minute
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		var actual string
		if err := conn.QueryRow(ctx, "SELECT current_user").Scan(&actual); err != nil {
			return errors.New("check admin database role failed")
		}
		if actual != role {
			return errors.New("invalid connected admin database role")
		}
		return nil
	}
	return cfg, nil
}

type adminRuntime struct {
	server      *http.Server
	listener    *adminportal.Listener
	pool        *pgxpool.Pool
	cancel      context.CancelFunc
	done        chan struct{}
	mu          sync.Mutex
	failed      bool
	once        sync.Once
	shutdownErr error
}

type adminObserver struct{ logger *slog.Logger }

func (o adminObserver) Observe(name string, labels map[string]string, value float64) {
	o.logger.Info("admin observation", "name", name, "labels", labels, "value", value)
}

func NewAdminObserver(logger *slog.Logger) adminportal.Observer {
	if logger == nil {
		logger = slog.Default()
	}
	return adminObserver{logger}
}

func startAdminPortal(ctx context.Context, cfg adminConfig, configErr error, healthPath string, healthClock adminportal.HealthClock, keyFactory func(context.Context, string) (adminportal.KeyProvider, error), logger *slog.Logger) *adminRuntime {
	return startAdminPortalWithPool(ctx, cfg, configErr, healthPath, healthClock, keyFactory, logger, adminPoolConfig)
}

func startAdminPortalWithPool(ctx context.Context, cfg adminConfig, configErr error, healthPath string, healthClock adminportal.HealthClock, keyFactory func(context.Context, string) (adminportal.KeyProvider, error), logger *slog.Logger, poolConfigFor func(string) (*pgxpool.Config, error)) *adminRuntime {
	if !cfg.enabled {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	runtime := &adminRuntime{cancel: cancel, done: make(chan struct{})}
	health := adminportal.NewHealth(healthPath, healthClock)
	fail := func(reason string) *adminRuntime {
		go func() {
			defer close(runtime.done)
			health.Run(ctx, func(context.Context) (string, string) { return "failed", reason })
		}()
		return runtime
	}
	if configErr != nil {
		return fail("configuration")
	}
	poolConfig, err := poolConfigFor(cfg.database)
	if err != nil {
		return fail("configuration")
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return fail("configuration")
	}
	runtime.pool = pool
	facade := store.NewPortalEntitlements(pool)
	pages, err := adminportal.NewPages(facade, cfg.portal.OwnerEmail, cfg.allowAny, time.Now, nil)
	if err != nil {
		return fail("configuration")
	}
	if keyFactory == nil {
		keyFactory = func(ctx context.Context, origin string) (adminportal.KeyProvider, error) {
			return adminjwks.New(ctx, origin)
		}
	}
	keys, err := keyFactory(ctx, "https://"+cfg.portal.TeamDomain)
	if err != nil {
		return fail("configuration")
	}
	portal, err := adminportal.New(cfg.portal, adminportal.Dependencies{Pages: pages, Stylesheet: adminportal.Stylesheet(), Keys: keys, Ready: facade.Ready, Metrics: NewAdminObserver(logger)})
	if err != nil {
		return fail("configuration")
	}
	listener, err := adminportal.Listen(cfg.portal.Socket)
	if err != nil {
		return fail("socket")
	}
	runtime.listener = listener
	runtime.server = portal.Server()
	go func() {
		defer close(runtime.done)
		health.Run(ctx, func(ctx context.Context) (string, string) {
			runtime.mu.Lock()
			failed := runtime.failed
			runtime.mu.Unlock()
			if failed {
				return "failed", "socket"
			}
			return portal.EvaluateHealth(ctx)
		})
	}()
	go func() {
		if err := runtime.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			runtime.mu.Lock()
			runtime.failed = true
			runtime.mu.Unlock()
		}
	}()
	return runtime
}

func (a *adminRuntime) shutdown(ctx context.Context) error {
	if a == nil {
		return nil
	}
	a.once.Do(func() {
		if a.server != nil {
			a.shutdownErr = a.server.Shutdown(ctx)
			if a.shutdownErr != nil {
				_ = a.server.Close()
			}
		}
		if a.listener != nil {
			_ = a.listener.Close()
		}
		a.cancel()
		<-a.done
		if a.pool != nil {
			a.pool.Close()
		}
	})
	return a.shutdownErr
}

type serverWithAdmin struct {
	public httpServer
	admin  *adminRuntime
}

func (s serverWithAdmin) ListenAndServe() error { return s.public.ListenAndServe() }
func (s serverWithAdmin) Shutdown(ctx context.Context) error {
	result := make(chan error, 1)
	go func() { result <- s.admin.shutdown(ctx) }()
	return errors.Join(s.public.Shutdown(ctx), <-result)
}
func (s serverWithAdmin) Close() error { return s.public.Close() }
