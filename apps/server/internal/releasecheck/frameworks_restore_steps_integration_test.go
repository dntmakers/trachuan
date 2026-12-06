//go:build integration

package releasecheck

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type frameworksRestore struct {
	admin                           *pgx.Conn
	base                            *url.URL
	activator, reader               testpg.Builder
	dumpPath, restorePath, psqlPath string
	name, rel                       string
	versions                        map[string]string
	executable, apply, check        string
	configure, options              string
	catalogPath, schemaPath         string
	adminTarget, activatorTarget    *pgx.ConnConfig
	extensions                      []string
}

func newFrameworksRestore(t *testing.T, version int, rel string, builders ...testpg.Builder) *frameworksRestore {
	t.Helper()
	ctx := t.Context()
	r := &frameworksRestore{rel: rel, name: "frameworks_" + rel, extensions: []string{"vector", "ltree"}}
	r.dumpPath, r.restorePath, r.psqlPath = frameworksClients(t)
	var err error
	r.admin, r.base, err = testpg.OpenAdministrator(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.admin.Close(context.Background()) })
	if len(builders) == 0 {
		r.activator, r.reader = testpg.NewBuilder(t), testpg.NewBuilder(t)
	} else if len(builders) == 2 {
		r.activator, r.reader = builders[0], builders[1]
	} else {
		t.Fatal("expected both frameworks restore builders")
	}
	if r.executable, err = schema.ExecutableSQL(version); err != nil {
		t.Fatal(err)
	}
	var available []byte
	if err = r.admin.QueryRow(ctx, `SELECT json_object_agg(name,default_version) FROM pg_available_extensions WHERE name IN ('vector','ltree')`).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(available, &r.versions); err != nil {
		t.Fatal(err)
	}
	activatorConfig, err := pgx.ParseConfig(r.activator.URL)
	if err != nil {
		t.Fatal("parse synthetic activator configuration")
	}
	creator, err := pgx.ConnectConfig(ctx, activatorConfig)
	if err != nil {
		t.Fatal("connect synthetic activator")
	}
	_, err = creator.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{r.name}.Sanitize()+" TEMPLATE template0")
	_ = creator.Close(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.admin.Exec(ctx, "COMMENT ON DATABASE "+pgx.Identifier{r.name}.Sanitize()+` IS '{"run_key":"vn/`+rel+`"}'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, r.admin, r.name, "vn/"+rel) })
	r.options, _ = frameworksUpdater(t, "sql", "ADMIN_OPTIONS")
	r.catalogPath, _ = frameworksUpdater(t, "sql", "CATALOG_PATH")
	r.schemaPath, _ = frameworksUpdater(t, "sql", "SCHEMA_PATH")
	var refused string
	if r.configure, refused = frameworksUpdater(t, "sql", "configure", r.name, r.versions, r.activator.Role, r.reader.Role); refused != "" {
		t.Fatal(refused)
	}
	r.apply, _ = frameworksUpdater(t, "sql", "apply", r.executable)
	if r.check, refused = frameworksUpdater(t, "check", "executable", r.executable, r.versions, r.activator.Role, r.reader.Role); refused != "" {
		t.Fatal(refused)
	}
	r.adminTarget = r.admin.Config().Copy()
	r.adminTarget.Database = r.name
	r.activatorTarget = activatorConfig.Copy()
	r.activatorTarget.Database = r.name
	return r
}

func (r *frameworksRestore) dump(t *testing.T, source *pgxpool.Pool) []byte {
	t.Helper()
	config := source.Config().ConnConfig
	return pgCommand(t, config, r.dumpPath, nil, "-Fc", "-Z", "zstd:1", "--no-owner", "--no-privileges", "--no-comments", config.Database)
}

func (r *frameworksRestore) selectTOC(t *testing.T, dump []byte) (string, string) {
	t.Helper()
	return frameworksUpdater(t, "schema", "toc", string(pgCommand(t, r.adminTarget, r.restorePath, dump, "--list")), r.extensions, r.executable)
}

func (r *frameworksRestore) configureLogs(t *testing.T) string {
	t.Helper()
	return frameworksPsql(t, r.psqlPath, r.adminTarget, r.options, r.configure)
}

func (r *frameworksRestore) restore(t *testing.T, dump []byte, selected string) {
	t.Helper()
	listPath := filepath.Join(t.TempDir(), "restore.list")
	if err := os.WriteFile(listPath, []byte(selected), 0o600); err != nil {
		t.Fatal(err)
	}
	pgCommand(t, r.activatorTarget, r.restorePath, dump, "--dbname", r.name, "--no-owner", "--no-privileges", "--exit-on-error", "--single-transaction", "--use-list", listPath)
}

func (r *frameworksRestore) runApply(t *testing.T) {
	t.Helper()
	frameworksPsql(t, r.psqlPath, r.activatorTarget, r.schemaPath, "SET standard_conforming_strings=on;\n"+r.apply)
}

func (r *frameworksRestore) runCheck(t *testing.T, want string) {
	t.Helper()
	if got := frameworksPsql(t, r.psqlPath, r.activatorTarget, r.catalogPath, "SET standard_conforming_strings=on;\n"+r.check); got != want {
		t.Fatalf("restored database check: got %q, want %q", got, want)
	}
}

func (r *frameworksRestore) grant(t *testing.T) {
	t.Helper()
	grants, _ := frameworksUpdater(t, "sql", "grants", r.name, r.reader.Role)
	frameworksPsql(t, r.psqlPath, r.activatorTarget, r.schemaPath, "SET standard_conforming_strings=on;\n"+grants)
}

func (r *frameworksRestore) readerPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	restoredURL := *r.base
	restoredURL.Path = "/" + r.name
	cfg, err := pgxpool.ParseConfig(restoredURL.String())
	if err != nil {
		t.Fatal("parse restored URL")
	}
	login, err := pgx.ParseConfig(r.reader.URL)
	if err != nil {
		t.Fatal("parse synthetic reader")
	}
	cfg.ConnConfig.User, cfg.ConnConfig.Password = login.User, login.Password
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.MaxConns = 2
	guard, err := frameworksDatabaseConfig("postgres://corpus_reader@localhost/{database}", r.name)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterConnect = guard.AfterConnect
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("open restored reader")
	}
	t.Cleanup(pool.Close)
	return pool
}

func (r *frameworksRestore) restoreAndGrant(t *testing.T, dump []byte) *pgxpool.Pool {
	t.Helper()
	selected, refused := r.selectTOC(t, dump)
	if refused != "" {
		t.Fatalf("updater refused the dump: %s", refused)
	}
	if out := r.configureLogs(t); out != "configured" {
		t.Fatalf("postgres log settings step: %q", out)
	}
	r.restore(t, dump, selected)
	r.runApply(t)
	r.runCheck(t, "ok")
	r.grant(t)
	return r.readerPool(t)
}
