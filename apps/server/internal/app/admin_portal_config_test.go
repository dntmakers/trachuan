package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/adminportal"
	"danny.vn/trachuan/internal/testwait"
)

func TestLoadAdminConfig_DisabledByDefault(t *testing.T) {
	t.Setenv("SERVER_ADMIN_ENABLED", "")
	cfg, err := loadAdminConfigFrom(func(string) ([]byte, error) { t.Fatal("read owner while disabled"); return nil, nil })
	if err != nil || cfg.enabled {
		t.Fatalf("disabled config: enabled=%v err=%v", cfg.enabled, err)
	}
}

func TestLoadAdminConfig_EnabledValidation(t *testing.T) {
	values := map[string]string{
		"SERVER_ADMIN_ENABLED": "true", "SERVER_ADMIN_HOST": "admin.example.com", "SERVER_ADMIN_SOCKET": "/run/admin/admin.sock",
		"SERVER_ADMIN_ACCESS_TEAM_DOMAIN": "team.cloudflareaccess.com", "SERVER_ADMIN_ACCESS_AUD": "audience",
		"SERVER_ADMIN_AUTH_DATABASE_URL": "postgres://portal:secret@localhost/auth", "SERVER_ADMIN_ALLOW_ANY_EMAIL": "false",
	}
	cases := []struct {
		name, key, value string
		owner            []byte
		readErr          bool
		valid            bool
	}{
		{name: "valid", valid: true},
		{name: "invalid enabled", key: "SERVER_ADMIN_ENABLED", value: "yes"},
		{name: "missing host", key: "SERVER_ADMIN_HOST"},
		{name: "host with scheme", key: "SERVER_ADMIN_HOST", value: "https://admin.example.com"},
		{name: "host with port", key: "SERVER_ADMIN_HOST", value: "admin.example.com:443"},
		{name: "uppercase host", key: "SERVER_ADMIN_HOST", value: "Admin.example.com"},
		{name: "missing socket", key: "SERVER_ADMIN_SOCKET"},
		{name: "relative socket", key: "SERVER_ADMIN_SOCKET", value: "admin.sock"},
		{name: "unclean socket", key: "SERVER_ADMIN_SOCKET", value: "/run/../admin.sock"},
		{name: "missing team", key: "SERVER_ADMIN_ACCESS_TEAM_DOMAIN"},
		{name: "team scheme", key: "SERVER_ADMIN_ACCESS_TEAM_DOMAIN", value: "https://team.cloudflareaccess.com"},
		{name: "team uppercase", key: "SERVER_ADMIN_ACCESS_TEAM_DOMAIN", value: "Team.cloudflareaccess.com"},
		{name: "missing audience", key: "SERVER_ADMIN_ACCESS_AUD"},
		{name: "audience whitespace", key: "SERVER_ADMIN_ACCESS_AUD", value: " "},
		{name: "missing database", key: "SERVER_ADMIN_AUTH_DATABASE_URL"},
		{name: "invalid allow any", key: "SERVER_ADMIN_ALLOW_ANY_EMAIL", value: "yes"},
		{name: "missing owner", readErr: true},
		{name: "invalid owner", owner: []byte("not-an-email")},
		{name: "noncanonical owner", owner: []byte("owner@EXAMPLE.com")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range values {
				t.Setenv(k, v)
			}
			if tc.key != "" {
				t.Setenv(tc.key, tc.value)
			}
			cfg, err := loadAdminConfigFrom(func(string) ([]byte, error) {
				if tc.readErr {
					return nil, errors.New("unavailable")
				}
				if tc.owner != nil {
					return tc.owner, nil
				}
				return []byte("owner@example.com\n"), nil
			})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v enabled=%v err=%v", tc.valid, cfg.enabled, err)
			}
		})
	}
}

