package corpusdb

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

type recordingDB struct{ calls int }

func (db *recordingDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	db.calls++
	return pgconn.CommandTag{}, nil
}

func TestApply_RejectsUnsupportedDimensions(t *testing.T) {
	db := &recordingDB{}
	if err := Apply(context.Background(), db, 768); !errors.Is(err, ErrUnsupportedDimensions) {
		t.Fatalf("Apply error = %v", err)
	}
	if db.calls != 0 {
		t.Fatalf("sent %d SQL statements", db.calls)
	}
}

func TestSchemaSHA256_Stable(t *testing.T) {
	first, err := SchemaSHA256(1024)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SchemaSHA256(1024)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || len(first) != 64 {
		t.Fatalf("unstable hash: %q %q", first, second)
	}
	if _, err := SchemaSHA256(768); !errors.Is(err, ErrUnsupportedDimensions) {
		t.Fatalf("error = %v", err)
	}
}

type capturingDB struct{ sql []string }

func (db *capturingDB) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	db.sql = append(db.sql, sql)
	return pgconn.CommandTag{}, nil
}

func TestApplyTables_DefersANNIndex(t *testing.T) {
	db := &capturingDB{}
	lockSQL := "SELECT pg_catalog.pg_advisory_xact_lock(pg_catalog.hashtextextended('trachuan corpus schema',0));\n"
	if err := ApplyTables(context.Background(), db, 1024); err != nil {
		t.Fatal(err)
	}
	if len(db.sql) != 1 || !strings.HasPrefix(db.sql[0], lockSQL) || strings.Contains(db.sql[0], "hnsw") {
		t.Fatalf("tables SQL creates the ANN index or is missing: %d statements", len(db.sql))
	}
	if err := ApplyIndexes(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if len(db.sql) != 2 || !strings.HasPrefix(db.sql[1], lockSQL) || !strings.Contains(db.sql[1], "USING hnsw (embedding vector_cosine_ops) WITH (m=16,ef_construction=64)") {
		t.Fatalf("index SQL = %q", db.sql[len(db.sql)-1])
	}
}

func TestSchema_ReleaseChangeIndexesAndHeaderBounds(t *testing.T) {
	for _, part := range []string{"octet_length(country) <= 2", "octet_length(release) <= 11", "octet_length(predecessor) <= 11", "CREATE INDEX ON release_change (kind, ordinal)"} {
		if !strings.Contains(schema, part) {
			t.Errorf("schema missing %q", part)
		}
	}
}

func TestSchema_Version9Constraints(t *testing.T) {
	if SchemaVersion != 9 {
		t.Fatalf("schema version = %d, want 9", SchemaVersion)
	}
	for _, part := range []string{"document_summary", "validity_decision", "validity_conflict", "derived_from_text", "manual_correction", "schema_version = 9", "'pdf_text'", "'inherited'", "ordinal integer NOT NULL CHECK (ordinal >= 1)", "provision_count integer NOT NULL CHECK (provision_count >= 0)", "document_count integer NOT NULL CHECK (document_count >= 0)", "UNIQUE NULLS NOT DISTINCT (parent_id,ordinal)", "text_source text NOT NULL", "text_complete boolean NOT NULL", "locator text", "text_source <> 'none' OR NOT text_complete"} {
		if !strings.Contains(schema, part) {
			t.Errorf("schema missing %q", part)
		}
	}
}
