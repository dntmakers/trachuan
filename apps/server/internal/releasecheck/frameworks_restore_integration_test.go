//go:build integration

package releasecheck

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/frameworks/parse"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/embedding"
	rowfixture "danny.vn/trachuan/internal/frameworks/releaserow/testfixture"
	"danny.vn/trachuan/internal/frameworks/serve"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFrameworksRestore_UpdaterCommandsRestoreImageObjectsAndLogSettings(t *testing.T) {
	t.Run("2/ocr", func(t *testing.T) {
		rel := testpg.Release(t)
		source, _, _ := frameworkSmokeFixtureVersion(t, 2, "ocr")
		if _, err := source.Exec(t.Context(), `UPDATE release SET rel=$1`, rel); err != nil {
			t.Fatal(err)
		}
		requireFrameworksRestore(t, 2, rel, source, serve.SourceStatus{Name: "invented.pdf", TextSource: "ocr"})
	})
	t.Run("3/build", func(t *testing.T) {
		rel := testpg.Release(t)
		source := frameworkBuildFixture(t, rel)
		requireFrameworksRestore(t, 3, rel, source, serve.SourceStatus{Name: "fw-alpha.json", TextSource: "structured", TextComplete: true})
	})
	t.Run("2/corrected", func(t *testing.T) {
		rel := testpg.Release(t)
		source, _, _ := frameworkSmokeFixtureVersion(t, 2, "ocr_agent_corrected")
		if _, err := source.Exec(t.Context(), `UPDATE release SET rel=$1`, rel); err != nil {
			t.Fatal(err)
		}
		requireFrameworksRestore(t, 2, rel, source, serve.SourceStatus{Name: "invented.pdf", TextSource: "ocr_agent_corrected"})
	})
	t.Run("3/marked", func(t *testing.T) {
		rel := testpg.Release(t)
		source, _, _ := frameworkSmokeFixtureVersion(t, 3, "ocr")
		useSchemaThreeSteps(t, source)
		if _, err := source.Exec(t.Context(), `UPDATE release SET rel='`+rel+`'; `+rowfixture.MarkBodies); err != nil {
			t.Fatal(err)
		}
		requireFrameworksRestore(t, 3, rel, source, serve.SourceStatus{Name: "invented.pdf", TextSource: "ocr"})
	})
}

