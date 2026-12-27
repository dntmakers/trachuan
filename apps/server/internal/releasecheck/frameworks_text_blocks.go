package releasecheck

import (
	"context"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkFrameworksTextBlocks(ctx context.Context, db *pgxpool.Pool, version int) error {
	if !schema.StoresBodyBlocks(version) {
		return nil
	}
	rows, err := db.Query(ctx, `SELECT body,body_blocks::text FROM public.control_text WHERE body_blocks IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var body, blocks string
		if err = rows.Scan(&body, &blocks); err != nil {
			return err
		}
		if _, err = parse.DecodeTextBlocks([]byte(blocks), body); err != nil {
			return serve.ErrUnavailable
		}
	}
	return rows.Err()
}
