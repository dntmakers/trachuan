//go:build integration

package migrate_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"danny.vn/trachuan/apps/server/internal/migrate"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

var releaseTables = []string{"corpus_release", "frameworks_release", "release_journal", "retired_release"}

const healthyRow = "r|f|f|0|0|0|0|0|0"

func readShape(t *testing.T) (query, healthy string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "host", "updater", "deploy_release_shape.py"))
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`(?s)SHAPE = """(.*?)"""`).FindSubmatch(raw)
	if found == nil {
		t.Fatal("SHAPE not found")
	}
	row := regexp.MustCompile(`HEALTHY = '\\n'\.join\(table \+ '\|([|a-z0-9]+)' for table in TABLES\)`).FindSubmatch(raw)
	if row == nil || string(row[1]) != healthyRow {
		t.Fatal("HEALTHY does not match the expected healthy row")
	}
	return string(found[1]), healthyRow
}

func shapeRows(ctx context.Context, t *testing.T, tx pgx.Tx, query string) map[string]string {
	t.Helper()
	rows, err := tx.Query(ctx, query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := map[string]string{}
	for rows.Next() {
		var fields []string
		for _, value := range rows.RawValues() {
			fields = append(fields, string(value))
		}
		found[fields[0]] = strings.Join(fields[1:], "|")
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return found
}

const helper = `CREATE FUNCTION public.shape_f() RETURNS text LANGUAGE sql IMMUTABLE AS $$SELECT 'x'::text$$;`

func TestReleaseTablesShape_QueryAgainstMigratedSchema(t *testing.T) {
	ctx := context.Background()
	query, healthy := readShape(t)
	url := testpg.NewDatabase(t)
	if err := migrate.Up(ctx, url); err != nil {
		t.Fatal(err)
	}
	config, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	config.RuntimeParams["search_path"] = "pg_catalog,public"
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()

	cases := []struct {
		name  string
		setup string
		want  map[string]string
	}{
		{"healthy", "", nil},
		{"view", `DROP TABLE public.retired_release; CREATE VIEW public.retired_release AS SELECT 1 AS country`, map[string]string{"retired_release": "v|f|f|0|1|0|0|0|0"}},
		{"materialized view", `DROP TABLE public.retired_release; CREATE MATERIALIZED VIEW public.retired_release AS SELECT 1 AS country`, map[string]string{"retired_release": "m|f|f|0|1|0|0|0|0"}},
		{"partitioned table", `DROP TABLE public.retired_release; CREATE TABLE public.retired_release (country text) PARTITION BY LIST (country)`, map[string]string{"retired_release": "p|f|f|0|0|0|0|0|0"}},
		{"trigger", helper + `CREATE FUNCTION public.shape_t() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RETURN NEW; END$$;
CREATE TRIGGER shape_t BEFORE INSERT ON public.corpus_release FOR EACH ROW EXECUTE FUNCTION public.shape_t()`, map[string]string{"corpus_release": "r|f|f|1|0|0|0|0|0"}},
		{"rule", `CREATE RULE shape_r AS ON INSERT TO public.release_journal DO ALSO NOTIFY shape`, map[string]string{"release_journal": "r|f|f|0|1|0|0|0|0"}},
		{"policy", `CREATE POLICY shape_p ON public.frameworks_release USING (true)`, map[string]string{"frameworks_release": "r|f|f|0|0|1|0|0|0"}},
		{"row security", `ALTER TABLE public.corpus_release ENABLE ROW LEVEL SECURITY`, map[string]string{"corpus_release": "r|t|f|0|0|0|0|0|0"}},
		{"forced row security", `ALTER TABLE public.corpus_release FORCE ROW LEVEL SECURITY`, map[string]string{"corpus_release": "r|f|t|0|0|0|0|0|0"}},
		{"child table", `CREATE TABLE public.shape_child () INHERITS (public.retired_release)`, map[string]string{"retired_release": "r|f|f|0|0|0|1|0|0"}},
		{"parent table", `CREATE TABLE public.shape_base (country text, db_name text, retired_at timestamptz, retain_until timestamptz, dropped_at timestamptz, dump_sha256 text, corpus_kind text);
ALTER TABLE public.retired_release INHERIT public.shape_base`, map[string]string{"retired_release": "r|f|f|0|0|0|1|0|0"}},
		{"incoming foreign key", `CREATE TABLE public.shape_ref (country text REFERENCES public.corpus_release (country) ON DELETE CASCADE)`, map[string]string{"corpus_release": "r|f|f|0|0|0|0|1|0"}},
		{"outgoing foreign key", `ALTER TABLE public.retired_release ADD FOREIGN KEY (country) REFERENCES public.frameworks_release (country)`, map[string]string{"retired_release": "r|f|f|0|0|0|0|1|0", "frameworks_release": "r|f|f|0|0|0|0|1|0"}},
		{"default calls a function", helper + `ALTER TABLE public.release_journal ALTER COLUMN message SET DEFAULT public.shape_f()`, map[string]string{"release_journal": "r|f|f|0|0|0|0|0|1"}},
		{"check calls a function", helper + `ALTER TABLE public.corpus_release ADD CHECK (public.shape_f() IS NOT NULL)`, map[string]string{"corpus_release": "r|f|f|0|0|0|0|0|1"}},
		{"expression index", helper + `CREATE INDEX shape_i ON public.corpus_release ((public.shape_f()))`, map[string]string{"corpus_release": "r|f|f|0|0|0|0|0|1"}},
		{"partial index", helper + `CREATE INDEX shape_i ON public.retired_release (country) WHERE public.shape_f() IS NULL`, map[string]string{"retired_release": "r|f|f|0|0|0|0|0|1"}},
		{"domain column", `CREATE DOMAIN public.shape_d AS text; ALTER TABLE public.corpus_release ALTER COLUMN activated_by TYPE public.shape_d`, map[string]string{"corpus_release": "r|f|f|0|0|0|0|0|2"}},
		{"enum column", `CREATE TYPE public.shape_e AS ENUM ('a'); ALTER TABLE public.frameworks_release ADD COLUMN extra public.shape_e`, map[string]string{"frameworks_release": "r|f|f|0|0|0|0|0|2"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			tx, beginErr := conn.Begin(ctx)
			if beginErr != nil {
				t.Fatal(beginErr)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if test.setup != "" {
				if _, err := tx.Exec(ctx, test.setup); err != nil {
					t.Fatal(err)
				}
			}
			found := shapeRows(ctx, t, tx, query)
			if len(found) != len(releaseTables) {
				t.Fatalf("got %d rows, want %d: %v", len(found), len(releaseTables), found)
			}
			for _, table := range releaseTables {
				want := healthy
				if override, ok := test.want[table]; ok {
					want = override
				}
				if found[table] != want {
					t.Errorf("%s: got %q, want %q", table, found[table], want)
				}
			}
		})
	}
}
