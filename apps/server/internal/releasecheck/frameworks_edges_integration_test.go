//go:build integration

package releasecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	"danny.vn/trachuan/internal/embedding"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func assertNoProtectedContent(t *testing.T, text string) {
	t.Helper()
	for _, marker := range []string{
		"fw-alpha", "fw-beta", "fw-external", "9.99", "A-1", "A-2", "A-3", "A 1/2:3", "X-1", "MISSING-1",
		"vn:vbpl:1", "dieu-5", "Invented", "licensed cross-version quote", "verified law quote",
		"external cross-version quote", "nist-oscal", "invented-cross", "invented-external",
		"reviewed-knowledge", "mapping_evidence", "control_mapping", "licensed_version_ids",
		"invented_mapping_evidence", "invented_control_mapping", "text_source", "invented_text_source",
		"from_code", "invented_from_code",
	} {
		if strings.Contains(text, marker) {
			t.Fatalf("protected marker %q leaked into %q", marker, text)
		}
	}
}

func assertSafeRefusal(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want {
		t.Fatalf("got err=%v, want %q", err, want)
	}
	if errors.Unwrap(err) != nil {
		t.Fatal("retained unsafe error chain")
	}
	assertNoProtectedContent(t, fmt.Sprintf("%+v %#v", err, err))
}

