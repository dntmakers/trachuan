package frameworks

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const SchemaVersion = 1

var ErrUnsupportedSchemaVersion = errors.New("unsupported frameworks schema version")

type ddlVersion struct {
	textSources         []string
	evidenceTextSources []string
	typedEdges          bool
}

const (
	mappingConstraintsV1 = ` CONSTRAINT control_mapping_tuple_key UNIQUE (from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source),
 CONSTRAINT control_mapping_from_version_fkey FOREIGN KEY (from_code,from_version,from_version_id) REFERENCES framework_version(framework_code,version,id),
 CONSTRAINT control_mapping_to_version_fkey FOREIGN KEY (to_code,to_version,to_version_id) REFERENCES framework_version(framework_code,version,id),
 CONSTRAINT control_mapping_from_control_fkey FOREIGN KEY (from_version_id,from_citation) REFERENCES control(version_id,citation),
 CONSTRAINT control_mapping_to_control_fkey FOREIGN KEY (to_version_id,to_citation) REFERENCES control(version_id,citation),
 CONSTRAINT control_mapping_resolved_check CHECK (resolved = (from_version_id IS NOT NULL AND to_version_id IS NOT NULL)),
 CONSTRAINT control_mapping_versions_check CHECK (from_code <> to_code OR from_version <> to_version)`

	lawBasisTableV2 = `CREATE TABLE IF NOT EXISTS mapping_law_basis (
 country text COLLATE "C" PRIMARY KEY CONSTRAINT mapping_law_basis_country_check CHECK (country ~ '^[a-z]{2}$'),
 rel text COLLATE "C" NOT NULL CONSTRAINT mapping_law_basis_rel_check CHECK (rel ~ '^[0-9]{8}(_[0-9]{1,2})?$')
);

`

	mappingKindColumnV2 = "\n kind text COLLATE \"C\" NOT NULL CONSTRAINT control_mapping_kind_check CHECK (kind IN ('within_version','cross_version','control_law')),"

	mappingLawColumnsV2 = `
 law_country text COLLATE "C" CONSTRAINT control_mapping_law_country_check CHECK (law_country ~ '^[a-z]{2}$'),
 law_document_key text COLLATE "C",
 law_anchor text COLLATE "C" CONSTRAINT control_mapping_law_anchor_check CHECK (
  (law_anchor COLLATE "pg_unicode_fast") ~ '^[a-z]+-[^/[:space:][:cntrl:]~]+(/[a-z]+-[^/[:space:][:cntrl:]~]+)*$' AND
  law_anchor = lower(law_anchor COLLATE "pg_unicode_fast") COLLATE "C"
 ),`

	mappingConstraintsV2 = ` CONSTRAINT control_mapping_id_kind_key UNIQUE (id,kind),
 CONSTRAINT control_mapping_from_version_fkey FOREIGN KEY (from_code,from_version,from_version_id) REFERENCES framework_version(framework_code,version,id),
 CONSTRAINT control_mapping_to_version_fkey FOREIGN KEY (to_code,to_version,to_version_id) REFERENCES framework_version(framework_code,version,id),
 CONSTRAINT control_mapping_from_control_fkey FOREIGN KEY (from_version_id,from_citation) REFERENCES control(version_id,citation),
 CONSTRAINT control_mapping_to_control_fkey FOREIGN KEY (to_version_id,to_citation) REFERENCES control(version_id,citation),
 CONSTRAINT control_mapping_law_basis_fkey FOREIGN KEY (law_country) REFERENCES mapping_law_basis(country),
 CONSTRAINT control_mapping_target_check CHECK (
  (kind IN ('within_version','cross_version') AND to_code IS NOT NULL AND to_version IS NOT NULL AND to_citation IS NOT NULL AND law_country IS NULL AND law_document_key IS NULL AND law_anchor IS NULL) OR
  (kind = 'control_law' AND to_code IS NULL AND to_version IS NULL AND to_citation IS NULL AND to_version_id IS NULL AND law_country IS NOT NULL AND law_document_key IS NOT NULL AND law_anchor IS NOT NULL)
 ),
 CONSTRAINT control_mapping_law_document_key_check CHECK (
  law_document_key IS NULL OR ((law_document_key COLLATE "pg_unicode_fast") ~ '^[a-z]{2}:[^[:space:][:cntrl:]#/?\\]+$' AND left(law_document_key,3) = law_country||':')
 ),
 CONSTRAINT control_mapping_relation_check CHECK (
  (kind = 'within_version' AND relation IN ('related','moved-to','incorporated-into')) OR
  (kind = 'cross_version' AND relation IN ('equivalent','subset','superset','intersects','related')) OR
  (kind = 'control_law' AND relation = 'related')
 ),
 CONSTRAINT control_mapping_resolved_check CHECK (
  (kind IN ('within_version','cross_version') AND resolved = (from_version_id IS NOT NULL AND to_version_id IS NOT NULL)) OR
  (kind = 'control_law' AND resolved AND from_version_id IS NOT NULL)
 ),
 CONSTRAINT control_mapping_versions_check CHECK (
  kind = 'control_law' OR
  (kind = 'within_version' AND from_code = to_code AND from_version = to_version) OR
  (kind = 'cross_version' AND (from_code <> to_code OR from_version <> to_version))
 ),
 CONSTRAINT control_mapping_self_check CHECK (
  kind <> 'within_version' OR upper(replace(from_citation,' ','')) <> upper(replace(to_citation,' ',''))
 )`

	evidenceConstraintsV2 = `,
 CONSTRAINT mapping_evidence_mapping_fkey FOREIGN KEY (mapping_id,kind) REFERENCES control_mapping(id,kind),
 CONSTRAINT mapping_evidence_law_check CHECK (
  kind <> 'control_law' OR (licensed_version_ids = '{}'::bigint[] AND text_source IS NULL AND evidence <> '')
 )`

	mappingIndexesV1 = `CREATE INDEX IF NOT EXISTS control_mapping_to ON control_mapping (to_code,to_version,to_citation);`

	mappingIndexesV2 = `CREATE UNIQUE INDEX IF NOT EXISTS control_mapping_control_key ON control_mapping (from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source) WHERE kind IN ('within_version','cross_version');
CREATE UNIQUE INDEX IF NOT EXISTS control_mapping_law_key ON control_mapping (from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source) WHERE kind = 'control_law';
CREATE INDEX IF NOT EXISTS control_mapping_to ON control_mapping (to_code,to_version,to_citation) WHERE to_code IS NOT NULL;
CREATE INDEX IF NOT EXISTS control_mapping_from ON control_mapping (from_code,from_version,from_citation,(kind = 'control_law'),coalesce(to_code,law_country),coalesce(to_version,law_document_key),coalesce(to_citation,law_anchor),relation,source);
CREATE INDEX IF NOT EXISTS control_mapping_version_pair ON control_mapping (from_code,from_version,to_code,to_version,from_citation,to_citation,relation,source) WHERE to_code IS NOT NULL;`
)