func requireFrameworksRestore(t *testing.T, version int, rel string, source *pgxpool.Pool, wantSource serve.SourceStatus) {
	t.Helper()
	ctx := t.Context()
	r := newFrameworksRestore(t, version, rel)
	if _, err := source.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS ltree`); err != nil {
		t.Fatal(err)
	}
	dump := r.dump(t, source)
	selected, refused := r.selectTOC(t, dump)
	if refused != "" {
		t.Fatalf("updater refused the build dump: %s", refused)
	}
	for _, word := range []string{" VIEW ", " FUNCTION ", " TRIGGER ", " EXTENSION "} {
		if strings.Contains(selected, word) {
			t.Fatalf("restore list keeps %s entries", strings.TrimSpace(word))
		}
	}

	for _, tc := range []struct{ kind, create, drop, cause string }{
		{"function", `CREATE FUNCTION invented_extra() RETURNS integer LANGUAGE sql AS 'SELECT 1'`, `DROP FUNCTION invented_extra()`, "frameworks dump function outside schema version"},
		{"view", `CREATE VIEW invented_extra AS SELECT 1 AS one`, `DROP VIEW invented_extra`, "frameworks dump view outside schema version"},
		{"trigger", `CREATE TRIGGER invented_extra BEFORE DELETE ON framework FOR EACH ROW EXECUTE FUNCTION reject_lifecycle_reset()`, `DROP TRIGGER invented_extra ON framework`, "frameworks dump trigger outside schema version"},
		{"schema", `CREATE SCHEMA invented_extra`, `DROP SCHEMA invented_extra`, "frameworks dump schema other than public"},
	} {
		t.Run("refuses_extra_"+tc.kind, func(t *testing.T) {
			if _, execErr := source.Exec(ctx, tc.create); execErr != nil {
				t.Fatal(execErr)
			}
			tampered := r.dump(t, source)
			if _, execErr := source.Exec(ctx, tc.drop); execErr != nil {
				t.Fatal(execErr)
			}
			if _, cause := r.selectTOC(t, tampered); cause != tc.cause {
				t.Fatalf("tampered dump not refused before restore: %q", cause)
			}
		})
	}

	if out := r.configureLogs(t); out != "configured" {
		t.Fatalf("postgres log settings step: %q", out)
	}
	effective, _ := frameworksUpdater(t, "sql", "effective")
	want, _ := frameworksUpdater(t, "sql", "EFFECTIVE")
	checkSettings := func(t *testing.T, logins ...string) {
		t.Helper()
		if got := frameworksPsql(t, r.psqlPath, r.activatorTarget, r.catalogPath, "SET standard_conforming_strings=on;\n"+effective); got != want {
			t.Fatalf("activator effective log settings %q", got)
		}
		for _, login := range logins {
			config, parseErr := pgx.ParseConfig(login)
			if parseErr != nil {
				t.Fatal("parse synthetic login")
			}
			config.Database = r.name
			conn, connectErr := pgx.ConnectConfig(ctx, config)
			if connectErr != nil {
				t.Fatal("connect synthetic role")
			}
			settingsErr := schema.CheckLogSettings(ctx, conn)
			_, setErr := conn.Exec(ctx, "SET log_min_messages = 'warning'")
			_ = conn.Close(ctx)
			if settingsErr != nil {
				t.Fatalf("effective log settings refused for %s", config.User)
			}
			var pgErr *pgconn.PgError
			if !errors.As(setErr, &pgErr) || pgErr.Code != "42501" {
				t.Fatalf("non-superuser session override accepted: %v", setErr)
			}
		}
	}
	checkSettings(t, r.activator.URL)
	for _, role := range []string{r.activator.Role, r.reader.Role} {
		if _, err := r.admin.Exec(ctx, "ALTER ROLE "+pgx.Identifier{role}.Sanitize()+" SET log_min_messages = 'warning'"); err != nil {
			t.Fatal(err)
		}
	}
	checkSettings(t, r.activator.URL)
	owner, err := pgx.ConnectConfig(ctx, r.activatorTarget)
	if err != nil {
		t.Fatal("connect synthetic activator to target")
	}
	_, err = owner.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{r.name}.Sanitize()+" SET log_statement = 'all'")
	_ = owner.Close(ctx)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("database owner changed a log setting: %v", err)
	}

	r.restore(t, dump, selected)
	r.runApply(t)
	r.runCheck(t, "ok")
	for _, tc := range []struct{ plant, undo, want string }{
		{"CREATE FUNCTION invented_extra() RETURNS integer LANGUAGE sql AS 'SELECT 1'", "DROP FUNCTION invented_extra()", "function"},
		{"CREATE OR REPLACE VIEW public_lexical_stats AS SELECT count(*) AS chunk_count, coalesce(avg(token_count),0) AS avg_length FROM public_chunk WHERE false", "", "view"},
		{"CREATE SCHEMA invented_extra", "DROP SCHEMA invented_extra", "schema"},
		{"CREATE EXTENSION pg_trgm; CREATE FUNCTION invented_hidden() RETURNS integer LANGUAGE sql AS 'SELECT 1'; ALTER EXTENSION pg_trgm ADD FUNCTION invented_hidden()", "DROP EXTENSION pg_trgm", "extension"},
		{"ALTER DATABASE " + pgx.Identifier{r.name}.Sanitize() + " SET search_path = public, pg_catalog", "ALTER DATABASE " + pgx.Identifier{r.name}.Sanitize() + " RESET search_path", "setting"},
		{"CREATE TYPE invented_type AS ENUM ('invented')", "DROP TYPE invented_type", "type"},
		{"CREATE DOMAIN invented_domain AS integer", "DROP DOMAIN invented_domain", "domain"},
		{"CREATE TABLE public.pg_proc (oid oid, proname name, prokind \"char\", pronamespace oid); CREATE FUNCTION invented_extra() RETURNS integer LANGUAGE sql AS 'SELECT 1'", "DROP FUNCTION invented_extra()", "function"},
	} {
		frameworksPsql(t, r.psqlPath, r.activatorTarget, "", tc.plant+";\n")
		r.runCheck(t, tc.want)
		if tc.undo == "" {
			r.runApply(t)
		} else {
			frameworksPsql(t, r.psqlPath, r.activatorTarget, "", tc.undo+";\n")
		}
		r.runCheck(t, "ok")
	}
	frameworksPsql(t, r.psqlPath, r.activatorTarget, "", "DROP TABLE public.pg_proc;\n")
	r.runCheck(t, "ok")
	readerConfig, err := pgx.ParseConfig(r.reader.URL)
	if err != nil {
		t.Fatal("parse synthetic reader")
	}
	readerConfig.Database = r.name
	early, err := pgx.ConnectConfig(ctx, readerConfig)
	if err == nil {
		_ = early.Close(ctx)
		t.Fatal("corpus reader connected before the owner grants")
	}
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("corpus reader refused for another reason: %v", err)
	}
	r.grant(t)
	checkSettings(t, r.activator.URL, r.reader.URL)

	restoredURL := *r.base
	restoredURL.Path = "/" + r.name
	restoredAdmin, err := pgx.Connect(ctx, restoredURL.String())
	if err != nil {
		t.Fatal("connect restored database")
	}
	restoredObjects := frameworksObjects(t, restoredAdmin)
	_ = restoredAdmin.Close(ctx)
	sourceObjects := frameworksObjects(t, source)
	if len(restoredObjects["view"]) != 4 || len(restoredObjects["function"]) != 6 || len(restoredObjects["trigger"]) != 8 {
		t.Fatalf("restored executable objects: views=%d functions=%d triggers=%d", len(restoredObjects["view"]), len(restoredObjects["function"]), len(restoredObjects["trigger"]))
	}
	restoredJSON, _ := json.Marshal(restoredObjects)
	sourceJSON, _ := json.Marshal(sourceObjects)
	if !bytes.Equal(restoredJSON, sourceJSON) {
		t.Fatal("restored executable objects differ from the image's")
	}

	pool := r.readerPool(t)
	client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
	report, err := checkFrameworksDatabase(ctx, pool, r.name, client, parse.Default())
	if err != nil || report.Status != "ok" || report.SearchHits != 1 || report.ReadItems != 1 {
		t.Fatalf("frameworks release-check on restored database: %+v %v", report, err)
	}
	sources, restoredVersion, labels := frameworksRestoredSources(t, pool, client, rel)
	if restoredVersion != version || len(sources) != 1 || sources[0] != wantSource {
		t.Fatalf("restored schema %d sources: %+v", restoredVersion, sources)
	}
	wantLabel := ""
	if wantSource.TextSource == "ocr" || wantSource.TextSource == "ocr_agent_corrected" {
		wantLabel = wantSource.TextSource
	}
	if len(labels) < 2 {
		t.Fatalf("restored read returned no text units: %q", labels)
	}
	for _, label := range labels {
		if label != wantLabel {
			t.Fatalf("restored schema %d OCR labels %q, want %q", restoredVersion, labels, wantLabel)
		}
	}

	for _, grantee := range []string{pgx.Identifier{r.reader.Role}.Sanitize(), "PUBLIC"} {
		revoke := "REVOKE SET ON PARAMETER log_min_messages FROM " + grantee
		t.Cleanup(func() { _, _ = r.admin.Exec(context.Background(), revoke) })
		if _, err = r.admin.Exec(ctx, "GRANT SET ON PARAMETER log_min_messages TO "+grantee); err != nil {
			t.Fatal(err)
		}
		out := r.configureLogs(t)
		if _, err = r.admin.Exec(ctx, revoke); err != nil {
			t.Fatal(err)
		}
		if out != "granted" {
			t.Fatalf("parameter grant to %s not refused: %q", grantee, out)
		}
	}
	if out := r.configureLogs(t); out != "configured" {
		t.Fatalf("log settings step after revoke: %q", out)
	}
}

func relabelFrameworksRelease(label int) string {
	return fmt.Sprintf(`ALTER TABLE release DROP CONSTRAINT release_schema_version_check; UPDATE release SET schema_version=%d;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = %d)`, label, label)
}

func TestFrameworksRestore_MislabeledSchemaNeverActivates(t *testing.T) {
	for _, tc := range []struct {
		name, change, wantPrefix string
		schema, wantLabel        int
	}{
		{"schema 2 tables labeled 1", relabelFrameworksRelease(1), "frameworks release-check release identity or schema: ", 2, 1},
		{"schema 2 missing evidence provenance", `ALTER TABLE mapping_evidence DROP COLUMN text_source`, "frameworks release-check open engine: ", 2, 2},
		{"schema 3 tables labeled 2", relabelFrameworksRelease(2), "frameworks release-check open engine: ", 3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			rel := testpg.Release(t)
			source, _, _ := frameworkSmokeFixtureVersion(t, tc.schema, "ocr_agent_corrected")
			if _, err := source.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS ltree; UPDATE release SET rel='`+rel+`'; `+tc.change); err != nil {
				t.Fatal(err)
			}
			r := newFrameworksRestore(t, 2, rel)
			pool := r.restoreAndGrant(t, r.dump(t, source))
			var label int
			if err := pool.QueryRow(ctx, `SELECT schema_version FROM release`).Scan(&label); err != nil || label != tc.wantLabel {
				t.Fatalf("restored label %d: %v", label, err)
			}
			client := embedding.NewClient("http://embedder", &http.Client{Transport: &smokeTransport{}})
			_, err := checkFrameworksDatabase(ctx, pool, r.name, client, parse.Default())
			if err == nil || !strings.HasPrefix(err.Error(), tc.wantPrefix) {
				t.Fatalf("mislabeled restore passed release-check: %v", err)
			}
		})
	}
}
