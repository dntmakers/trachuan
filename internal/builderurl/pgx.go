package builderurl

import (
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func ConnConfig(raw string) (*pgx.ConnConfig, error) {
	if _, err := readEnv(); err != nil {
		return nil, err
	}
	if _, err := Parse(raw); err != nil {
		return nil, err
	}
	cfg, err := pgx.ParseConfig(raw)
	if err != nil {
		return nil, fmt.Errorf("parse builder connection: %w", err)
	}
	return cfg, nil
}

func PoolConfig(raw string) (*pgxpool.Config, error) {
	if _, err := readEnv(); err != nil {
		return nil, err
	}
	if _, err := Parse(raw); err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil {
		return nil, fmt.Errorf("parse builder connection: %w", err)
	}
	return cfg, nil
}

func PoolConfigFromConn(conn *pgx.ConnConfig) (*pgxpool.Config, error) {
	cfg, err := PoolConfig(conn.ConnString())
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig = conn.Copy()
	return cfg, nil
}