func openRestoredAdmin(t *testing.T, r *frameworksRestore) *pgx.Conn {
	t.Helper()
	restoredURL := *r.base
	restoredURL.Path = "/" + r.name
	conn, err := pgx.Connect(t.Context(), restoredURL.String())
	if err != nil {
		t.Fatal("connect restored admin")
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func restoredFixtureFromDump(t *testing.T, dump []byte, activator, reader testpg.Builder) (*frameworksRestore, *pgx.Conn, *pgxpool.Pool, *embedding.Client) {
	t.Helper()
	rel := testpg.Release(t)
	r := newFrameworksRestore(t, 2, rel, activator, reader)
	pool := r.restoreAndGrant(t, dump)
	admin := openRestoredAdmin(t, r)
	if _, err := admin.Exec(t.Context(), `UPDATE release SET rel=$1`, rel); err != nil {
		t.Fatal(err)
	}
	client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
	return r, admin, pool, client
}

func TestFrameworksReleaseCheck_TypedEdgesAndRestoreIntegrity(t *testing.T) {
	buildRel := testpg.Release(t)
	source := frameworkBuildFixture(t, buildRel)
	if _, err := source.Exec(t.Context(), `CREATE EXTENSION IF NOT EXISTS ltree`); err != nil {
		t.Fatal(err)
	}
	dumper := newFrameworksRestore(t, 2, buildRel)
	dump := dumper.dump(t, source)

	t.Run("smoke_passes_all_three_kinds", func(t *testing.T) {
		r, _, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
		report, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		if err != nil {
			t.Fatalf("smoke failed: %v", err)
		}
		want := FrameworksSmoke{Status: "ok", SearchHits: 1, ReadItems: 1, MappingHandleChecks: 3, MappingPairChecks: 2, EdgeKindsPresent: 3}
		if report != want {
			t.Fatalf("smoke report=%+v, want %+v", report, want)
		}
		raw, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		assertNoProtectedContent(t, string(raw))
	})

	t.Run("smoke_handles_encoded_citation_space_slash_colon", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
		var betaID, maxControlID, maxMappingID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1'`).Scan(&betaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control`).Scan(&maxControlID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxMappingID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO control(id,version_id,parent_id,ordinal,citation,citation_norm,kind,title,status)
 VALUES($1,$2,NULL,99,'A 1/2:3','A1/2:3','control','Invented encoded citation','active')`, maxControlID+1, betaID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_text(control_id,title_original,body,notes,tables) VALUES($1,'Invented','Invented','{}','{}')`, maxControlID+1); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind='within_version'; DELETE FROM control_mapping WHERE kind='within_version'`); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'within_version','fw-beta','1','A 1/2:3','fw-beta','1','A-2','related','nist-oscal',$2,$2,true)`, maxMappingID+1, betaID); err != nil {
			t.Fatal(err)
		}
		report, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		if err != nil {
			t.Fatalf("encoded citation smoke failed: %v", err)
		}
		want := FrameworksSmoke{Status: "ok", SearchHits: 1, ReadItems: 1, MappingHandleChecks: 3, MappingPairChecks: 2, EdgeKindsPresent: 3}
		if report != want {
			t.Fatalf("smoke report=%+v, want %+v", report, want)
		}
	})

	t.Run("smoke_picks_in_release_cross_version_over_earlier_external", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
		var alphaID, betaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'`).Scan(&alphaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1'`).Scan(&betaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind='cross_version'; DELETE FROM control_mapping WHERE kind='cross_version'`); err != nil {
			t.Fatal(err)
		}
		extID, inRelID := maxID+1, maxID+2
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','1','A-1','fw-external','9.99','X-1','related','invented-external',$2,NULL,false)`, extID, alphaID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','1','A-1','fw-beta','1','A-1','equivalent','invented-cross',$2,$3,true)`, inRelID, alphaID, betaID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
 VALUES($1,'cross_version','Invented licensed cross-version quote',ARRAY[$2::bigint],NULL)`, inRelID, alphaID); err != nil {
			t.Fatal(err)
		}
		report, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		if err != nil {
			t.Fatalf("in-release priority smoke failed: %v", err)
		}
		want := FrameworksSmoke{Status: "ok", SearchHits: 1, ReadItems: 1, MappingHandleChecks: 3, MappingPairChecks: 2, EdgeKindsPresent: 3}
		if report != want {
			t.Fatalf("smoke report=%+v, want %+v", report, want)
		}
	})

	t.Run("smoke_passes_external_cross_version_handle_only", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
		var alphaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'`).Scan(&alphaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind='cross_version'; DELETE FROM control_mapping WHERE kind='cross_version'`); err != nil {
			t.Fatal(err)
		}
		extID := maxID + 1
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','1','A-1','fw-external','9.99','X-1','related','invented-external',$2,NULL,false)`, extID, alphaID); err != nil {
			t.Fatal(err)
		}
		report, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
		if err != nil {
			t.Fatalf("external cross-version smoke failed: %v", err)
		}
		want := FrameworksSmoke{Status: "ok", SearchHits: 1, ReadItems: 1, MappingHandleChecks: 3, MappingPairChecks: 1, EdgeKindsPresent: 3}
		if report != want {
			t.Fatalf("smoke report=%+v, want %+v", report, want)
		}
	})

	t.Run("smoke_finds_picked_edge_with_page_size_one", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
		var alphaID, betaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'`).Scan(&alphaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1'`).Scan(&betaID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind='within_version'; DELETE FROM control_mapping WHERE kind='within_version'`); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','1','A-1','fw-beta','1','A-2','related','invented-cross',$2,$3,true)`, maxID+1, alphaID, betaID); err != nil {
			t.Fatal(err)
		}
		report, err := checkFrameworksDatabaseWith(t.Context(), pool, r.name, client, 1, nil, parse.Default())
		if err != nil {
			t.Fatalf("paged smoke failed: %v", err)
		}
		want := FrameworksSmoke{Status: "ok", SearchHits: 1, ReadItems: 1, MappingHandleChecks: 3, MappingPairChecks: 2, EdgeKindsPresent: 2}
		if report != want {
			t.Fatalf("smoke report=%+v, want %+v", report, want)
		}
	})

	for _, tc := range []struct {
		name, kind string
	}{
		{"without_within_version", "within_version"},
		{"without_cross_version", "cross_version"},
		{"without_control_law", "control_law"},
	} {
		t.Run("smoke_passes_"+tc.name, func(t *testing.T) {
			r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
			if _, err := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind=$1`, tc.kind); err != nil {
				t.Fatal(err)
			}
			if _, err := admin.Exec(t.Context(), `DELETE FROM control_mapping WHERE kind=$1`, tc.kind); err != nil {
				t.Fatal(err)
			}
			report, err := checkFrameworksDatabase(t.Context(), pool, r.name, client, parse.Default())
			if err != nil {
				t.Fatalf("smoke %s failed: %v", tc.name, err)
			}
			want := FrameworksSmoke{Status: "ok", SearchHits: 1, ReadItems: 1, MappingHandleChecks: 3, MappingPairChecks: 2, EdgeKindsPresent: 2}
			if report != want {
				t.Fatalf("smoke report=%+v, want %+v", report, want)
			}
		})
	}

	for _, targetKind := range []string{"within_version", "cross_version", "control_law"} {
		t.Run("smoke_refuses_missing_from_handle_"+targetKind, func(t *testing.T) {
			r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
			_, err := checkFrameworksDatabaseWith(t.Context(), pool, r.name, client, defaultMappingPageSize, func(stage, kind string) {
				if stage == "handle" && kind == targetKind {
					if _, execErr := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind=$1`, targetKind); execErr != nil {
						t.Fatal(execErr)
					}
					if _, execErr := admin.Exec(t.Context(), `DELETE FROM control_mapping WHERE kind=$1`, targetKind); execErr != nil {
						t.Fatal(execErr)
					}
				}
			}, parse.Default())
			assertSafeRefusal(t, err, "frameworks release-check mappings handle result: Go type serve.failure")
		})
	}

	for _, targetKind := range []string{"within_version", "cross_version"} {
		t.Run("smoke_refuses_missing_from_pair_"+targetKind, func(t *testing.T) {
			r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
			_, err := checkFrameworksDatabaseWith(t.Context(), pool, r.name, client, defaultMappingPageSize, func(stage, kind string) {
				if stage == "pair" && kind == targetKind {
					if _, execErr := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind=$1`, targetKind); execErr != nil {
						t.Fatal(execErr)
					}
					if _, execErr := admin.Exec(t.Context(), `DELETE FROM control_mapping WHERE kind=$1`, targetKind); execErr != nil {
						t.Fatal(execErr)
					}
				}
			}, parse.Default())
			assertSafeRefusal(t, err, "frameworks release-check mappings pair result: Go type serve.failure")
		})
	}

	t.Run("smoke_refuses_absent_kind_unexpected_handle_edge", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
		var alphaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'`).Scan(&alphaID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind='control_law'; DELETE FROM control_mapping WHERE kind='control_law'`); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		_, err := checkFrameworksDatabaseWith(t.Context(), pool, r.name, client, defaultMappingPageSize, func(stage, kind string) {
			if stage == "handle" && kind == "control_law" {
				if _, execErr := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,law_country,law_document_key,law_anchor,relation,source,from_version_id,resolved)
 VALUES($1,'control_law','fw-alpha','1','A-1','vn','vn:vbpl:1','dieu-5','related','reviewed-knowledge',$2,true)`, maxID+1, alphaID); execErr != nil {
					t.Fatal(execErr)
				}
				if _, execErr := admin.Exec(t.Context(), `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source)
 VALUES($1,'control_law','Invented verified law quote','{}'::bigint[],NULL)`, maxID+1); execErr != nil {
					t.Fatal(execErr)
				}
			}
		}, parse.Default())
		assertSafeRefusal(t, err, "frameworks release-check mappings absent handle: Go type serve.failure")
	})

	t.Run("smoke_refuses_absent_within_version_unexpected_pair_edge", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
		var alphaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'`).Scan(&alphaID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind='within_version'; DELETE FROM control_mapping WHERE kind='within_version'`); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		_, err := checkFrameworksDatabaseWith(t.Context(), pool, r.name, client, defaultMappingPageSize, func(stage, kind string) {
			if stage == "pair" && kind == "within_version" {
				if _, execErr := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'within_version','fw-alpha','1','A-2','fw-alpha','1','A-3','related','nist-oscal',$2,$2,true)`, maxID+1, alphaID); execErr != nil {
					t.Fatal(execErr)
				}
			}
		}, parse.Default())
		assertSafeRefusal(t, err, "frameworks release-check mappings absent pair: Go type serve.failure")
	})

	t.Run("smoke_refuses_absent_cross_version_unexpected_pair_edge", func(t *testing.T) {
		r, admin, pool, client := restoredFixtureFromDump(t, dump, dumper.activator, dumper.reader)
		var alphaID, betaID, maxID int64
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-alpha' AND version='1'`).Scan(&alphaID); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT id FROM framework_version WHERE framework_code='fw-beta' AND version='1'`).Scan(&betaID); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(t.Context(), `DELETE FROM mapping_evidence WHERE kind='cross_version'; DELETE FROM control_mapping WHERE kind='cross_version'`); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(t.Context(), `SELECT coalesce(max(id),0) FROM control_mapping`).Scan(&maxID); err != nil {
			t.Fatal(err)
		}
		_, err := checkFrameworksDatabaseWith(t.Context(), pool, r.name, client, defaultMappingPageSize, func(stage, kind string) {
			if stage == "pair" && kind == "cross_version" {
				if _, execErr := admin.Exec(t.Context(), `INSERT INTO control_mapping(id,kind,from_code,from_version,from_citation,to_code,to_version,to_citation,relation,source,from_version_id,to_version_id,resolved)
 VALUES($1,'cross_version','fw-alpha','1','A-2','fw-beta','1','A-2','related','invented-cross',$2,$3,true)`, maxID+1, alphaID, betaID); execErr != nil {
					t.Fatal(execErr)
				}
			}
		}, parse.Default())
		assertSafeRefusal(t, err, "frameworks release-check mappings absent pair: Go type serve.failure")
	})

	runFrameworksEdgeIntegritySubtests(t, dump, dumper.activator, dumper.reader)
}
