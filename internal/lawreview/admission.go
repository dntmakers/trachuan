package lawreview

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"

	"danny.vn/trachuan/internal/builderurl"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type localEndpoint struct {
	config       *pgx.ConnConfig
	originalHost string
}

func localBuilderConfig(ctx context.Context, raw string) (*localEndpoint, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return nil, fmt.Errorf("invalid builder database URL")
	}
	cfg, err := builderurl.ConnConfig(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid builder database URL")
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	cfg.RuntimeParams["search_path"] = "pg_catalog"
	type candidate struct {
		host string
		port uint16
	}
	candidates := []candidate{{cfg.Host, cfg.Port}}
	for _, fallback := range cfg.Fallbacks {
		candidates = append(candidates, candidate{fallback.Host, fallback.Port})
	}
	resolved := make(map[string]string)
	for _, candidate := range candidates {
		host := candidate.host
		if _, ok := resolved[host]; ok {
			continue
		}
		if filepath.IsAbs(host) {
			resolved[host] = host
			continue
		}
		if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
			if !ip.IsLoopback() {
				return nil, fmt.Errorf("builder database must use a local endpoint")
			}
			resolved[host] = ip.String()
			continue
		}
		ips, lookupErr := net.DefaultResolver.LookupIPAddr(ctx, host)
		if lookupErr != nil {
			return nil, fmt.Errorf("resolve builder endpoint %q: %w", host, lookupErr)
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("builder endpoint %q has no addresses", host)
		}
		for _, ip := range ips {
			if !ip.IP.IsLoopback() {
				return nil, fmt.Errorf("builder database must use a local endpoint")
			}
			if resolved[host] == "" || ip.IP.To4() != nil {
				resolved[host] = ip.IP.String()
			}
		}
	}
	original, port := cfg.Host, cfg.Port
	cfg.Host = resolved[original]
	var fallbacks []*pgconn.FallbackConfig
	for _, f := range cfg.Fallbacks {
		if f.Host == original && f.Port == port {
			f.Host = cfg.Host
			fallbacks = append(fallbacks, f)
		}
	}
	cfg.Fallbacks = fallbacks
	return &localEndpoint{config: cfg, originalHost: original}, nil
}

type builderRole struct {
	session, current                       string
	login, createdb, superuser, createrole bool
}

func (r builderRole) valid(expected string) bool {
	return expected != "" && r.session == expected && r.current == expected && r.login && r.createdb && !r.superuser && !r.createrole
}

func checkBuilderRole(ctx context.Context, conn *pgx.Conn, expected string) error {
	var role builderRole
	err := conn.QueryRow(ctx, `SELECT session_user,current_user,rolcanlogin,rolcreatedb,rolsuper,rolcreaterole FROM pg_catalog.pg_roles WHERE rolname=session_user`).Scan(&role.session, &role.current, &role.login, &role.createdb, &role.superuser, &role.createrole)
	if err != nil {
		return fmt.Errorf("read builder role: %w", err)
	}
	if !role.valid(expected) {
		return fmt.Errorf("builder role must match configured role with LOGIN CREATEDB NOSUPERUSER NOCREATEROLE")
	}
	return nil
}
