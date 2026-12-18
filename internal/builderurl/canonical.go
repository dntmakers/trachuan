package builderurl

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

func Canonical(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("builder database URL is required")
	}
	if _, err := Parse(raw); err == nil {
		return raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errors.New("builder URL must be a PostgreSQL URL")
	}
	if strings.ContainsRune(u.Host, ',') {
		return "", errors.New("multi-host builder URL not supported")
	}
	query := u.Query()
	extra := url.Values{}
	for k, vals := range query {
		switch strings.ToLower(k) {
		case "service", "servicefile", "passfile":
			return "", fmt.Errorf("builder URL parameter %s not allowed", strings.ToLower(k))
		case "host", "port":
			for _, v := range vals {
				if strings.ContainsRune(v, ',') {
					return "", errors.New("multi-host builder URL not supported")
				}
			}
		case "user", "password", "dbname", "database", "sslmode":
		default:
			extra[k] = append([]string(nil), vals...)
		}
	}
	sslMode := query.Get("sslmode")
	if sslMode == "" {
		sslMode = os.Getenv("PGSSLMODE")
	}
	if sslMode == "" {
		sslMode = "prefer"
	}
	if !validSSLMode(sslMode) {
		return "", errors.New("invalid builder sslmode")
	}
	conn, err := pgx.ParseConfig(raw)
	if err != nil {
		return "", fmt.Errorf("parse builder connection: %w", err)
	}
	for _, fallback := range conn.Fallbacks {
		if fallback.Host != conn.Host || fallback.Port != conn.Port {
			return "", errors.New("multi-host builder URL not supported")
		}
	}
	if conn.Host == "" || conn.Port == 0 || conn.User == "" {
		return "", errors.New("incomplete builder connection")
	}
	database := conn.Database
	if database == "" {
		database = conn.User
	}
	return format(Parts{Host: conn.Host, Port: conn.Port, User: conn.User, Password: conn.Password, Database: database, SSLMode: sslMode}, extra), nil
}
