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
		for _, row := range []int{1, 2, 3, 4} {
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
	conn := schemaDBVersion(t, SchemaVersion)
	seedUnsealedVersion(t, conn, SchemaVersion)
	for _, value := range []string{"structured", "pdf_text", "ocr", "ocr_agent_corrected", "bad", "OCR"} {
		t.Run(value, func(t *testing.T) {
			updateErr := execRolledBack(t, conn, `UPDATE source_file SET text_source=$1`, value)
			if slices.Contains(schemaTextSources, value) {
				if updateErr != nil {
					t.Fatal(updateErr)
				}
				return
			}
			requireViolation(t, updateErr, "23514", "source_file_text_source_check")
		})
	}
}

func TestSchemaVersions_EvidenceProvenance(t *testing.T) {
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
}

func TestCheckSchema_MatchesOnlySchemaTwo(t *testing.T) {
	conn := schemaDBVersion(t, 2)
	if err := CheckSchema(context.Background(), conn, 2); err != nil {
		t.Fatalf("schema 2 refused its own DDL: %v", err)
	}
	if err := CheckSchema(context.Background(), conn, 1); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("schema 1 check error = %v, want %v", err, ErrUnsupportedSchemaVersion)
	}
}

func TestCheckSchema_RefusesChangedVersionDDL(t *testing.T) {
	ctx := context.Background()
	for name, sql := range map[string]string{
		"unvalidated text source": `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr','ocr_agent_corrected')) NOT VALID`,
		"missing text source check": `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check`,
		"narrowed text source check": `ALTER TABLE source_file DROP CONSTRAINT source_file_text_source_check;
 ALTER TABLE source_file ADD CONSTRAINT source_file_text_source_check CHECK (text_source IN ('structured','pdf_text','ocr'))`,
		"relabeled release check": `ALTER TABLE release DROP CONSTRAINT release_schema_version_check;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 1)`,
		"evidence provenance missing": `ALTER TABLE mapping_evidence DROP COLUMN text_source`,
		"unvalidated evidence provenance": `ALTER TABLE mapping_evidence DROP CONSTRAINT mapping_evidence_text_source_check;
 ALTER TABLE mapping_evidence ADD CONSTRAINT mapping_evidence_text_source_check CHECK (text_source IN ('ocr','ocr_agent_corrected')) NOT VALID`,
		"nullable text source": `ALTER TABLE source_file ALTER COLUMN text_source DROP NOT NULL`,
	} {
		t.Run(name, func(t *testing.T) {
			conn := schemaDBVersion(t, 2)
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err = tx.Exec(ctx, sql); err != nil {
				t.Fatal(err)
			}
			if err = CheckSchema(ctx, tx, 2); !errors.Is(err, ErrSchemaMismatch) {
				t.Fatalf("changed DDL accepted: %v", err)
			}
		})
	}
}

