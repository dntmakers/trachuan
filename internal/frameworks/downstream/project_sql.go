package downstream

const requiredSchemaVersion = 2

const (
	releaseCheckSQL = `SELECT singleton, kind, rel, schema_version, versions_sealed
FROM release`

	lawBasisSQL = `SELECT b.country, b.rel
FROM mapping_law_basis b
WHERE EXISTS (
 SELECT 1 FROM control_mapping m
 WHERE m.kind = 'control_law' AND m.law_country = b.country
)
ORDER BY b.country COLLATE "C"`

	versionsSQL = `SELECT v.framework_code, v.version, f.name, f.publisher, v.language, v.released,
 v.ordinal, v.access, v.licence_kind, v.licence_url,
 v.supersedes_id, s.framework_code, s.version,
 v.amends_id, a.framework_code, a.version
FROM framework_version v
JOIN framework f ON f.code = v.framework_code
LEFT JOIN framework_version s ON s.id = v.supersedes_id
LEFT JOIN framework_version a ON a.id = v.amends_id
ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C"`

	licensedControlsSQL = `SELECT v.framework_code, v.version, c.citation, c.kind, c.ordinal, c.status, c.title,
 c.parent_id, p.citation,
 c.supersedes_id, sv.framework_code, sv.version, sc.citation,
 c.amends_id, av.framework_code, av.version, ac.citation
FROM control c
JOIN framework_version v ON v.id = c.version_id
LEFT JOIN control p ON p.id = c.parent_id AND p.version_id = c.version_id
LEFT JOIN control sc ON sc.id = c.supersedes_id
LEFT JOIN framework_version sv ON sv.id = sc.version_id
LEFT JOIN control ac ON ac.id = c.amends_id
LEFT JOIN framework_version av ON av.id = ac.version_id
WHERE v.access = 'licensed'
ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C", c.citation COLLATE "C"`

	freeControlsSQL = `SELECT v.framework_code, v.version, c.citation, c.kind, c.ordinal, c.status, c.title,
 c.parent_id, p.citation,
 c.supersedes_id, sv.framework_code, sv.version, sc.citation,
 c.amends_id, av.framework_code, av.version, ac.citation,
 t.control_id, t.title_original, t.body, t.notes, t.tables
FROM control c
JOIN framework_version v ON v.id = c.version_id
LEFT JOIN control p ON p.id = c.parent_id AND p.version_id = c.version_id
LEFT JOIN control sc ON sc.id = c.supersedes_id
LEFT JOIN framework_version sv ON sv.id = sc.version_id
LEFT JOIN control ac ON ac.id = c.amends_id
LEFT JOIN framework_version av ON av.id = ac.version_id
LEFT JOIN control_text t ON t.control_id = c.id
WHERE v.access = 'free'
ORDER BY v.framework_code COLLATE "C", v.version COLLATE "C", c.citation COLLATE "C"`

	edgesSQL = `SELECT m.id, m.kind,
 m.from_code, m.from_version, m.from_citation,
 m.to_code, m.to_version, m.to_citation,
 m.law_country, m.law_document_key, m.law_anchor,
 m.relation, m.source, m.resolved
FROM control_mapping m
ORDER BY m.from_code COLLATE "C", m.from_version COLLATE "C", m.from_citation COLLATE "C",
 (m.kind = 'control_law'),
 coalesce(m.to_code, m.law_country) COLLATE "C",
 coalesce(m.to_version, m.law_document_key) COLLATE "C",
 coalesce(m.to_citation, m.law_anchor) COLLATE "C",
 m.relation COLLATE "C", m.source COLLATE "C"`

	freeEdgeEvidenceSQL = `SELECT e.mapping_id, e.evidence
FROM mapping_evidence e
JOIN control_mapping m ON m.id = e.mapping_id AND m.kind = e.kind
JOIN framework_version fv ON fv.framework_code = m.from_code AND fv.version = m.from_version
JOIN framework_version tv ON tv.framework_code = m.to_code AND tv.version = m.to_version
WHERE m.kind IN ('within_version', 'cross_version')
 AND e.licensed_version_ids = '{}'::bigint[]
 AND fv.access = 'free'
 AND tv.access = 'free'
 AND e.evidence <> ''
ORDER BY e.mapping_id`

	lawEdgeEvidenceSQL = `SELECT e.mapping_id, e.evidence
FROM mapping_evidence e
JOIN control_mapping m ON m.id = e.mapping_id AND m.kind = e.kind
WHERE m.kind = 'control_law'
 AND e.licensed_version_ids = '{}'::bigint[]
 AND e.text_source IS NULL
 AND e.evidence <> ''
ORDER BY e.mapping_id`
)