func TestAdminPoolConfig_EnforcesSCRAM(t *testing.T) {
	config, err := adminPoolConfig("postgres://auth_admin_portal:secret@localhost/auth?require_auth=none")
	if err != nil {
		t.Fatal(err)
	}
	if config.ConnConfig.RequireAuth != "scram-sha-256" || config.MaxConns != 4 || config.MinConns != 0 || config.MinIdleConns != 0 || config.HealthCheckPeriod <= 0 || config.PingTimeout <= 0 || config.MaxConnLifetime <= 0 || config.MaxConnIdleTime <= 0 {
		t.Fatalf("unexpected pool policy: auth=%q max=%d", config.ConnConfig.RequireAuth, config.MaxConns)
	}
}

func TestAdminPoolConfig_RejectsPoolOverridesAndWrongUser(t *testing.T) {
	for _, raw := range []string{
		"postgres://auth_admin_portal:secret@localhost/auth?pool_health_check_period=0s",
		"postgres://auth_admin_portal:secret@localhost/auth?pool_max_conns=4",
		"postgres://auth_admin_portal:secret@localhost/auth?pool_unknown=value",
		"postgres://auth_owner:secret@localhost/auth",
		"postgres://auth_admin_portal:secret@localhost/auth?user=auth_owner",
	} {
		if _, err := adminPoolConfig(raw); err == nil {
			t.Errorf("accepted invalid admin pool URL")
		}
	}
}

type publicStartupProbe struct {
	server   *http.Server
	listener net.Listener
}

func (s *publicStartupProbe) ListenAndServe() error              { return s.server.Serve(s.listener) }
func (s *publicStartupProbe) Shutdown(ctx context.Context) error { return s.server.Shutdown(ctx) }
func (s *publicStartupProbe) Close() error                       { return s.server.Close() }

func TestStartAdminPortal_InvalidPoolLeavesPublicServing(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	clock := adminHealthTestClock{ready: make(chan struct{})}
	path := filepath.Join(t.TempDir(), "health.json")
	cfg := adminConfig{enabled: true, database: "postgres://auth_admin_portal:secret@localhost/auth?pool_health_check_period=0s"}
	a := startAdminPortal(ctx, cfg, nil, path, clock, nil, nil)
	defer func() { _ = a.shutdown(context.Background()) }()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	public := &publicStartupProbe{listener: listener, server: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })}}
	server := serverWithAdmin{public: public, admin: a}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	defer func() {
		if shutdownErr := server.Shutdown(context.Background()); shutdownErr != nil {
			t.Error(shutdownErr)
		}
		if serveErr := <-done; serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			t.Error(serveErr)
		}
	}()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+listener.Addr().String()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: &http.Transport{Proxy: nil}}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("public status=%d", resp.StatusCode)
	}
	select {
	case <-clock.ready:
	case <-ctx.Done():
		t.Fatal("health not published")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var health struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err = json.Unmarshal(data, &health); err != nil || health.Status != "failed" || health.Reason != "configuration" {
		t.Fatalf("unexpected health: %+v %v", health, err)
	}
}

type adminHealthTestClock struct{ ready chan struct{} }

func (c adminHealthTestClock) Now() time.Time { return time.Unix(100, 0) }
func (c adminHealthTestClock) Ticks(ctx context.Context, _ time.Duration) <-chan time.Time {
	close(c.ready)
	return make(chan time.Time)
}

func TestStartAdminPortal_ConfigurationFailurePublishesHealth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "health.json")
	clock := adminHealthTestClock{ready: make(chan struct{})}
	ctx := testwait.Context(t, context.Background())
	cfg := adminConfig{enabled: true, database: "postgres://auth_admin_portal:secret@localhost/auth", portal: adminportal.Config{Host: "admin.example.com", OwnerEmail: "owner@example.com", Audience: "aud", TeamDomain: "invalid"}}
	runtime := startAdminPortal(ctx, cfg, nil, path, clock, func(context.Context, string) (adminportal.KeyProvider, error) { return nil, nil }, nil)
	defer func() {
		if err := runtime.shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-clock.ready:
	case <-ctx.Done():
		t.Fatal("health did not publish")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var health struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err = json.Unmarshal(data, &health); err != nil {
		t.Fatal(err)
	}
	if health.Status != "failed" || health.Reason != "configuration" {
		t.Fatalf("unexpected health: %+v", health)
	}
}
