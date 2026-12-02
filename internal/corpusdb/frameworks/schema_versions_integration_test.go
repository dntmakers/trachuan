//go:build integration

package frameworks

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"

	"danny.vn/trachuan/internal/testpg"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func execRolledBack(t *testing.T, conn *pgx.Conn, sql string, args ...any) error {
	t.Helper()
	ctx := context.Background()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			t.Error(rollbackErr)
		}
	}()
	_, err = tx.Exec(ctx, sql, args...)
	return err
}

func TestSchemaVersions_ReleaseRowMatchesAppliedDDL(t *testing.T) {
	for _, applied := range SupportedSchemaVersions() {
		conn := schemaDBVersion(t, applied)
		for _, row := range []int{1, 2, 3} {
			t.Run(strconv.Itoa(applied)+"/"+strconv.Itoa(row), func(t *testing.T) {
				err := execRolledBack(t, conn, releaseFixtureSQLVersion(t, row))
				if row == applied {
					if err != nil {
						t.Fatal(err)
					}
					return
				}
				requireViolation(t, err, "23514", "release_schema_version_check")
			})
		}
	}
}

func TestSchemaVersions_SourceTextSourceFollowsDDL(t *testing.T) {
	for _, version := range SupportedSchemaVersions() {
		conn := schemaDBVersion(t, version)
		seedUnsealedVersion(t, conn, version)
		ddl, err := ddlFor(version)
		if err != nil {
			t.Fatal(err)
		}
		allowed := ddl.textSources
		for _, value := range []string{"structured", "pdf_text", "ocr", "ocr_agent_corrected", "bad", "OCR"} {
			t.Run(strconv.Itoa(version)+"/"+value, func(t *testing.T) {
				updateErr := execRolledBack(t, conn, `UPDATE source_file SET text_source=$1`, value)
				if slices.Contains(allowed, value) {
					if updateErr != nil {
						t.Fatal(updateErr)
					}
					return
				}
				requireViolation(t, updateErr, "23514", "source_file_text_source_check")
			})
		}
	}
}

func TestSchemaVersions_EvidenceProvenanceOnlyInSchemaTwo(t *testing.T) {
	two := schemaDBVersion(t, 2)
	seedUnsealedVersion(t, two, 2)
	if _, err := two.Exec(context.Background(), `UPDATE release SET versions_sealed=true`); err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids,text_source) VALUES(1,'cross_version','Invented evidence','{1}',$1)`
	for _, value := range []any{nil, "ocr", "ocr_agent_corrected"} {
		if err := execRolledBack(t, two, insert, value); err != nil {
			t.Fatalf("schema 2 refused evidence provenance %v: %v", value, err)
		}
	}
	for _, value := range []string{"structured", "pdf_text", "", "bad"} {
		requireViolation(t, execRolledBack(t, two, insert, value), "23514", "mapping_evidence_text_source_check")
	}
	if err := execRolledBack(t, two, `INSERT INTO mapping_evidence(mapping_id,kind,evidence,licensed_version_ids) VALUES(1,'cross_version','Invented evidence','{1}')`); err != nil {
		t.Fatalf("schema 2 requires evidence provenance: %v", err)
	}
	one := schemaDBVersion(t, 1)
	var columns int
	if err := one.QueryRow(context.Background(), `SELECT count(*) FROM pg_attribute WHERE attrelid='mapping_evidence'::regclass AND attname='text_source' AND NOT attisdropped`).Scan(&columns); err != nil || columns != 0 {
		t.Fatalf("schema 1 evidence provenance columns = %d, error = %v", columns, err)
	}
}

func TestCheckSchema_MatchesOnlyTheAppliedVersion(t *testing.T) {
	for _, applied := range SupportedSchemaVersions() {
		conn := schemaDBVersion(t, applied)
		for _, label := range SupportedSchemaVersions() {
			err := CheckSchema(context.Background(), conn, label)
			if label == applied && err != nil {
				t.Fatalf("schema %d refused its own DDL: %v", applied, err)
			}
			if label != applied && !errors.Is(err, ErrSchemaMismatch) {
				t.Fatalf("schema %d DDL accepted as %d: %v", applied, label, err)
			}
		}
	}
}

func TestCheckSchema_RefusesChangedVersionDDL(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		version int
		sql     string
	}{
		"unvalidated text source": {1, `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr')) NOT VALID`},
		"missing text source check": {1, `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check`},
		"widened schema 1 text source": {1, `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected'))`},
		"evidence provenance in schema 1": {1, `ALTER TABLE mapping_evidence ADD COLUMN text_source text`},
		"relabeled release check": {1, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 2)`},
		"evidence provenance missing": {2, `ALTER TABLE mapping_evidence DROP COLUMN text_source`},
		"unvalidated evidence provenance": {2, `ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_text_source_check;
 ALTER TABLE mapping_evidence ADD CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected')) NOT VALID`},
		"nullable text source": {2, `ALTER TABLE source_file ALTER COLUMN text_source DROP NOT NULL`},
	} {
		t.Run(name, func(t *testing.T) {
			conn := schemaDBVersion(t, tc.version)
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err = tx.Exec(ctx, tc.sql); err != nil {
				t.Fatal(err)
			}
			if err = CheckSchema(ctx, tx, tc.version); !errors.Is(err, ErrSchemaMismatch) {
				t.Fatalf("changed DDL accepted: %v", err)
			}
		})
	}
}

