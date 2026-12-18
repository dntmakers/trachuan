package cli

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"danny.vn/trachuan/internal/builderurl"
)

type poolParser func(string) (*pgxpool.Config, error)

func builderPoolParser(raw string) (*pgxpool.Config, error) {
	canonical, err := builderurl.Canonical(raw)
	if err != nil {
		return nil, err
	}
	return builderurl.PoolConfig(canonical)
}

func workshopPoolParser(raw string) (*pgxpool.Config, error) {
	return pgxpool.ParseConfig(raw)
}
