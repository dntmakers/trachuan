package serve

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type mappingQueries struct{ handle, pair string }

const mappingsHandleSQLV1 = `SELECT id,kind,from_code,from_version,from_citation,is_law,to_a,to_b,to_c,relation,source,resolved,from_version_id,to_version_id,law_release
 FROM (
  (SELECT m.id,'cross_version'::text AS kind,m.from_code,m.from_version,m.from_citation,false AS is_law,
   m.to_code AS to_a,m.to_version AS to_b,m.to_citation AS to_c,
   m.relation,m.source,m.resolved,m.from_version_id,m.to_version_id,NULL::text AS law_release
   FROM control_mapping m
   WHERE m.from_code=$1 AND m.from_version=$2 AND m.from_citation=$3
   AND (cardinality($4::text[])=0 OR m.relation=ANY($4::text[]))
   AND (NOT $5::boolean OR (m.from_code,m.from_version,m.from_citation,false,m.to_code,m.to_version,m.to_citation,m.relation,m.source)
    >($6,$7,$8,$9::boolean,$10,$11,$12,$13,$14))
   ORDER BY m.from_code,m.from_version,m.from_citation,m.to_code,m.to_version,m.to_citation,m.relation,m.source
   LIMIT $15::bigint)
  UNION ALL
  (SELECT m.id,'cross_version'::text AS kind,m.from_code,m.from_version,m.from_citation,false AS is_law,
   m.to_code AS to_a,m.to_version AS to_b,m.to_citation AS to_c,
   m.relation,m.source,m.resolved,m.from_version_id,m.to_version_id,NULL::text AS law_release
   FROM control_mapping m
   WHERE m.to_code=$1 AND m.to_version=$2 AND m.to_citation=$3
   AND (cardinality($4::text[])=0 OR m.relation=ANY($4::text[]))
   AND (NOT $5::boolean OR (m.from_code,m.from_version,m.from_citation,false,m.to_code,m.to_version,m.to_citation,m.relation,m.source)
    >($6,$7,$8,$9::boolean,$10,$11,$12,$13,$14))
   ORDER BY m.from_code,m.from_version,m.from_citation,m.to_code,m.to_version,m.to_citation,m.relation,m.source
   LIMIT $15::bigint)
 ) edges
 ORDER BY from_code,from_version,from_citation,is_law,to_a,to_b,to_c,relation,source
 LIMIT $15::bigint`

const mappingsPairSQLV1 = `SELECT m.id,'cross_version'::text,m.from_code,m.from_version,m.from_citation,false,
 m.to_code,m.to_version,m.to_citation,
 m.relation,m.source,m.resolved,m.from_version_id,m.to_version_id,NULL::text
 FROM control_mapping m
 WHERE m.to_code IS NOT NULL AND m.from_code=$1 AND m.from_version=$2 AND m.to_code=$3 AND m.to_version=$4
 AND (cardinality($5::text[])=0 OR m.relation=ANY($5::text[]))
 AND (NOT $6::boolean OR (m.from_citation,m.to_citation,m.relation,m.source)>($7,$8,$9,$10))
 ORDER BY m.from_citation,m.to_citation,m.relation,m.source
 LIMIT $11::bigint`

