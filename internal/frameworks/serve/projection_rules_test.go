package serve

import "strings"

type statementRule struct{ kind, sql string }

func projectionRules() map[string]statementRule {
	rules := []statementRule{
		{"transaction", `begin isolation level repeatable read read only`},
		{"transaction", `commit`},
		{"transaction", `rollback`},
		{"transaction", `SELECT set_config('statement_timeout','2000',true),
 set_config('plan_cache_mode','force_custom_plan',true),set_config('enable_seqscan','off',true),
 set_config('enable_indexscan','on',true),set_config('enable_bitmapscan','on',true)`},
		{"projected", `SELECT id,version_id,control_id,ordinal,token_count,1-(embedding <=> $2::vector)
 FROM body_chunk WHERE version_id=ANY($1::bigint[])`},
		{"reduced", `SELECT id,version_id,control_id,0,token_count,1-(embedding <=> $2::vector)
 FROM public_chunk WHERE version_id=ANY($1::bigint[])`},
		{"projected", `SELECT t.control_id,CASE WHEN s.fits AND octet_length(b.content)<=$3 THEN t.title_original ELSE '' END,CASE WHEN s.fits AND octet_length(b.content)<=$3 THEN b.content ELSE '' END,(SELECT s.text_source FROM source_file s WHERE s.version_id=c.version_id AND s.text_source IN ('ocr','ocr_agent_corrected')) FROM control_text t
 JOIN control c ON c.id=t.control_id JOIN body_chunk b ON b.control_id=c.id AND b.version_id=c.version_id
 CROSS JOIN LATERAL (SELECT greatest(coalesce(octet_length(t.title_original),0)::bigint+coalesce(octet_length(t.body),0)
 +coalesce(octet_length(array_to_string(t.notes,'')),0)+coalesce(octet_length(array_to_string(t.tables,'')),0),
 coalesce(cardinality(t.notes),0)::bigint+coalesce(cardinality(t.tables),0))<=$3 AS fits OFFSET 0) s
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=ANY($2::bigint[]) AND b.id=ANY($4::bigint[])`},
		{"projected", `SELECT t.control_id,CASE WHEN s.fits THEN t.title_original ELSE '' END,CASE WHEN s.fits THEN t.body ELSE '' END,(SELECT s.text_source FROM source_file s WHERE s.version_id=c.version_id AND s.text_source IN ('ocr','ocr_agent_corrected')) FROM control_text t JOIN control c ON c.id=t.control_id
 CROSS JOIN LATERAL (SELECT greatest(coalesce(octet_length(t.title_original),0)::bigint+coalesce(octet_length(t.body),0)
 +coalesce(octet_length(array_to_string(t.notes,'')),0)+coalesce(octet_length(array_to_string(t.tables,'')),0),
 coalesce(cardinality(t.notes),0)::bigint+coalesce(cardinality(t.tables),0))<=$3 AS fits OFFSET 0) s
 WHERE c.version_id=ANY($1::bigint[]) AND c.id=ANY($2::bigint[])`},
		{"gaps", `SELECT g.kind,'fw:'||v.framework_code||':'||v.version,g.subject,g.detail
 FROM quality_gap g JOIN framework_version v ON v.id=g.version_id
 WHERE g.version_id=ANY($1::bigint[]) AND (g.class='public' OR (g.class='text' AND g.version_id=ANY($2::bigint[])))
 ORDER BY g.kind COLLATE "C",v.framework_code COLLATE "C",v.version COLLATE "C",g.subject COLLATE "C",g.detail COLLATE "C"`},
	}
	indexed := map[string]statementRule{}
	rules = append(rules, operationProjectionRules()...)
	for _, rule := range rules {
		indexed[normalizeSQL(rule.sql)] = rule
	}
	return indexed
}

func normalizeSQL(sql string) string { return strings.Join(strings.Fields(sql), " ") }
