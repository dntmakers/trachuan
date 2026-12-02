//go:build integration

package frameworks

import (
	"context"
	"testing"
)

func TestSchemaTwo_TypedMappingEdgesAndLawBasis(t *testing.T) {
	conn := schemaDBVersion(t, 2)
	seedUnsealedVersion(t, conn, 2)
	ctx := context.Background()
	_, err := conn.Exec(ctx, `
 INSERT INTO control(id,version_id,ordinal,citation,citation_norm,kind,title,status) VALUES(3,1,2,'A.2','A.2','control','Our second alpha title','active');
 INSERT INTO mapping_law_basis(country,rel) VALUES('vn','20990101');
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved) VALUES
  (2,'within_version','fw-alpha','2.1','A.1','fw-alpha','2.1','A.2','moved-to','invented',1,1,true),
  (3,'cross_version','fw-alpha','2.1','A.1','fw-beta','2.0','B.9','equivalent','invented',1,NULL,false);
 INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved) VALUES
  (4,'control_law','fw-alpha','2.1','A.1','vn','vn:vbpl:1','dieu-5/diem-đ','related','reviewed-knowledge',1,true);
 UPDATE release SET versions_sealed=true;
 INSERT INTO mapping_evidence(mapping_id,evidence,licensed_version_ids,text_source) VALUES(4,'Invented law quote','{}',NULL);`)
	if err != nil {
		t.Fatal(err)
	}

	for _, idx := range []string{"control_mapping_control_key", "control_mapping_law_key", "control_mapping_to", "control_mapping_from", "control_mapping_version_pair"} {
		var exists bool
		if err := conn.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_indexes WHERE schemaname='public' AND tablename='control_mapping' AND indexname=$1)`, idx).Scan(&exists); err != nil || !exists {
			t.Fatalf("missing schema 2 index %s: %v", idx, err)
		}
	}

	cases := map[string]violationCase{
		"law basis country form": {
			`INSERT INTO mapping_law_basis(country,rel) VALUES('VN','20990101')`,
			"23514", "mapping_law_basis_country_check",
		},
		"law basis rel form": {
			`INSERT INTO mapping_law_basis(country,rel) VALUES('us','bad')`,
			"23514", "mapping_law_basis_rel_check",
		},
		"unknown kind": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'unknown','fw-alpha','2.1','A.1','fw-beta','1.0','B.1','related','invented-2',1,2,true)`,
			"23514", "control_mapping_kind_check",
		},
		"control target with law field": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,law_country,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'cross_version','fw-alpha','2.1','A.1','fw-beta','1.0','B.1','vn','related','invented-2',1,2,true)`,
			"23514", "control_mapping_target_check",
		},
		"law target with control field": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','fw-beta','vn','vn:vbpl:2','dieu-1','related','reviewed-knowledge',1,true)`,
			"23514", "control_mapping_target_check",
		},
		"law target with to_version_id": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','vn','vn:vbpl:2','dieu-1','related','reviewed-knowledge',1,2,true)`,
			"23514", "control_mapping_target_check",
		},
		"law target unresolved": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','vn','vn:vbpl:2','dieu-1','related','reviewed-knowledge',1,false)`,
			"23514", "control_mapping_resolved_check",
		},
		"law target missing from_version_id": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','vn','vn:vbpl:2','dieu-1','related','reviewed-knowledge',NULL,true)`,
			"23514", "control_mapping_resolved_check",
		},
		"within_version across editions": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'within_version','fw-alpha','2.1','A.1','fw-beta','1.0','B.1','related','invented-2',1,2,true)`,
			"23514", "control_mapping_versions_check",
		},
		"cross_version same edition": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'cross_version','fw-alpha','2.1','A.1','fw-alpha','2.1','A.2','related','invented-2',1,1,true)`,
			"23514", "control_mapping_versions_check",
		},
		"within_version self link": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'within_version','fw-alpha','2.1','A.1','fw-alpha','2.1','A.1','related','invented-2',1,1,true)`,
			"23514", "control_mapping_self_check",
		},
		"within_version relation": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'within_version','fw-alpha','2.1','A.1','fw-alpha','2.1','A.2','equivalent','invented-2',1,1,true)`,
			"23514", "control_mapping_relation_check",
		},
		"cross_version relation": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'cross_version','fw-alpha','2.1','A.1','fw-beta','1.0','B.1','moved-to','invented-2',1,2,true)`,
			"23514", "control_mapping_relation_check",
		},
		"control_law relation": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','vn','vn:vbpl:2','dieu-1','equivalent','reviewed-knowledge',1,true)`,
			"23514", "control_mapping_relation_check",
		},
		"law country form": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','VN','vn:vbpl:2','dieu-1','related','reviewed-knowledge',1,true)`,
			"23514", "control_mapping_law_country_check",
		},
		"law document key prefix": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','vn','th:vbpl:2','dieu-1','related','reviewed-knowledge',1,true)`,
			"23514", "control_mapping_law_document_key_check",
		},
		"law anchor ambiguous suffix": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','vn','vn:vbpl:2','dieu-5~2','related','reviewed-knowledge',1,true)`,
			"23514", "control_mapping_law_anchor_check",
		},
		"law country missing basis": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','us','us:doc:1','sec-1','related','reviewed-knowledge',1,true)`,
			"23503", "control_mapping_law_basis_fkey",
		},
		"duplicate control target": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES(10,'within_version','fw-alpha','2.1','A.1','fw-alpha','2.1','A.2','moved-to','invented',1,1,true)`,
			"23505", "control_mapping_control_key",
		},
		"duplicate law target": {
			`INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES(10,'control_law','fw-alpha','2.1','A.1','vn','vn:vbpl:1','dieu-5/diem-đ','related','reviewed-knowledge',1,true)`,
			"23505", "control_mapping_law_key",
		},
		"law evidence non-empty dependency": {
			`UPDATE mapping_evidence SET licensed_version_ids='{1}' WHERE mapping_id=4`,
			"23514", "mapping_evidence_dependencies",
		},
		"law evidence text_source": {
			`UPDATE mapping_evidence SET text_source='ocr' WHERE mapping_id=4`,
			"23514", "mapping_evidence_dependencies",
		},
		"law evidence empty quote": {
			`UPDATE mapping_evidence SET evidence='' WHERE mapping_id=4`,
			"23514", "mapping_evidence_dependencies",
		},
		"law evidence duplicate": {
			`INSERT INTO mapping_evidence(mapping_id,evidence,licensed_version_ids,text_source) VALUES(4,'Another quote','{}',NULL)`,
			"23505", "mapping_evidence_pkey",
		},
	}
	runViolations(t, conn, cases)
}