func TestApplyVersion_RefusesTablesOfAnotherVersion(t *testing.T) {
	ctx := context.Background()
	for applied, other := range map[int]int{1: 2, 2: 1} {
		conn := schemaDBVersion(t, applied)
		seedUnsealedVersion(t, conn, applied)
		if err := ApplyVersion(ctx, conn, applied, 1024); err != nil {
			t.Fatalf("schema %d rerun: %v", applied, err)
		}
		err := ApplyVersion(ctx, conn, other, 1024)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42P07" {
			t.Fatalf("schema %d applied over schema %d tables: %v", other, applied, err)
		}
		if err = CheckSchema(ctx, conn, applied); err != nil {
			t.Fatalf("refused apply changed schema %d tables: %v", applied, err)
		}
		if _, err = conn.Exec(ctx, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check`); err != nil {
			t.Fatal(err)
		}
		if err = ApplyVersion(ctx, conn, applied, 1024); !errors.As(err, &pgErr) || pgErr.Code != "42P07" {
			t.Fatalf("schema %d applied over partial tables: %v", applied, err)
		}
	}
}

func TestCheckSchema_RefusesNondeterministicTextSourceCollation(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		version int
		table   string
	}{{1, "source_file"}, {2, "source_file"}, {2, "mapping_evidence"}} {
		t.Run(strconv.Itoa(tc.version)+"/"+tc.table, func(t *testing.T) {
			conn := schemaDBVersion(t, tc.version)
			seedUnsealedVersion(t, conn, tc.version)
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err = tx.Exec(ctx, `CREATE COLLATION invented_ci (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
 ALTER TABLE `+tc.table+` ALTER COLUMN text_source TYPE text COLLATE invented_ci`); err != nil {
				t.Fatal(err)
			}
			if tc.table == "source_file" {
				if _, err = tx.Exec(ctx, `UPDATE source_file SET text_source='OCR'`); err != nil {
					t.Fatalf("case-insensitive collation did not widen the check: %v", err)
				}
			}
			if err = CheckSchema(ctx, tx, tc.version); !errors.Is(err, ErrSchemaMismatch) {
				t.Fatalf("collated text source accepted: %v", err)
			}
		})
	}
}

func TestApplyVersion_ConcurrentVersionsSerialize(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	url := testpg.NewDatabase(t, "vector")
	connect := func() *pgx.Conn {
		conn, err := pgx.Connect(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close(context.Background()) })
		return conn
	}
	holder := connect()
	if _, err := holder.Exec(ctx, `SELECT pg_catalog.pg_advisory_lock(pg_catalog.hashtextextended($1,0))`, applyLockName); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, version := range SupportedSchemaVersions() {
		conn := connect()
		go func() { results <- ApplyVersion(ctx, conn, version, 1024) }()
	}
	for waiting := 0; waiting != 2; {
		if err := holder.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted
 AND database=(SELECT oid FROM pg_database WHERE datname=current_database())`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := holder.Exec(ctx, `SELECT pg_catalog.pg_advisory_unlock(pg_catalog.hashtextextended($1,0))`, applyLockName); err != nil {
		t.Fatal(err)
	}
	refused := 0
	for range SupportedSchemaVersions() {
		err := <-results
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P07" {
			refused++
		} else if err != nil {
			t.Fatal(err)
		}
	}
	matched := 0
	for _, version := range SupportedSchemaVersions() {
		if CheckSchema(ctx, holder, version) == nil {
			matched++
		}
	}
	if refused != 1 || matched != 1 {
		t.Fatalf("concurrent applies: refused=%d matched=%d", refused, matched)
	}
}