const mappingsHandleSQLV2 = `SELECT id,kind,from_code,from_version,from_citation,is_law,to_a,to_b,to_c,relation,source,resolved,from_version_id,to_version_id,law_release
 FROM (
  (SELECT m.id,m.kind,m.from_code,m.from_version,m.from_citation,(m.kind='control_law') AS is_law,
   coalesce(m.to_code,m.law_country) AS to_a,coalesce(m.to_version,m.law_document_key) AS to_b,coalesce(m.to_citation,m.law_anchor) AS to_c,
   m.relation,m.source,m.resolved,m.from_version_id,m.to_version_id,lb.rel AS law_release
   FROM control_mapping m LEFT JOIN mapping_law_basis lb ON lb.country=m.law_country
   WHERE m.from_code=$1 AND m.from_version=$2 AND m.from_citation=$3
   AND (cardinality($4::text[])=0 OR m.relation=ANY($4::text[]))
   AND (NOT $5::boolean OR (m.from_code,m.from_version,m.from_citation,(m.kind='control_law'),
    coalesce(m.to_code,m.law_country),coalesce(m.to_version,m.law_document_key),coalesce(m.to_citation,m.law_anchor),m.relation,m.source)
    >($6,$7,$8,$9::boolean,$10,$11,$12,$13,$14))
   ORDER BY m.from_code,m.from_version,m.from_citation,(m.kind='control_law'),
    coalesce(m.to_code,m.law_country),coalesce(m.to_version,m.law_document_key),coalesce(m.to_citation,m.law_anchor),m.relation,m.source
   LIMIT $15::bigint)
  UNION ALL
  (SELECT m.id,m.kind,m.from_code,m.from_version,m.from_citation,false AS is_law,
   m.to_code AS to_a,m.to_version AS to_b,m.to_citation AS to_c,
   m.relation,m.source,m.resolved,m.from_version_id,m.to_version_id,NULL::text AS law_release
   FROM control_mapping m
   WHERE m.to_code IS NOT NULL AND m.to_code=$1 AND m.to_version=$2 AND m.to_citation=$3
   AND (cardinality($4::text[])=0 OR m.relation=ANY($4::text[]))
   AND (NOT $5::boolean OR (m.from_code,m.from_version,m.from_citation,false,
    m.to_code,m.to_version,m.to_citation,m.relation,m.source)
    >($6,$7,$8,$9::boolean,$10,$11,$12,$13,$14))
   ORDER BY m.from_code,m.from_version,m.from_citation,
    m.to_code,m.to_version,m.to_citation,m.relation,m.source
   LIMIT $15::bigint)
 ) edges
 ORDER BY from_code,from_version,from_citation,is_law,to_a,to_b,to_c,relation,source
 LIMIT $15::bigint`

const mappingsPairSQLV2 = `SELECT m.id,m.kind,m.from_code,m.from_version,m.from_citation,false,
 m.to_code,m.to_version,m.to_citation,
 m.relation,m.source,m.resolved,m.from_version_id,m.to_version_id,NULL::text
 FROM control_mapping m
 WHERE m.to_code IS NOT NULL AND m.from_code=$1 AND m.from_version=$2 AND m.to_code=$3 AND m.to_version=$4
 AND (cardinality($5::text[])=0 OR m.relation=ANY($5::text[]))
 AND (NOT $6::boolean OR (m.from_citation,m.to_citation,m.relation,m.source)>($7,$8,$9,$10))
 ORDER BY m.from_citation,m.to_citation,m.relation,m.source
 LIMIT $11::bigint`

const mappingEvidenceSQL = `SELECT mapping_id,evidence,NULL::text FROM mapping_evidence
 WHERE licensed_version_ids <@ $1::bigint[] AND mapping_id=ANY($2::bigint[]) ORDER BY mapping_id`

const mappingEvidenceProvenanceSQL = `SELECT mapping_id,evidence,text_source FROM mapping_evidence
 WHERE licensed_version_ids <@ $1::bigint[] AND mapping_id=ANY($2::bigint[]) ORDER BY mapping_id`

func mappingQueriesFor(schemaVersion int) mappingQueries {
	if schemaVersion >= 2 {
		return mappingQueries{handle: mappingsHandleSQLV2, pair: mappingsPairSQLV2}
	}
	return mappingQueries{handle: mappingsHandleSQLV1, pair: mappingsPairSQLV1}
}

func evidenceSQLFor(schemaVersion int) string {
	if schemaVersion >= 2 {
		return mappingEvidenceProvenanceSQL
	}
	return mappingEvidenceSQL
}

