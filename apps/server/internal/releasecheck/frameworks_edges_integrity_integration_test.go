//go:build integration

package releasecheck

import (
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/testpg"
)

func runFrameworksEdgeIntegritySubtests(t *testing.T, dump []byte, activator, reader testpg.Builder) {
	t.Helper()

	t.Run("restore_check_refuses_edge_source_version_outside_release", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
		var betaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1'`).Scan(&betaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-external','9.99','X-1','fw-beta','1','A-2','related','invented-external',NULL,$2,false)`, maxID+1, betaID); err != nil {
			t.Fatal(err)
		}
		_, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		assertSafeRefusal(t, err, "frameworks release-check edge source version: Go type serve.failure")
	})

	t.Run("restore_check_allows_unresolved_from_citation_in_release_version", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
		var betaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1'`).Scan(&betaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','1','MISSING-1','fw-beta','1','A-2','related','invented-cross',NULL,$2,false)`, maxID+1, betaID); err != nil {
			t.Fatal(err)
		}
		report, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		if err != nil {
			t.Fatalf("unresolved from_citation in release version failed: %v", err)
		}
		want := FrameworksSmoke{Status: "ok", SearchHits: 1, ReadItems: 1, MappingHandleChecks: 3, MappingPairChecks: 2, EdgeKindsPresent: 3}
		if report != want {
			t.Fatalf("smoke report=%+v, want %+v", report, want)
		}
	})

	for _, tc := range []struct {
		name string
		expr string
	}{
		{"unlicensed_version", "ARRAY[(SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1')]"},
		{"unknown_version_id", "ARRAY[999999::bigint]"},
		{"duplicate_dependency", "ARRAY[(SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'),(SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1')]"},
		{"null_dependency", "ARRAY[(SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'),NULL::bigint]"},
		{"multidimensional_dependency", "ARRAY[ARRAY[(SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1')]]"},
		{"empty_on_licensed_cross_version", "'{}'::bigint[]"},
	} {
		t.Run("restore_check_refuses_evidence_dependencies_"+tc.name, func(t *testing.T) {
			r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
			_, err := admin.Exec(t.Context(), `
 ALTER TABLE mapping_evidence DISABLE TRIGGER mapping_evidence_dependencies;
 UPDATE mapping_evidence SET licensed_version_ids=`+tc.expr+` WHERE kind='cross_version';
 ALTER TABLE mapping_evidence ENABLE TRIGGER mapping_evidence_dependencies;`)
			if err != nil {
				t.Fatal(err)
			}
			_, err = checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
			assertSafeRefusal(t, err, "frameworks release-check evidence dependencies: Go type serve.failure")
		})
	}

	t.Run("restore_check_refuses_evidence_dependencies_unsorted_licensed", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
		_, err := admin.Exec(t.Context(), `
 ALTER TABLE framework_version DISABLE TRIGGER framework_version_immutable;
 UPDATE framework_version SET access='licensed' WHERE framework_code='fw-beta' AND version='1';
 ALTER TABLE framework_version ENABLE TRIGGER framework_version_immutable;
 ALTER TABLE mapping_evidence DISABLE TRIGGER mapping_evidence_dependencies;
 UPDATE mapping_evidence SET licensed_version_ids=ARRAY[(SELECT max(id) FROM framework_version),(SELECT min(id) FROM framework_version)] WHERE kind='cross_version';
 ALTER TABLE mapping_evidence ENABLE TRIGGER mapping_evidence_dependencies;`)
		if err != nil {
			t.Fatal(err)
		}
		_, err = checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		assertSafeRefusal(t, err, "frameworks release-check evidence dependencies: Go type serve.failure")
	})

	t.Run("restore_check_refuses_evidence_dependencies_missing_target_licensed", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
		_, err := admin.Exec(t.Context(), `
 ALTER TABLE framework_version DISABLE TRIGGER framework_version_immutable;
 UPDATE framework_version SET access='licensed' WHERE framework_code='fw-beta' AND version='1';
 ALTER TABLE framework_version ENABLE TRIGGER framework_version_immutable;`)
		if err != nil {
			t.Fatal(err)
		}
		_, err = checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		assertSafeRefusal(t, err, "frameworks release-check evidence dependencies: Go type serve.failure")
	})

	t.Run("restore_check_refuses_evidence_dependencies_external_target_empty_set", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
		var betaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1'`).Scan(&betaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		extID := maxID + 1
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-beta','1','A-1','fw-external','9.99','X-1','related','invented-external',$2,NULL,false)`, extID, betaID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
 VALUES($1,'cross_version','Invented external cross-version quote','{}'::bigint[],NULL)`, extID); err != nil {
			t.Fatal(err)
		}
		_, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		assertSafeRefusal(t, err, "frameworks release-check evidence dependencies: Go type serve.failure")
	})

	t.Run("restore_check_passes_free_to_free_empty_evidence", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
		var withinID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM control_mapping WHERE kind='within_version' LIMIT 1`).Scan(&withinID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
 VALUES($1,'within_version','Invented free within-version quote','{}'::bigint[],NULL)`, withinID); err != nil {
			t.Fatal(err)
		}
		report, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		if err != nil {
			t.Fatalf("free-to-free empty evidence failed: %v", err)
		}
		want := FrameworksSmoke{Status: "ok", SearchHits: 1, ReadItems: 1, MappingHandleChecks: 3, MappingPairChecks: 2, EdgeKindsPresent: 3}
		if report != want {
			t.Fatalf("smoke report=%+v, want %+v", report, want)
		}
	})

	for _, tc := range []struct {
		name, tamper string
	}{
		{"missing_evidence", `DELETE FROM mapping_evidence WHERE kind='control_law'`},
		{"nonempty_dependencies", `
 ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_law_check;
 UPDATE mapping_evidence SET licensed_version_ids=ARRAY[(SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1')] WHERE kind='control_law'`},
		{"nonnull_text_source", `
 ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_law_check;
 UPDATE mapping_evidence SET text_source='ocr' WHERE kind='control_law'`},
		{"empty_evidence", `
 ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_law_check;
 UPDATE mapping_evidence SET evidence='' WHERE kind='control_law'`},
		{"two_evidence_rows", `
 ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_pkey;
 INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
  SELECT mapping_id,kind,'Invented duplicate verified law quote',licensed_version_ids,text_source FROM mapping_evidence WHERE kind='control_law'`},
		{"wrong_evidence_kind", `
 ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_mapping_fkey;
 UPDATE mapping_evidence SET kind='cross_version' WHERE kind='control_law'`},
	} {
		t.Run("restore_check_refuses_control_law_"+tc.name, func(t *testing.T) {
			r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
			if _, err := admin.Exec(t.Context(), tc.tamper); err != nil {
				t.Fatal(err)
			}
			_, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
			assertSafeRefusal(t, err, "frameworks release-check control law evidence: Go type serve.failure")
		})
	}

	for _, tc := range []struct {
		name, setup, stage, kind, tamper, want string
	}{
		{"edge_source_version_query_error", "", "integrity", "", `ALTER TABLE control_mapping RENAME COLUMN from_code TO invented_from_code`, "frameworks release-check edge source version: SQLSTATE 42703"},
		{"integrity_query_error", "", "integrity", "", `ALTER TABLE mapping_evidence RENAME TO invented_mapping_evidence`, "frameworks release-check evidence dependencies: SQLSTATE 42P01"},
		{"control_law_evidence_query_error", "", "integrity", "", `ALTER TABLE mapping_evidence RENAME COLUMN text_source TO invented_text_source`, "frameworks release-check control law evidence: SQLSTATE 42703"},
		{"mapping_targets_query_error", "", "targets", "", `ALTER TABLE control_mapping RENAME TO invented_control_mapping`, "frameworks release-check mapping targets: SQLSTATE 42P01"},
		{"mappings_handle_query_error", "", "handle", "within_version", `ALTER TABLE control_mapping RENAME TO invented_control_mapping`, "frameworks release-check mappings handle: Go type serve.failure"},
		{"mappings_pair_query_error", "", "pair", "within_version", `ALTER TABLE control_mapping RENAME TO invented_control_mapping`, "frameworks release-check mappings pair: Go type serve.failure"},
		{"absent_mappings_handle_query_error", `DELETE FROM mapping_evidence WHERE kind='within_version'; DELETE FROM control_mapping WHERE kind='within_version'`, "handle", "within_version", `ALTER TABLE control_mapping RENAME TO invented_control_mapping`, "frameworks release-check mappings handle: Go type serve.failure"},
		{"absent_mappings_pair_query_error", `DELETE FROM mapping_evidence WHERE kind='within_version'; DELETE FROM control_mapping WHERE kind='within_version'`, "pair", "within_version", `ALTER TABLE control_mapping RENAME TO invented_control_mapping`, "frameworks release-check mappings pair: Go type serve.failure"},
	} {
		t.Run("refuses_"+tc.name, func(t *testing.T) {
			r, admin, pool, client := restoredFixtureFromDump(t, dump, activator, reader)
			if tc.setup != "" {
				if _, err := admin.Exec(t.Context(), tc.setup); err != nil {
					t.Fatal(err)
				}
			}
			_, err := checkFrameworksDatabaseWith(t.Context(), pool, r.name, client, defaultMappingPageSize, func(stage, kind string) {
				if stage == tc.stage && kind == tc.kind {
					if _, execErr := admin.Exec(t.Context(), tc.tamper); execErr != nil {
						t.Fatal(execErr)
					}
				}
			}, parse.Default())
			assertSafeRefusal(t, err, tc.want)
		})
	}
}
