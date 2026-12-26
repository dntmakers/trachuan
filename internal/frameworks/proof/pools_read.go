//go:build frameworksproof

package proof

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"github.com/jackc/pgx/v5"
)

type PoolDatabase interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

func ReadPoolSnapshot(ctx context.Context, db PoolDatabase, table parse.Table) (PoolSnapshot, error) {
	out := PoolSnapshot{Versions: []PoolVersion{}, Membership: []PoolRecord{}, Controls: []PoolRecord{}, Chunks: []PoolChunkRecord{}}
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return out, fmt.Errorf("begin pool snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	stored, err := releaserow.Read(ctx, tx, table, releaserow.Recipes)
	if err != nil {
		return out, fmt.Errorf("read pool release: %w", err)
	}
	out.SchemaVersion, out.ParseVersion = stored.SchemaVersion, stored.Steps[1].Version
	if err = tx.QueryRow(ctx, `WITH roster AS (SELECT v.id,v.framework_code,v.version FROM framework_version v JOIN framework f ON f.code=v.framework_code) SELECT EXISTS (SELECT 1 FROM source_file s LEFT JOIN roster v ON v.id=s.version_id WHERE v.id IS NULL) OR EXISTS (SELECT 1 FROM quality_gap g LEFT JOIN roster v ON v.id=g.version_id WHERE v.id IS NULL) OR EXISTS (SELECT 1 FROM control_mapping m LEFT JOIN roster v ON v.framework_code=m.from_code AND v.version=m.from_version WHERE v.id IS NULL) OR EXISTS (SELECT 1 FROM mapping_evidence e LEFT JOIN control_mapping m ON m.id=e.mapping_id WHERE m.id IS NULL)`).Scan(&out.InvalidOwners); err != nil {
		return out, fmt.Errorf("validate pool owners: %w", err)
	}
	rows, err := tx.Query(ctx, `SELECT v.framework_code,v.version,jsonb_build_array(f.name,f.publisher,f.aliases,v.language,v.access,v.licence_kind,v.licence_url,v.released,s.version,a.version)::text,CASE WHEN v.released='-infinity'::date THEN '-infinity' WHEN v.released='infinity'::date THEN 'infinity' ELSE (v.released - DATE '2000-01-01')::text END,v.ordinal FROM framework_version v JOIN framework f ON f.code=v.framework_code LEFT JOIN framework_version s ON s.id=v.supersedes_id LEFT JOIN framework_version a ON a.id=v.amends_id`)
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
	frameworks := `SELECT '', '', f.code, jsonb_build_array(f.code,f.name,f.publisher,f.aliases)::text FROM framework f`
	if out.Frameworks, err = readPoolRecords(ctx, tx, frameworks, false); err != nil {
		return out, err
	}
	lawBasis := `SELECT '', '', lb.country, jsonb_build_array(lb.country,lb.rel)::text FROM mapping_law_basis lb`
	if out.LawBasis, err = readPoolRecords(ctx, tx, lawBasis, false); err != nil {
		return out, err
	}
	membership := `SELECT v.framework_code,v.version,jsonb_build_array('source_file',s.name,s.sha256)::text,jsonb_build_array(s.name,s.role,s.sha256,s.size,s.licence_kind,s.text_source,s.text_complete)::text FROM source_file s JOIN framework_version v ON v.id=s.version_id`
	if out.Membership, err = readPoolRecords(ctx, tx, membership, false); err != nil {
		return out, err
	}
	gapQuery := `SELECT v.framework_code,v.version,jsonb_build_array('quality_gap',g.kind,g.subject,g.detail)::text,jsonb_build_array(g.kind,g.class,g.subject,g.detail,g.blocks)::text FROM quality_gap g JOIN framework_version v ON v.id=g.version_id WHERE g.kind <> 'mapping_unresolved'`
	gaps, err := readPoolRecords(ctx, tx, gapQuery, false)
	if err != nil {
		return out, err
	}
	out.Membership = append(out.Membership, gaps...)
	controls := `SELECT v.framework_code,v.version,c.citation,jsonb_build_array(c.ordinal,c.citation_norm,c.kind,c.title,c.status,p.citation,sv.framework_code,sv.version,s.citation,av.framework_code,av.version,a.citation,t.title_original,t.body,t.notes,t.tables,to_jsonb(t)->'body_blocks')::text FROM control c JOIN framework_version v ON v.id=c.version_id LEFT JOIN control p ON p.id=c.parent_id LEFT JOIN control s ON s.id=c.supersedes_id LEFT JOIN framework_version sv ON sv.id=s.version_id LEFT JOIN control a ON a.id=c.amends_id LEFT JOIN framework_version av ON av.id=a.version_id LEFT JOIN control_text t ON t.control_id=c.id`
	if out.Controls, err = readPoolRecords(ctx, tx, controls, false); err != nil {
		return out, err
	}
	if out.BodyBlocks, err = readPoolBodyBlocks(ctx, tx, out.SchemaVersion); err != nil {
		return out, err
	}
	if out.Mappings, err = readPoolMappings(ctx, tx); err != nil {
		return out, err
	}
	unresolved := `SELECT v.framework_code,v.version,jsonb_build_array(g.kind,g.subject,g.detail)::text,jsonb_build_array(g.kind,g.class,g.subject,g.detail,g.blocks)::text FROM quality_gap g JOIN framework_version v ON v.id=g.version_id WHERE g.kind='mapping_unresolved'`
	if out.Unresolved, err = readPoolRecords(ctx, tx, unresolved, false); err != nil {
		return out, err
	}
	if err = tx.QueryRow(ctx, poolValidationQuery).Scan(&out.InvalidGaps, &out.InvalidMappings); err != nil {
		return out, fmt.Errorf("validate pool mappings: %w", err)
	}
	chunks := `SELECT v.framework_code,v.version,jsonb_build_array(c.citation,'body',b.ordinal)::text,jsonb_build_array(b.content,b.input_sha256,b.token_count,COALESCE((SELECT jsonb_agg(jsonb_build_array(p.token,p.tf) ORDER BY p.token COLLATE "C") FROM body_posting p WHERE p.version_id=b.version_id AND p.chunk_id=b.id),'[]'::jsonb))::text,vector_send(b.embedding),(SELECT count(*) <> count(DISTINCT p.token) FROM body_posting p WHERE p.version_id=b.version_id AND p.chunk_id=b.id) FROM body_chunk b JOIN framework_version v ON v.id=b.version_id JOIN control c ON c.id=b.control_id UNION ALL SELECT v.framework_code,v.version,jsonb_build_array(c.citation,'public',0)::text,jsonb_build_array(b.content,b.input_sha256,b.token_count,COALESCE((SELECT jsonb_agg(jsonb_build_array(p.token,p.tf) ORDER BY p.token COLLATE "C") FROM public_posting p WHERE p.version_id=b.version_id AND p.chunk_id=b.id),'[]'::jsonb))::text,vector_send(b.embedding),(SELECT count(*) <> count(DISTINCT p.token) FROM public_posting p WHERE p.version_id=b.version_id AND p.chunk_id=b.id) FROM public_chunk b JOIN framework_version v ON v.id=b.version_id JOIN control c ON c.id=b.control_id`
	records, err := readPoolRecords(ctx, tx, chunks, true)
	if err != nil {
		return out, err
	}
	for _, record := range records {
		var parts []json.RawMessage
		var key PoolChunkKey
		if err = json.Unmarshal([]byte(record.Key), &parts); err != nil || len(parts) != 3 {
			return out, fmt.Errorf("invalid chunk key")
		}
		if err = json.Unmarshal(parts[0], &key.Handle); err != nil {
			return out, fmt.Errorf("invalid chunk handle: %w", err)
		}
		if err = json.Unmarshal(parts[1], &key.Index); err != nil {
			return out, fmt.Errorf("invalid chunk index: %w", err)
		}
		if err = json.Unmarshal(parts[2], &key.Ordinal); err != nil {
			return out, fmt.Errorf("invalid chunk ordinal: %w", err)
		}
		out.Chunks = append(out.Chunks, PoolChunkRecord{Version: record.Version, Key: key, Hash: record.Hash, VectorHash: record.VectorHash})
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
		var duplicate bool
		fields := []any{&r.Version.Code, &r.Version.Version, &r.Key, &data}
		if vector {
			fields = append(fields, &raw, &duplicate)
		}
		if err = rows.Scan(fields...); err != nil {
			return nil, fmt.Errorf("scan pool record: %w", err)
		}
		r.Hash = poolHash([]byte(data))
		if vector {
			r.VectorHash = poolHash(raw)
		}
		result = append(result, r)
		if duplicate {
			result = append(result, r)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read pool records: %w", err)
	}
	return result, nil
}
func readPoolMappings(ctx context.Context, tx pgx.Tx) ([]PoolMapping, error) {
	query := `SELECT m.from_code,m.from_version,COALESCE(m.to_code,''),COALESCE(m.to_version,''),
	jsonb_build_array(m.kind,m.from_citation,m.to_code,m.to_version,m.to_citation,m.law_country,m.law_document_key,m.law_anchor,m.relation,m.source)::text,
	jsonb_build_array(m.kind,m.from_citation,m.to_code,m.to_version,m.law_country,m.law_document_key,m.law_anchor,m.relation,m.source)::text,
	jsonb_build_array(m.kind,m.from_code,m.from_version,m.from_citation,m.to_code,m.to_version,m.to_citation,m.law_country,m.law_document_key,m.law_anchor,m.relation,m.source,m.from_version_id IS NOT NULL,m.to_version_id IS NOT NULL,m.resolved)::text,
	CASE WHEN e.mapping_id IS NULL THEN '' ELSE jsonb_build_array(e.kind,e.evidence,COALESCE((SELECT jsonb_agg(jsonb_build_array(v.framework_code,v.version) ORDER BY v.framework_code COLLATE "C",v.version COLLATE "C") FROM unnest(e.licensed_version_ids) WITH ORDINALITY ids(id,n) LEFT JOIN framework_version v ON v.id=ids.id),'[]'::jsonb),e.text_source)::text END
	FROM control_mapping m LEFT JOIN mapping_evidence e ON e.mapping_id=m.id`
	rows, err := tx.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read pool mappings: %w", err)
	}
	defer rows.Close()
	out := []PoolMapping{}
	for rows.Next() {
		var m PoolMapping
		var data, evidence string
		if err = rows.Scan(&m.Owner.Code, &m.Owner.Version, &m.Target.Code, &m.Target.Version, &m.Key, &m.RelaxedKey, &data, &evidence); err != nil {
			return nil, fmt.Errorf("scan pool mapping: %w", err)
		}
		m.Hash = poolHash([]byte(data))
		if evidence != "" {
			m.EvidenceHash = poolHash([]byte(evidence))
		}
		out = append(out, m)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read pool mappings: %w", err)
	}
	return out, nil
}

const poolValidationQuery = `WITH expected AS (
	SELECT from_code,from_version,from_citation,count(*) AS count FROM control_mapping WHERE kind <> 'control_law' AND NOT resolved GROUP BY from_code,from_version,from_citation
), actual AS (
	SELECT v.framework_code,v.version,g.subject,g.class,g.detail,g.blocks FROM quality_gap g JOIN framework_version v ON v.id=g.version_id WHERE g.kind='mapping_unresolved'
)
SELECT EXISTS (SELECT 1 FROM expected e FULL JOIN actual a ON a.framework_code=e.from_code AND a.version=e.from_version AND a.subject=e.from_citation WHERE e.count IS NULL OR a.subject IS NULL OR a.class <> 'public' OR a.blocks OR a.detail <> e.count::text),
EXISTS (SELECT 1 FROM control_mapping m WHERE
	((m.from_version_id IS NOT NULL) <> EXISTS (SELECT 1 FROM control c JOIN framework_version v ON v.id=c.version_id WHERE v.framework_code=m.from_code AND v.version=m.from_version AND c.citation=m.from_citation)) OR
	(m.kind <> 'control_law' AND (m.to_version_id IS NOT NULL) <> EXISTS (SELECT 1 FROM control c JOIN framework_version v ON v.id=c.version_id WHERE v.framework_code=m.to_code AND v.version=m.to_version AND c.citation=m.to_citation)) OR
	(m.kind <> 'control_law' AND m.resolved <> (EXISTS (SELECT 1 FROM control c JOIN framework_version v ON v.id=c.version_id WHERE v.framework_code=m.from_code AND v.version=m.from_version AND c.citation=m.from_citation) AND EXISTS (SELECT 1 FROM control c JOIN framework_version v ON v.id=c.version_id WHERE v.framework_code=m.to_code AND v.version=m.to_version AND c.citation=m.to_citation))) OR
	(m.kind = 'control_law' AND NOT EXISTS (SELECT 1 FROM control c JOIN framework_version v ON v.id=c.version_id WHERE v.framework_code=m.from_code AND v.version=m.from_version AND c.citation=m.from_citation)) OR
	(m.from_version_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM framework_version v WHERE v.id=m.from_version_id AND v.framework_code=m.from_code AND v.version=m.from_version)) OR
	(m.to_version_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM framework_version v WHERE v.id=m.to_version_id AND v.framework_code=m.to_code AND v.version=m.to_version)))
OR EXISTS (SELECT 1 FROM mapping_evidence e CROSS JOIN LATERAL unnest(e.licensed_version_ids) ids(id) LEFT JOIN framework_version v ON v.id=ids.id WHERE v.id IS NULL)`

func poolHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