func SupportedSchemaVersions() []int { return []int{1, 2} }

func ddlFor(version int) (ddlVersion, error) {
	sources := []string{"structured", "pdf_text", "ocr"}
	switch version {
	case 1:
		return ddlVersion{textSources: sources}, nil
	case 2:
		return ddlVersion{
			textSources:         append(sources, "ocr_agent_corrected"),
			evidenceTextSources: []string{"ocr", "ocr_agent_corrected"},
			typedEdges:          true,
		}, nil
	}
	return ddlVersion{}, fmt.Errorf("frameworks schema version %d: %w", version, ErrUnsupportedSchemaVersion)
}

func (d ddlVersion) render(sql string, version int) string {
	provenance := ""
	if len(d.evidenceTextSources) > 0 {
		provenance = ",\n text_source text CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN (" + sqlList(d.evidenceTextSources) + "))"
	}
	lawBasis, kindCol, toNotNull, lawCols := "", "", " NOT NULL", ""
	relInline := " CONSTRAINT control_mapping_relation_check CHECK (relation IN ('equivalent','subset','superset','intersects','related'))"
	constraints := mappingConstraintsV1
	evMappingFKey := " CONSTRAINT mapping_evidence_mapping_fkey REFERENCES control_mapping(id)"
	evKindCol, evConstraints := "", ""
	if d.typedEdges {
		lawBasis = lawBasisTableV2
		kindCol = mappingKindColumnV2
		toNotNull = ""
		lawCols = mappingLawColumnsV2
		relInline = ""
		constraints = mappingConstraintsV2
		evMappingFKey = ""
		evKindCol = "\n kind text COLLATE \"C\" NOT NULL,"
		evConstraints = evidenceConstraintsV2
	}
	return strings.NewReplacer(
		"{{schema_version}}", strconv.Itoa(version),
		"{{text_sources}}", sqlList(d.textSources),
		"{{evidence_provenance}}", provenance,
		"{{law_basis_table}}", lawBasis,
		"{{mapping_kind_column}}", kindCol,
		"{{mapping_to_not_null}}", toNotNull,
		"{{mapping_law_columns}}", lawCols,
		"{{mapping_relation_inline}}", relInline,
		"{{mapping_constraints}}", constraints,
		"{{evidence_mapping_fkey}}", evMappingFKey,
		"{{evidence_kind_column}}", evKindCol,
		"{{evidence_constraints}}", evConstraints,
	).Replace(sql)
}

func (d ddlVersion) renderIndexes(sql string) string {
	mappingIndexes := mappingIndexesV1
	if d.typedEdges {
		mappingIndexes = mappingIndexesV2
	}
	return strings.ReplaceAll(sql, "{{control_mapping_indexes}}", mappingIndexes)
}

func sqlList(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = "'" + value + "'"
	}
	return strings.Join(quoted, ",")
}
