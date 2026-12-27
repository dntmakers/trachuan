package releasecheck

import (
	"context"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	unreadableTextSQL = `SELECT EXISTS(SELECT FROM public.control c LEFT JOIN public.control_text t ON t.control_id=c.id
 WHERE t.title_original IS NULL OR t.body IS NULL OR t.notes IS NULL OR t.tables IS NULL
 OR pg_catalog.array_position(t.notes,NULL) IS NOT NULL OR pg_catalog.array_position(t.tables,NULL) IS NOT NULL
 OR ` + schema.ControlTextSizeSQL + `>$1)`
	unmarkedVersionsSQL = `SELECT v.framework_code,v.version FROM public.framework_version v
 WHERE EXISTS(SELECT FROM public.control c JOIN public.control_text t ON t.control_id=c.id WHERE c.version_id=v.id AND t.body_blocks IS NULL)`
	textBlocksSQL = `SELECT body,CASE WHEN pg_catalog.octet_length(body_blocks::text)>$1 THEN '' ELSE body_blocks::text END
 FROM public.control_text WHERE body_blocks IS NOT NULL`
)

func checkFrameworksText(ctx context.Context, db *pgxpool.Pool, version int, table parse.Table) error {
	var unreadable bool
	if err := db.QueryRow(ctx, unreadableTextSQL, parse.MaxControlTextBytes).Scan(&unreadable); err != nil {
		return err
	}
	if unreadable {
		return serve.ErrUnavailable
	}
	if !schema.StoresBodyBlocks(version) {
		return nil
	}
	rows, err := db.Query(ctx, unmarkedVersionsSQL)
	if err != nil {
		return err
	}
	var code, edition string
	if _, err = pgx.ForEachRow(rows, []any{&code, &edition}, func() error {
		if _, _, benchmark, editionErr := table.CISBenchmarkEdition(code, edition); editionErr != nil || benchmark {
			return serve.ErrUnavailable
		}
		return nil
	}); err != nil {
		return err
	}
	if rows, err = db.Query(ctx, textBlocksSQL, parse.MaxTextBlockBytes); err != nil {
		return err
	}
	var body string
	var blocks []byte
	_, err = pgx.ForEachRow(rows, []any{&body, &blocks}, func() error {
		if _, decodeErr := parse.DecodeTextBlocks(blocks, body); decodeErr != nil {
			return serve.ErrUnavailable
		}
		return nil
	})
	return err
}
