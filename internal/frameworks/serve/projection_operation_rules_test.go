package serve

func operationProjectionRules() []statementRule {
	return []statementRule{
		{"projected", `SELECT s.fits,CASE WHEN s.fits THEN t.title_original ELSE '' END,CASE WHEN s.fits THEN t.body ELSE '' END,
 CASE WHEN s.fits THEN t.notes ELSE '{}' END,CASE WHEN s.fits THEN t.tables ELSE '{}' END,(SELECT s.text_source FROM source_file s WHERE s.version_id=c.version_id AND s.text_source IN ('ocr','ocr_agent_corrected')) FROM control_text t JOIN control c ON c.id=t.control_id
 CROSS JOIN LATERAL (SELECT greatest(coalesce(octet_length(t.title_original),0)::bigint+coalesce(octet_length(t.body),0)
 +coalesce(octet_length(array_to_string(t.notes,'')),0)+coalesce(octet_length(array_to_string(t.tables,'')),0),
 coalesce(cardinality(t.notes),0)::bigint+coalesce(cardinality(t.tables),0))<=$3 AS fits OFFSET 0) s
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=$2`},
		{"projected", `SELECT s.fits,CASE WHEN s.fits THEN t.title_original ELSE '' END,CASE WHEN s.fits THEN t.body ELSE '' END,
 CASE WHEN s.fits THEN t.notes ELSE '{}' END,CASE WHEN s.fits THEN t.tables ELSE '{}' END,(SELECT s.text_source FROM source_file s WHERE s.version_id=c.version_id AND s.text_source IN ('ocr','ocr_agent_corrected')),CASE WHEN octet_length(t.body_blocks::text)>$4 THEN '' ELSE t.body_blocks::text END FROM control_text t JOIN control c ON c.id=t.control_id
 CROSS JOIN LATERAL (SELECT greatest(coalesce(octet_length(t.title_original),0)::bigint+coalesce(octet_length(t.body),0)
 +coalesce(octet_length(array_to_string(t.notes,'')),0)+coalesce(octet_length(array_to_string(t.tables,'')),0),
 coalesce(cardinality(t.notes),0)::bigint+coalesce(cardinality(t.tables),0))<=$3 AS fits OFFSET 0) s
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=$2`},
		{"public", `SELECT id,kind,from_code,from_version,from_citation,is_law,to_a,to_b,to_c,relation,source,resolved,from_version_id,to_version_id,law_release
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
 LIMIT $15::bigint`},
		{"public", `SELECT m.id,'cross_version'::text,m.from_code,m.from_version,m.from_citation,false,
 m.to_code,m.to_version,m.to_citation,
 m.relation,m.source,m.resolved,m.from_version_id,m.to_version_id,NULL::text
 FROM control_mapping m
 WHERE m.to_code IS NOT NULL AND m.from_code=$1 AND m.from_version=$2 AND m.to_code=$3 AND m.to_version=$4
 AND (cardinality($5::text[])=0 OR m.relation=ANY($5::text[]))
 AND (NOT $6::boolean OR (m.from_citation,m.to_citation,m.relation,m.source)>($7,$8,$9,$10))
 ORDER BY m.from_citation,m.to_citation,m.relation,m.source
 LIMIT $11::bigint`},
		{"public", `SELECT id,kind,from_code,from_version,from_citation,is_law,to_a,to_b,to_c,relation,source,resolved,from_version_id,to_version_id,law_release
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
 LIMIT $15::bigint`},
		{"public", `SELECT m.id,m.kind,m.from_code,m.from_version,m.from_citation,false,
 m.to_code,m.to_version,m.to_citation,
 m.relation,m.source,m.resolved,m.from_version_id,m.to_version_id,NULL::text
 FROM control_mapping m
 WHERE m.to_code IS NOT NULL AND m.from_code=$1 AND m.from_version=$2 AND m.to_code=$3 AND m.to_version=$4
 AND (cardinality($5::text[])=0 OR m.relation=ANY($5::text[]))
 AND (NOT $6::boolean OR (m.from_citation,m.to_citation,m.relation,m.source)>($7,$8,$9,$10))
 ORDER BY m.from_citation,m.to_citation,m.relation,m.source
 LIMIT $11::bigint`},
		{"projected", `SELECT mapping_id,evidence,NULL::text FROM mapping_evidence
 WHERE licensed_version_ids <@ $1::bigint[] AND mapping_id=ANY($2::bigint[]) ORDER BY mapping_id`},
		{"projected", `SELECT mapping_id,evidence,text_source FROM mapping_evidence
 WHERE licensed_version_ids <@ $1::bigint[] AND mapping_id=ANY($2::bigint[]) ORDER BY mapping_id`},
		{"projected", `SELECT version_id,name,text_source,text_complete FROM source_file
 WHERE version_id=ANY($1::bigint[]) ORDER BY version_id,name,sha256`},
		{"gaps", `SELECT g.kind,'fw:'||v.framework_code||':'||v.version,g.subject,g.detail
 FROM quality_gap g JOIN framework_version v ON v.id=g.version_id
 WHERE g.version_id=ANY($1::bigint[]) AND (g.class='public' OR (g.class='text' AND g.version_id=ANY($2::bigint[])))
 AND ($3::text='' OR g.kind=$3)
 AND (NOT $4::boolean OR (g.kind,('fw:'||v.framework_code||':'||v.version) COLLATE "C",g.subject,g.detail)>($5,$6,$7,$8))
 ORDER BY g.kind COLLATE "C",('fw:'||v.framework_code||':'||v.version) COLLATE "C",g.subject COLLATE "C",g.detail COLLATE "C" LIMIT 201`},
	}
}