func (e *Engine) loadMappingRows(ctx context.Context, tx pgx.Tx, r MappingsRequest, after []string, limit int) ([]mappingRow, error) {
	if e.mappingSQL.handle == "" || e.mappingSQL.pair == "" {
		return nil, ErrUnavailable
	}
	relations := r.Relations
	if relations == nil {
		relations = []string{}
	}
	key := make([]string, 9)
	copy(key, after)
	hasAfter := len(after) > 0
	var limitArg *int
	if limit > 0 {
		limitArg = &limit
	}
	var rows pgx.Rows
	var err error
	if r.Handle != "" {
		h, _ := parseHandle(r.Handle)
		rows, err = tx.Query(ctx, e.mappingSQL.handle, h.code, h.version, h.citation, relations, hasAfter,
			key[0], key[1], key[2], key[3] == "law_provision", key[4], key[5], key[6], key[7], key[8], limitArg)
	} else {
		from, _ := parseHandle(r.From)
		to, _ := parseHandle(r.To)
		rows, err = tx.Query(ctx, e.mappingSQL.pair, from.code, from.version, to.code, to.version, relations, hasAfter,
			key[2], key[6], key[7], key[8], limitArg)
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	defer rows.Close()
	var result []mappingRow
	for rows.Next() {
		var row mappingRow
		var isLaw bool
		var fromID, toID *int64
		var lawRelease *string
		row.key = make([]string, 9)
		if rows.Scan(&row.id, &row.value.Kind, &row.key[0], &row.key[1], &row.key[2], &isLaw, &row.key[4], &row.key[5], &row.key[6], &row.key[7], &row.key[8], &row.value.Resolved, &fromID, &toID, &lawRelease) != nil {
			return nil, ErrUnavailable
		}
		row.value.From = e.cachedMappingEnd(row.key[0:3], fromID)
		if isLaw {
			if lawRelease == nil || *lawRelease == "" {
				return nil, ErrUnavailable
			}
			row.key[3] = "law_provision"
			row.value.To = MappingEnd{Country: row.key[4], Key: row.key[5], Anchor: row.key[6], Release: *lawRelease}
		} else {
			row.key[3] = "control"
			row.value.To = e.cachedMappingEnd(row.key[4:7], toID)
		}
		row.value.Relation, row.value.Source = row.key[7], row.key[8]
		result = append(result, row)
	}
	if rows.Err() != nil {
		return nil, ErrUnavailable
	}
	return result, nil
}

func mappingEnd(key []string, title *string) MappingEnd {
	end := MappingEnd{Code: key[0], Version: key[1], Citation: key[2]}
	if title != nil {
		h := handle{key[0], key[1], key[2]}
		end.Handle, end.Version, end.Code, end.Title = h.String(), h.versionHandle(), "", *title
	}
	return end
}

func (e *Engine) mappingEvidence(ctx context.Context, tx pgx.Tx, page []mappingRow, p projection) error {
	if len(page) == 0 {
		return nil
	}
	ids := make([]int64, len(page))
	indices := map[int64]int{}
	for i, row := range page {
		ids[i], indices[row.id] = row.id, i
	}
	readable := p.readable
	if readable == nil {
		readable = []int64{}
	}
	if e.evidenceSQL == "" {
		return ErrUnavailable
	}
	rows, err := tx.Query(ctx, e.evidenceSQL, readable, ids)
	if err != nil {
		return ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var evidence string
		var source *string
		if rows.Scan(&id, &evidence, &source) != nil {
			return ErrUnavailable
		}
		i, found := indices[id]
		if !found {
			return ErrUnavailable
		}
		page[i].value.Evidence = evidence
		if source != nil && evidence != "" {
			page[i].value.TextSource = *source
		}
	}
	if rows.Err() != nil {
		return ErrUnavailable
	}
	return nil
}

func (e *Engine) cachedMappingEnd(key []string, versionID *int64) MappingEnd {
	if versionID != nil {
		if part := e.partitions[*versionID]; part != nil {
			if c := part.citations[key[2]]; c != nil {
				return mappingEnd(key, &c.title)
			}
		}
	}
	return mappingEnd(key, nil)
}