func TestApplyVersion_RefusesChangedTables(t *testing.T) {
	ctx := context.Background()
	conn := schemaDBVersion(t, 2)
	seedUnsealedVersion(t, conn, 2)
	if err := ApplyVersion(ctx, conn, 2, 1024); err != nil {
		t.Fatalf("schema 2 rerun: %v", err)
	}
	if err := ApplyVersion(ctx, conn, 1, 1024); !errors.Is(err, ErrUnsupportedSchemaVersion) {
		t.Fatalf("schema 1 apply error = %v, want %v", err, ErrUnsupportedSchemaVersion)
	}
	if err := CheckSchema(ctx, conn, 2); err != nil {
		t.Fatalf("refused apply changed schema 2 tables: %v", err)
	}
	if _, err := conn.Exec(ctx, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check`); err != nil {
		t.Fatal(err)
	}
	var pgErr *pgconn.PgError
	if err := ApplyVersion(ctx, conn, 2, 1024); !errors.As(err, &pgErr) || pgErr.Code != "42P07" {
		t.Fatalf("schema 2 applied over partial tables: %v", err)
	}
}

func TestCheckSchema_RefusesNondeterministicTextSourceCollation(t *testing.T) {
	ctx := context.Background()
	for _, table := range []string{"source_file", "mapping_evidence"} {
		t.Run(table, func(t *testing.T) {
			conn := schemaDBVersion(t, 2)
			seedUnsealedVersion(t, conn, 2)
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err = tx.Exec(ctx, `CREATE COLLATION invented_ci (provider = icu, locale = 'und-u-ks-level2', deterministic = false);
 ALTER TABLE `+table+` ALTER COLUMN text_source TYPE text COLLATE invented_ci`); err != nil {
				t.Fatal(err)
			}
			if table == "source_file" {
				if _, err = tx.Exec(ctx, `UPDATE source_file SET text_source='OCR'`); err != nil {
					t.Fatalf("case-insensitive collation did not widen the check: %v", err)
				}
			}
			if err = CheckSchema(ctx, tx, 2); !errors.Is(err, ErrSchemaMismatch) {
				t.Fatalf("collated text source accepted: %v", err)
			}
		})
	}
}

func TestApplyIndexesVersion_WaitsForApplyLock(t *testing.T) {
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
	if err := ApplyTablesVersion(ctx, holder, 2, 1024); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(ctx, `SELECT pg_catalog.pg_advisory_lock(pg_catalog.hashtextextended($1,0))`, applyLockName); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := holder.Exec(context.Background(), `SELECT pg_catalog.pg_advisory_unlock(pg_catalog.hashtextextended($1,0))`, applyLockName); err != nil {
			t.Error(err)
		}
	}()
	indexConn := connect()
	result := make(chan error, 1)
	go func() { result <- ApplyIndexesVersion(ctx, indexConn, 2) }()
	for {
		var waiting int
		if err := holder.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND NOT granted
	 AND database=(SELECT oid FROM pg_database WHERE datname=current_database())`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("index step completed while apply lock was held: %v", err)
		default:
		}
	}
	if _, err := holder.Exec(ctx, `SELECT pg_catalog.pg_advisory_unlock(pg_catalog.hashtextextended($1,0))`, applyLockName); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestApplyVersion_ConcurrentAppliesSerialize(t *testing.T) {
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
	for range 2 {
		conn := connect()
		go func() { results <- ApplyVersion(ctx, conn, 2, 1024) }()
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
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckSchema(ctx, holder, 2); err != nil {
		t.Fatalf("concurrent schema 2 apply failed check: %v", err)
	}
}

func TestSchemaThree_BodyBlocksAreNullOrAnArray(t *testing.T) {
	conn := schemaDBVersion(t, 3)
	seedUnsealedVersion(t, conn, 3)
	insert := `INSERT INTO control_text(control_id,title_original,body,notes,tables,body_blocks) VALUES(2,'Invented','Invented','{}','{}',$1::text::jsonb)`
	for _, value := range []any{nil, `[]`, `[{"format":"text","first":0,"last":0}]`} {
		if err := execRolledBack(t, conn, insert, value); err != nil {
			t.Fatalf("schema 3 refused body blocks: %v", err)
		}
	}
	for _, value := range []string{`null`, `{}`, `"text"`, `1`, `true`} {
		requireViolation(t, execRolledBack(t, conn, insert, value), "23514", "control_text_body_blocks_check")
	}
}

func TestCheckSchema_SeparatesSchemaTwoAndThree(t *testing.T) {
	ctx := context.Background()
	for applied, other := range map[int]int{2: 3, 3: 2} {
		conn := schemaDBVersion(t, applied)
		if err := CheckSchema(ctx, conn, applied); err != nil {
			t.Fatalf("schema %d refused its own DDL: %v", applied, err)
		}
		if err := CheckSchema(ctx, conn, other); !errors.Is(err, ErrSchemaMismatch) {
			t.Fatalf("schema %d accepted as %d: %v", applied, other, err)
		}
		var pgErr *pgconn.PgError
		if err := ApplyVersion(ctx, conn, other, 1024); !errors.As(err, &pgErr) || pgErr.Code != "42P07" {
			t.Fatalf("schema %d applied over %d: %v", other, applied, err)
		}
		if err := ApplyVersion(ctx, conn, applied, 1024); err != nil {
			t.Fatalf("schema %d rerun: %v", applied, err)
		}
	}
	for name, tc := range map[string]struct {
		applied int
		sql     string
	}{
		"schema 3 tables labeled 2": {3, `ALTER TABLE release DROP CONSTRAINT release_schema_version_check;
 ALTER TABLE release ADD CONSTRAINT release_schema_version_check CHECK (schema_version = 2)`},
		"schema 2 with the block column": {2, `ALTER TABLE control_text ADD COLUMN body_blocks jsonb`},
		"schema 2 with the block check":  {2, `ALTER TABLE control_text ADD COLUMN body_blocks jsonb CONSTRAINT control_text_body_blocks_check CHECK (jsonb_typeof(body_blocks) = 'array')`},
	} {
		t.Run(name, func(t *testing.T) {
			conn := schemaDBVersion(t, tc.applied)
			if _, err := conn.Exec(ctx, tc.sql); err != nil {
				t.Fatal(err)
			}
			if err := CheckSchema(ctx, conn, 2); !errors.Is(err, ErrSchemaMismatch) {
				t.Fatalf("mislabeled DDL accepted as schema 2: %v", err)
			}
			var pgErr *pgconn.PgError
			if err := ApplyVersion(ctx, conn, 2, 1024); !errors.As(err, &pgErr) || pgErr.Code != "42P07" {
				t.Fatalf("schema 2 applied over mislabeled DDL: %v", err)
			}
		})
	}
	for name, sql := range map[string]string{
		"missing column":    `ALTER TABLE control_text DROP COLUMN body_blocks`,
		"required column":   `ALTER TABLE control_text ALTER COLUMN body_blocks SET NOT NULL`,
		"missing check":     `ALTER TABLE control_text DROP CONSTRAINT control_text_body_blocks_check`,
		"text column":       `ALTER TABLE control_text DROP COLUMN body_blocks; ALTER TABLE control_text ADD COLUMN body_blocks text`,
		"unvalidated check": `ALTER TABLE control_text DROP CONSTRAINT control_text_body_blocks_check; ALTER TABLE control_text ADD CONSTRAINT control_text_body_blocks_check CHECK (jsonb_typeof(body_blocks) = 'array') NOT VALID`,
	} {
		t.Run(name, func(t *testing.T) {
			conn := schemaDBVersion(t, 3)
			if _, err := conn.Exec(ctx, sql); err != nil {
				t.Fatal(err)
			}
			if err := CheckSchema(ctx, conn, 3); !errors.Is(err, ErrSchemaMismatch) {
				t.Fatalf("changed DDL accepted: %v", err)
			}
		})
	}
}
