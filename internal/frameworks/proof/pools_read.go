//go:build frameworksproof

package proof

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type PoolDatabase interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

func ReadPoolSnapshot(ctx context.Context, db PoolDatabase) (PoolSnapshot, error) {
	out := PoolSnapshot{Versions: []PoolVersion{}, Controls: []PoolRecord{}, Chunks: []PoolRecord{}}
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, fmt.Errorf("begin pool snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT v.framework_code,v.version,jsonb_build_array(f.name,f.publisher,f.aliases,v.language,v.access,v.licence_kind,v.licence_url,v.released,s.version,a.version)::text,v.released::text,v.ordinal FROM framework_version v JOIN framework f ON f.code=v.framework_code LEFT JOIN framework_version s ON s.id=v.supersedes_id LEFT JOIN framework_version a ON a.id=v.amends_id`)
	if err != nil {
		return out, fmt.Errorf("read pool versions: %w", err)
	}
	for rows.Next() {
		var v PoolVersion
		var data string
		if err = rows.Scan(&v.Key.Code, &v.Key.Version, &data, &v.Released, &v.Ordinal); err != nil {
			rows.Close()
			return out, fmt.Errorf("scan pool version: %w", err)
		}
		v.Hash = poolHash([]byte(data))
		out.Versions = append(out.Versions, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, fmt.Errorf("read pool versions: %w", err)
	}
	controls := `SELECT v.framework_code,v.version,c.citation,jsonb_build_array(c.ordinal,c.kind,c.title,c.status,p.citation,sv.framework_code,sv.version,s.citation,av.framework_code,av.version,a.citation,t.title_original,t.body,t.notes,t.tables)::text FROM control c JOIN framework_version v ON v.id=c.version_id LEFT JOIN control p ON p.id=c.parent_id LEFT JOIN control s ON s.id=c.supersedes_id LEFT JOIN framework_version sv ON sv.id=s.version_id LEFT JOIN control a ON a.id=c.amends_id LEFT JOIN framework_version av ON av.id=a.version_id LEFT JOIN control_text t ON t.control_id=c.id`
	if out.Controls, err = readPoolRecords(ctx, tx, controls, false); err != nil {
		return out, err
	}
	chunks := `SELECT v.framework_code,v.version,jsonb_build_array(c.citation,'body',b.ordinal)::text,jsonb_build_array(b.content,b.input_sha256,b.token_count,COALESCE((SELECT jsonb_agg(jsonb_build_array(p.token,p.tf) ORDER BY p.token COLLATE "C") FROM body_posting p WHERE p.version_id=b.version_id AND p.chunk_id=b.id),'[]'::jsonb))::text,vector_send(b.embedding) FROM body_chunk b JOIN framework_version v ON v.id=b.version_id JOIN control c ON c.id=b.control_id UNION ALL SELECT v.framework_code,v.version,jsonb_build_array(c.citation,'public',0)::text,jsonb_build_array(b.content,b.input_sha256,b.token_count,COALESCE((SELECT jsonb_agg(jsonb_build_array(p.token,p.tf) ORDER BY p.token COLLATE "C") FROM public_posting p WHERE p.version_id=b.version_id AND p.chunk_id=b.id),'[]'::jsonb))::text,vector_send(b.embedding) FROM public_chunk b JOIN framework_version v ON v.id=b.version_id JOIN control c ON c.id=b.control_id`
	if out.Chunks, err = readPoolRecords(ctx, tx, chunks, true); err != nil {
		return out, err
	}
	if err = tx.Commit(ctx); err != nil {
		return out, fmt.Errorf("commit pool snapshot: %w", err)
	}
	sortPoolSnapshot(&out)
	return out, nil
}

func readPoolRecords(ctx context.Context, tx pgx.Tx, query string, vector bool) ([]PoolRecord, error) {
	rows, err := tx.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read pool records: %w", err)
	}
	defer rows.Close()
	result := []PoolRecord{}
	for rows.Next() {
		var r PoolRecord
		var data string
		var raw []byte
		fields := []any{&r.Version.Code, &r.Version.Version, &r.Key, &data}
		if vector {
			fields = append(fields, &raw)
		}
		if err = rows.Scan(fields...); err != nil {
			return nil, fmt.Errorf("scan pool record: %w", err)
		}
		r.Hash = poolHash([]byte(data))
		if vector {
			r.VectorHash = poolHash(raw)
		}
		result = append(result, r)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read pool records: %w", err)
	}
	return result, nil
}
func poolHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
