package build

import (
	"bytes"
	"context"
	"strconv"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"github.com/jackc/pgx/v5"
)

func OrderedExport(ctx context.Context, conn *pgx.Conn) ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, table := range []struct{ name, query string }{
		{"framework", `SELECT to_jsonb(r)::text FROM public.framework r ORDER BY id`},
		{"framework_version", `SELECT to_jsonb(r)::text FROM public.framework_version r ORDER BY id`},
		{"control", `SELECT to_jsonb(r)::text FROM public.control r ORDER BY id`},
		{"control_text", `SELECT to_jsonb(r)::text FROM public.control_text r ORDER BY control_id`},
		{"source_file", `SELECT to_jsonb(r)::text FROM public.source_file r ORDER BY id`},
		{"body_chunk", `SELECT to_jsonb(r)::text FROM public.body_chunk r ORDER BY id`},
		{"public_chunk", `SELECT to_jsonb(r)::text FROM public.public_chunk r ORDER BY id`},
		{"body_posting", `SELECT to_jsonb(r)::text FROM public.body_posting r ORDER BY version_id,chunk_id,token`},
		{"public_posting", `SELECT to_jsonb(r)::text FROM public.public_posting r ORDER BY version_id,chunk_id,token`},
		{"mapping_law_basis", `SELECT to_jsonb(r)::text FROM public.mapping_law_basis r ORDER BY country`},
		{"control_mapping", `SELECT to_jsonb(r)::text FROM public.control_mapping r ORDER BY id`},
		{"mapping_evidence", `SELECT to_jsonb(r)::text FROM public.mapping_evidence r ORDER BY mapping_id`},
		{"quality_gap", `SELECT to_jsonb(r)::text FROM public.quality_gap r ORDER BY kind,version_id,subject,detail`},
	} {
		rows, err := conn.Query(ctx, table.query)
		if err != nil {
			return nil, hide("query ordered export", err)
		}
		if i > 0 {
			out.WriteByte(',')
		}
		out.WriteString(strconv.Quote(table.name))
		out.WriteString(":[")
		first := true
		for rows.Next() {
			var value string
			if scanErr := rows.Scan(&value); scanErr != nil {
				rows.Close()
				return nil, hide("read ordered export", scanErr)
			}
			if !first {
				out.WriteByte(',')
			}
			out.WriteString(value)
			first = false
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, hide("read ordered export", err)
		}
		out.WriteByte(']')
	}
	row, err := releaserow.Read(ctx, conn, parse.Default(), releaserow.Ordered)
	if err != nil {
		return nil, hide("read ordered release", err)
	}
	out.WriteString(`,"release":[`)
	out.Write(row.JSON)
	out.WriteString(`]}`)
	return out.Bytes(), nil
}
