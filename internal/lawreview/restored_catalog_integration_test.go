//go:build integration

package lawreview

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
)

func TestRestoredCatalog_MatchesHostLawPolicy(t *testing.T) {
	ctx := context.Background()
	dbURL := testpg.NewDatabase(t, "vector", "ltree")
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var database string
	if err = conn.QueryRow(ctx, `SELECT current_database()`).Scan(&database); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, `REVOKE ALL ON DATABASE `+pgx.Identifier{database}.Sanitize()+` FROM PUBLIC;
REVOKE EXECUTE ON FUNCTION pg_catalog.lo_creat(integer), pg_catalog.lo_create(oid),
 pg_catalog.lo_from_bytea(oid,bytea), pg_catalog.lo_import(text), pg_catalog.lo_import(text,oid) FROM PUBLIC`); err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	rows, err := conn.Query(ctx, `SELECT extname,extversion FROM pg_extension WHERE extname IN ('vector','ltree')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name, version string
		if err = rows.Scan(&name, &version); err != nil {
			t.Fatal(err)
		}
		versions[name] = version
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	raw, err := json.Marshal(versions)
	if err != nil {
		t.Fatal(err)
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("test path unavailable")
	}
	hostPath := filepath.Join(filepath.Dir(file), "..", "..", "deploy", "host")
	script := `import json,sys;sys.path.insert(0,sys.argv[1]);from updater.deploy_release_catalog import law;print(law(json.loads(sys.argv[2])))`
	out, err := exec.Command("python3", "-I", "-c", script, hostPath, string(raw)).Output()
	if err != nil {
		t.Fatal(err)
	}
	hostSQL := string(out)
	for _, tc := range []struct{ name, add, remove string }{
		{"clean", "", ""},
		{"view", "CREATE VIEW public.stray AS SELECT 1 AS value", "DROP VIEW public.stray"},
		{"schema", "CREATE SCHEMA stray", "DROP SCHEMA stray"},
		{"function", "CREATE FUNCTION public.stray() RETURNS integer LANGUAGE sql AS 'SELECT 1'", "DROP FUNCTION public.stray()"},
		{"trigger", "CREATE FUNCTION public.stray() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END'; CREATE TABLE public.fixture(id integer); CREATE TRIGGER stray BEFORE INSERT ON public.fixture FOR EACH ROW EXECUTE FUNCTION public.stray()", "DROP TABLE public.fixture; DROP FUNCTION public.stray()"},
		{"type", "CREATE TYPE public.stray AS ENUM ('a')", "DROP TYPE public.stray"},
		{"extension-schema", "ALTER EXTENSION vector SET SCHEMA pg_catalog", "ALTER EXTENSION vector SET SCHEMA public"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.add != "" {
				if _, e := conn.Exec(ctx, tc.add); e != nil {
					t.Fatal(e)
				}
				defer func() {
					if _, e := conn.Exec(ctx, tc.remove); e != nil {
						t.Error(e)
					}
				}()
			}
			var host string
			if e := conn.QueryRow(ctx, hostSQL).Scan(&host); e != nil {
				t.Fatal(e)
			}
			tx, e := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
			if e != nil {
				t.Fatal(e)
			}
			e = checkRestoredCatalog(ctx, tx, versions, "1; 1259 1 TABLE public fixture owner\n")
			if rollback := tx.Rollback(ctx); rollback != nil {
				t.Fatal(rollback)
			}
			if (e == nil) != (strings.TrimSpace(host) == "ok") {
				t.Fatalf("Go error %v host verdict %q", e, host)
			}
			if tc.name == "clean" && e != nil {
				t.Fatal(e)
			}
			if tc.name != "clean" && e == nil {
				t.Fatal("extra object accepted")
			}
		})
	}
	_, err = conn.Exec(ctx, `CREATE SEQUENCE public.fixture_seq; CREATE TABLE public.fixture(id bigint DEFAULT nextval('public.fixture_seq') PRIMARY KEY CHECK (id > 0)); CREATE TABLE public.fixture_child(id bigint REFERENCES public.fixture(id)); CREATE INDEX fixture_idx ON public.fixture(id); ALTER SEQUENCE public.fixture_seq OWNED BY public.fixture.id`)
	if err != nil {
		t.Fatal(err)
	}
	toc := "1; 1259 1 TABLE public fixture owner\n5; 1259 5 TABLE public fixture_child owner\n2; 1259 2 SEQUENCE public fixture_seq owner\n3; 1259 3 INDEX public fixture_idx owner\n4; 2606 4 CONSTRAINT public fixture fixture_pkey owner\n"
	for _, tc := range []struct {
		name, toc string
		valid     bool
	}{{"listed", toc, true}, {"missing-index", strings.Replace(toc, "3; 1259 3 INDEX public fixture_idx owner\n", "", 1), true}, {"missing-table", strings.Replace(toc, "5; 1259 5 TABLE public fixture_child owner\n", "", 1), false}} {
		t.Run(tc.name, func(t *testing.T) {
			tx, beginErr := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
			if beginErr != nil {
				t.Fatal(beginErr)
			}
			checkErr := checkRestoredCatalog(ctx, tx, versions, tc.toc)
			if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
				t.Fatal(rollbackErr)
			}
			if (checkErr == nil) != tc.valid {
				t.Fatalf("catalog match valid=%v error=%v", tc.valid, checkErr)
			}
		})
	}
	for _, tc := range []struct{ name, add, remove string }{
		{"rls-enabled", "ALTER TABLE public.fixture ENABLE ROW LEVEL SECURITY", "ALTER TABLE public.fixture DISABLE ROW LEVEL SECURITY"},
		{"rls-forced", "ALTER TABLE public.fixture FORCE ROW LEVEL SECURITY", "ALTER TABLE public.fixture NO FORCE ROW LEVEL SECURITY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, execErr := conn.Exec(ctx, tc.add); execErr != nil {
				t.Fatal(execErr)
			}
			defer func() {
				if _, cleanupErr := conn.Exec(ctx, tc.remove); cleanupErr != nil {
					t.Error(cleanupErr)
				}
			}()
			tx, beginErr := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
			if beginErr != nil {
				t.Fatal(beginErr)
			}
			checkErr := checkRestoredCatalog(ctx, tx, versions, toc)
			if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
				t.Fatal(rollbackErr)
			}
			if checkErr == nil {
				t.Fatal("row security accepted")
			}
		})
	}
	_, err = conn.Exec(ctx, `CREATE TABLE public.fixture_excl(id integer, EXCLUDE USING gist (int4range(id,id,'[]') WITH &&))`)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("exclusion-constraint", func(t *testing.T) {
		tx, beginErr := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
		if beginErr != nil {
			t.Fatal(beginErr)
		}
		checkErr := checkRestoredCatalog(ctx, tx, versions, toc+"6; 1259 6 TABLE public fixture_excl owner\n")
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			t.Fatal(rollbackErr)
		}
		if checkErr == nil {
			t.Fatal("exclusion constraint accepted")
		}
	})
}
