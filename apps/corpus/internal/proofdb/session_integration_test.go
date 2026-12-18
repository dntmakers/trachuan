//go:build integration && frameworksproof

package proofdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	stagebuild "danny.vn/trachuan/apps/corpus/internal/stage/build"
	"danny.vn/trachuan/internal/testpg"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type databaseFixture struct {
	work, proof, attempt, release, runKey string
	cfg                                   stagebuild.Config
	admin                                 *pgx.Conn
}

func newDatabaseFixture(t *testing.T) databaseFixture {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("private filesystem ACL checks require Darwin")
	}
	work, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(work, 0700))
	data := make([]byte, 32)
	_, err = rand.Read(data)
	require.NoError(t, err)
	id, attempt := hex.EncodeToString(data[:16]), hex.EncodeToString(data[16:])
	require.NoError(t, os.MkdirAll(filepath.Join(work, "proof", id), 0700))
	builder := testpg.NewBuilder(t)
	admin, _, err := testpg.OpenAdministrator(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	reserved, runKey, err := testpg.CreateCorpus(t.Context(), admin, t.Name())
	require.NoError(t, err)
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, admin, reserved, runKey) })
	t.Cleanup(func() {
		for slot := 0; slot < 2; slot++ {
			name := fmt.Sprintf("frameworks_proof_%s_%d", id, slot)
			var exists bool
			if err := admin.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); err != nil {
				t.Error("inspect test cleanup database")
				continue
			}
			if exists && !testpg.DropCorpusDatabase(t, admin, name, runKey) {
				t.Error("proof test database remains")
			}
		}
	})
	return databaseFixture{work: work, proof: id, attempt: attempt, release: strings.TrimPrefix(runKey, "vn/"), runKey: runKey, cfg: stagebuild.Config{BuilderURL: builder.URL, Template: builder.Template}, admin: admin}
}

func (f databaseFixture) journalEntry(t *testing.T) journalEntry {
	t.Helper()
	j, err := openJournal(f.work, f.proof)
	require.NoError(t, err)
	slot, err := j.nextSlot()
	require.NoError(t, err)
	entry, err := newEntry(f.work, f.proof, f.release, f.attempt, slot)
	require.NoError(t, err)
	entry.Cluster, err = stagebuild.DatabaseClusterID(t.Context(), f.cfg)
	require.NoError(t, err)
	require.NoError(t, j.record(entry))
	require.NoError(t, j.close())
	return entry
}

func (f databaseFixture) exists(t *testing.T, name string) bool {
	t.Helper()
	var exists bool
	require.NoError(t, f.admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists))
	return exists
}

func (f databaseFixture) create(t *testing.T, entry journalEntry, marker *string) {
	t.Helper()
	_, err := f.admin.Exec(t.Context(), `CREATE DATABASE `+pgx.Identifier{entry.Name}.Sanitize())
	require.NoError(t, err)
	var oid uint32
	require.NoError(t, f.admin.QueryRow(t.Context(), `SELECT oid FROM pg_database WHERE datname=$1`, entry.Name).Scan(&oid))
	setMarker := func(value string) {
		t.Helper()
		var quoted string
		require.NoError(t, f.admin.QueryRow(context.Background(), `SELECT quote_literal($1::text)`, value).Scan(&quoted))
		_, markErr := f.admin.Exec(context.Background(), `COMMENT ON DATABASE `+pgx.Identifier{entry.Name}.Sanitize()+` IS `+quoted)
		require.NoError(t, markErr)
	}
	if marker != nil {
		setMarker(*marker)
	}
	t.Cleanup(func() {
		var found uint32
		queryErr := f.admin.QueryRow(context.Background(), `SELECT oid FROM pg_database WHERE datname=$1`, entry.Name).Scan(&found)
		if errors.Is(queryErr, pgx.ErrNoRows) {
			return
		}
		if queryErr != nil || found != oid {
			t.Error("test database identity changed")
			return
		}
		setMarker(entry.Marker)
		testpg.DropCorpusDatabase(t, f.admin, entry.Name, f.runKey)
	})
}

func TestBuilder_ReadsClusterIdentity(t *testing.T) {
	f := newDatabaseFixture(t)
	conn, err := pgx.Connect(t.Context(), f.cfg.BuilderURL)
	require.NoError(t, err)
	defer func() { require.NoError(t, conn.Close(context.Background())) }()
	var major int
	require.NoError(t, conn.QueryRow(t.Context(), `SELECT current_setting('server_version_num')::int / 10000`).Scan(&major))
	require.GreaterOrEqual(t, major, 18)
	t.Logf("PostgreSQL major version %d", major)
	var id string
	require.NoError(t, conn.QueryRow(t.Context(), `SELECT system_identifier::text FROM pg_control_system()`).Scan(&id))
	require.NotEmpty(t, id)
}

func TestDrain_RejectsWrongClusterForMissingDatabase(t *testing.T) {
	f := newDatabaseFixture(t)
	j, err := openJournal(f.work, f.proof)
	require.NoError(t, err)
	slot, err := j.nextSlot()
	require.NoError(t, err)
	entry, err := newEntry(f.work, f.proof, f.release, f.attempt, slot)
	require.NoError(t, err)
	entry.Cluster = "1"
	require.NoError(t, j.record(entry))
	require.NoError(t, j.close())
	require.ErrorIs(t, Drain(t.Context(), f.work, f.proof, f.cfg), ErrCleanup)
	j, err = openJournal(f.work, f.proof)
	require.NoError(t, err)
	entries, err := j.entries()
	require.NoError(t, err)
	require.Equal(t, []journalEntry{entry}, entries)
	require.NoError(t, j.close())
}

func TestDrain_RejectsWrongClusterForOwnedDatabase(t *testing.T) {
	f := newDatabaseFixture(t)
	j, err := openJournal(f.work, f.proof)
	require.NoError(t, err)
	slot, err := j.nextSlot()
	require.NoError(t, err)
	entry, err := newEntry(f.work, f.proof, f.release, f.attempt, slot)
	require.NoError(t, err)
	entry.Cluster = "1"
	require.NoError(t, j.record(entry))
	require.NoError(t, j.close())
	f.create(t, entry, &entry.Marker)
	_, err = f.admin.Exec(t.Context(), `ALTER DATABASE `+pgx.Identifier{entry.Name}.Sanitize()+` OWNER TO `+pgx.Identifier{mustBuilderRole(t, f.cfg.BuilderURL)}.Sanitize())
	require.NoError(t, err)
	require.ErrorIs(t, Drain(t.Context(), f.work, f.proof, f.cfg), ErrCleanup)
	require.True(t, f.exists(t, entry.Name))
}

func TestDrain_RecoversJournaledMissingAndOwnedDatabases(t *testing.T) {
	for _, created := range []bool{false, true} {
		t.Run(fmt.Sprint(created), func(t *testing.T) {
			f := newDatabaseFixture(t)
			entry := f.journalEntry(t)
			if created {
				f.create(t, entry, &entry.Marker)
				_, err := f.admin.Exec(t.Context(), `ALTER DATABASE `+pgx.Identifier{entry.Name}.Sanitize()+` OWNER TO `+pgx.Identifier{mustBuilderRole(t, f.cfg.BuilderURL)}.Sanitize())
				require.NoError(t, err)
			}
			if created {
				s, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
				require.NoError(t, err)
				require.NoError(t, s.Close())
			} else {
				require.NoError(t, Drain(t.Context(), f.work, f.proof, f.cfg))
			}
			require.False(t, f.exists(t, entry.Name))
			j, err := openJournal(f.work, f.proof)
			require.NoError(t, err)
			records, err := j.entries()
			require.NoError(t, err)
			require.Empty(t, records)
			require.NoError(t, j.close())
		})
	}
}

func mustBuilderRole(t *testing.T, raw string) string {
	t.Helper()
	cfg, err := pgx.ParseConfig(raw)
	require.NoError(t, err)
	return cfg.User
}

func TestDrain_RefusesForeignOrUnmarkedDatabases(t *testing.T) {
	for _, scenario := range []string{"foreign", "unmarked", "different proof"} {
		t.Run(scenario, func(t *testing.T) {
			f := newDatabaseFixture(t)
			entry := f.journalEntry(t)
			marker := &entry.Marker
			if scenario == "unmarked" {
				marker = nil
			}
			if scenario == "different proof" {
				other, err := newEntry(f.work, "ffffffffffffffffffffffffffffffff", entry.Release, f.attempt, entry.Slot)
				require.NoError(t, err)
				marker = &other.Marker
			}
			f.create(t, entry, marker)
			if scenario != "foreign" {
				_, err := f.admin.Exec(t.Context(), `ALTER DATABASE `+pgx.Identifier{entry.Name}.Sanitize()+` OWNER TO `+pgx.Identifier{mustBuilderRole(t, f.cfg.BuilderURL)}.Sanitize())
				require.NoError(t, err)
			}
			_, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
			require.ErrorIs(t, err, ErrCleanup)
			require.True(t, f.exists(t, entry.Name))
			j, err := openJournal(f.work, f.proof)
			require.NoError(t, err)
			records, err := j.entries()
			require.NoError(t, err)
			require.Equal(t, []journalEntry{entry}, records)
			require.NoError(t, j.close())
		})
	}
}

func TestSession_LeavesOrdinaryDatabaseUntouched(t *testing.T) {
	f := newDatabaseFixture(t)
	name, runKey, err := testpg.CreateCorpus(t.Context(), f.admin, t.Name())
	require.NoError(t, err)
	rel := strings.TrimPrefix(runKey, "vn/")
	ordinary := "frameworks_" + rel
	_, err = f.admin.Exec(t.Context(), `ALTER DATABASE `+pgx.Identifier{name}.Sanitize()+` RENAME TO `+pgx.Identifier{ordinary}.Sanitize())
	if err != nil {
		testpg.DropCorpusDatabase(t, f.admin, name, runKey)
		t.Fatal("rename invented ordinary database")
	}
	t.Cleanup(func() { testpg.DropCorpusDatabase(t, f.admin, ordinary, runKey) })
	ordinaryCfg := f.admin.Config().Copy()
	ordinaryCfg.Database = ordinary
	ordinaryConn, err := pgx.ConnectConfig(t.Context(), ordinaryCfg)
	require.NoError(t, err)
	defer func() { require.NoError(t, ordinaryConn.Close(context.Background())) }()
	_, err = ordinaryConn.Exec(t.Context(), `CREATE SCHEMA proof_test; CREATE TABLE proof_test.rows (value text); INSERT INTO proof_test.rows VALUES ('survives')`)
	require.NoError(t, err)
	var oid uint32
	require.NoError(t, f.admin.QueryRow(t.Context(), `SELECT oid FROM pg_database WHERE datname=$1`, ordinary).Scan(&oid))
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	err = session.WithDatabase(t.Context(), rel, f.attempt, func(context.Context, *pgx.Conn, *Resources) error {
		require.True(t, f.exists(t, ordinary))
		return nil
	})
	require.NoError(t, err)
	require.NoError(t, session.Close())
	require.True(t, f.exists(t, ordinary))
	var after uint32
	require.NoError(t, f.admin.QueryRow(t.Context(), `SELECT oid FROM pg_database WHERE datname=$1`, ordinary).Scan(&after))
	require.Equal(t, oid, after)
	var value string
	require.NoError(t, ordinaryConn.QueryRow(t.Context(), `SELECT value FROM proof_test.rows`).Scan(&value))
	require.Equal(t, "survives", value)
}

func TestSession_RefusesExistingDatabase(t *testing.T) {
	f := newDatabaseFixture(t)
	entry, err := newEntry(f.work, f.proof, f.release, f.attempt, 0)
	require.NoError(t, err)
	identity, err := json.Marshal(struct {
		Work    string `json:"work"`
		Proof   string `json:"proof"`
		Release string `json:"release"`
		Attempt string `json:"attempt"`
		Slot    uint32 `json:"slot"`
	}{f.work, f.proof, f.release, f.attempt, 0})
	require.NoError(t, err)
	marker, err := json.Marshal(struct {
		RunKey   string `json:"run_key"`
		Instance string `json:"instance"`
	}{f.runKey, string(identity)})
	require.NoError(t, err)
	identityMarker := string(marker)
	f.create(t, entry, &identityMarker)
	_, err = f.admin.Exec(t.Context(), `ALTER DATABASE `+pgx.Identifier{entry.Name}.Sanitize()+` OWNER TO `+pgx.Identifier{mustBuilderRole(t, f.cfg.BuilderURL)}.Sanitize())
	require.NoError(t, err)
	var oid uint32
	require.NoError(t, f.admin.QueryRow(t.Context(), `SELECT oid FROM pg_database WHERE datname=$1`, entry.Name).Scan(&oid))
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	err = session.WithDatabase(t.Context(), f.release, f.attempt, func(context.Context, *pgx.Conn, *Resources) error { return nil })
	require.Error(t, err)
	var after uint32
	require.NoError(t, f.admin.QueryRow(t.Context(), `SELECT oid FROM pg_database WHERE datname=$1`, entry.Name).Scan(&after))
	require.Equal(t, oid, after)
	var afterMarker string
	require.NoError(t, f.admin.QueryRow(t.Context(), `SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname=$1`, entry.Name).Scan(&afterMarker))
	require.Equal(t, identityMarker, afterMarker)
	require.ErrorIs(t, session.Close(), ErrCleanup)
}

func TestSession_UsesUniqueDatabaseSlots(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	var names []string
	for range 2 {
		err = session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, _ *Resources) error {
			var name string
			if queryErr := conn.QueryRow(ctx, `SELECT current_database()`).Scan(&name); queryErr != nil {
				return queryErr
			}
			names = append(names, name)
			return nil
		})
		require.NoError(t, err)
	}
	require.NotEqual(t, names[0], names[1])
	require.NoError(t, session.Close())
}

func TestSession_CallbackErrorDropsOwnedDatabase(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	failure := errors.New("invented")
	closed := false
	var name string
	err = session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		require.NoError(t, resources.Register(func() error { closed = true; return nil }))
		require.NoError(t, conn.QueryRow(ctx, `SELECT current_database()`).Scan(&name))
		return failure
	})
	require.ErrorIs(t, err, failure)
	require.True(t, closed)
	require.NotEmpty(t, name)
	require.False(t, f.exists(t, name))
	require.NoError(t, session.Close())
}

func TestSession_CloserFailureRetainsDatabase(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	var name string
	err = session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		require.NoError(t, conn.QueryRow(ctx, `SELECT current_database()`).Scan(&name))
		return resources.Register(func() error { return errors.New("invented failure") })
	})
	require.ErrorIs(t, err, ErrCleanup)
	require.True(t, f.exists(t, name))
	require.ErrorIs(t, session.Close(), ErrCleanup)
	require.ErrorIs(t, Drain(t.Context(), f.work, f.proof, f.cfg), ErrLocked)
	require.True(t, f.exists(t, name))
}

func TestSession_RejectsFallbackEndpoint(t *testing.T) {
	f := newDatabaseFixture(t)
	original, err := pgx.ParseConfig(f.cfg.BuilderURL)
	require.NoError(t, err)
	u, err := url.Parse(f.cfg.BuilderURL)
	require.NoError(t, err)
	q := u.Query()
	q.Set("host", "127.0.0.1,127.0.0.1")
	q.Set("port", fmt.Sprintf("1,%d", original.Port))
	u.RawQuery = q.Encode()
	f.cfg.BuilderURL = u.String()
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.Nil(t, session)
	require.ErrorIs(t, err, ErrBinding)
}

func TestSession_ToolCheckIgnoresShadowCatalog(t *testing.T) {
	f := newDatabaseFixture(t)
	u, err := url.Parse(f.cfg.BuilderURL)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", "proof_shadow,pg_catalog")
	u.RawQuery = q.Encode()
	f.cfg.BuilderURL = u.String()
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	var name, marker string
	called := false
	err = session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		if queryErr := conn.QueryRow(ctx, `SELECT pg_catalog.current_database()`).Scan(&name); queryErr != nil {
			return queryErr
		}
		if queryErr := f.admin.QueryRow(ctx, `SELECT pg_catalog.shobj_description(oid, 'pg_database') FROM pg_catalog.pg_database WHERE datname=$1`, name).Scan(&marker); queryErr != nil {
			return queryErr
		}
		var quoted string
		if queryErr := conn.QueryRow(ctx, `SELECT pg_catalog.quote_literal($1::text)`, marker).Scan(&quoted); queryErr != nil {
			return queryErr
		}
		statement := `CREATE SCHEMA proof_shadow; CREATE TABLE proof_shadow.pg_database AS SELECT datname, oid, datdba FROM pg_catalog.pg_database; CREATE TABLE proof_shadow.pg_roles AS SELECT rolname, oid FROM pg_catalog.pg_roles; CREATE FUNCTION proof_shadow.shobj_description(oid, name) RETURNS text LANGUAGE SQL AS $body$ SELECT ` + quoted + `::text $body$`
		if _, execErr := conn.Exec(ctx, statement); execErr != nil {
			return execErr
		}
		if _, execErr := f.admin.Exec(ctx, `COMMENT ON DATABASE `+pgx.Identifier{name}.Sanitize()+` IS 'other'`); execErr != nil {
			return execErr
		}
		return resources.WithTool(ctx, func(context.Context, stagebuild.Config, string) error {
			called = true
			return nil
		})
	})
	require.ErrorIs(t, err, ErrCleanup)
	require.ErrorIs(t, session.Close(), ErrCleanup)
	var quoted string
	require.NoError(t, f.admin.QueryRow(t.Context(), `SELECT pg_catalog.quote_literal($1::text)`, marker).Scan(&quoted))
	_, err = f.admin.Exec(t.Context(), `COMMENT ON DATABASE `+pgx.Identifier{name}.Sanitize()+` IS `+quoted)
	require.NoError(t, err)
	require.NoError(t, Drain(t.Context(), f.work, f.proof, f.cfg))
	require.False(t, called)
}

func TestSession_ToolPostcheckRetainsJournal(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	var name, marker string
	var toolErr error
	restore := func() error {
		var quoted string
		if quoteErr := f.admin.QueryRow(context.Background(), `SELECT quote_literal($1::text)`, marker).Scan(&quoted); quoteErr != nil {
			return quoteErr
		}
		_, commentErr := f.admin.Exec(context.Background(), `COMMENT ON DATABASE `+pgx.Identifier{name}.Sanitize()+` IS `+quoted)
		return commentErr
	}
	err = session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		if queryErr := conn.QueryRow(ctx, `SELECT current_database()`).Scan(&name); queryErr != nil {
			return queryErr
		}
		if queryErr := f.admin.QueryRow(ctx, `SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname=$1`, name).Scan(&marker); queryErr != nil {
			return queryErr
		}
		toolErr = resources.WithTool(ctx, func(ctx context.Context, cfg stagebuild.Config, toolName string) error {
			require.True(t, cfg.BuilderURL == f.cfg.BuilderURL)
			require.Equal(t, name, toolName)
			t.Cleanup(func() {
				var exists bool
				if existsErr := f.admin.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); existsErr != nil {
					t.Error("check test database")
					return
				}
				if exists && restore() != nil {
					t.Error("restore test database marker")
				}
			})
			_, changeErr := f.admin.Exec(ctx, `COMMENT ON DATABASE `+pgx.Identifier{name}.Sanitize()+` IS 'other'`)
			return changeErr
		})
		return nil
	})
	require.ErrorIs(t, toolErr, ErrBinding)
	require.ErrorIs(t, err, ErrBinding)
	require.ErrorIs(t, err, ErrCleanup)
	require.True(t, f.exists(t, name))
	require.ErrorIs(t, session.Close(), ErrCleanup)
	j, err := openJournal(f.work, f.proof)
	require.NoError(t, err)
	entries, err := j.entries()
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, name, entries[0].Name)
	require.NoError(t, j.close())
	require.NoError(t, restore())
	require.NoError(t, Drain(t.Context(), f.work, f.proof, f.cfg))
}

func TestSession_CallbackPanicDropsOwnedDatabase(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	var name string
	require.Panics(t, func() {
		_ = session.WithDatabase(t.Context(), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, _ *Resources) error {
			require.NoError(t, conn.QueryRow(ctx, `SELECT current_database()`).Scan(&name))
			panic("invented")
		})
	})
	require.NotEmpty(t, name)
	require.False(t, f.exists(t, name))
	require.NoError(t, session.Close())
}

func TestSession_CancellationDropsOwnedDatabase(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	var name string
	closed := false
	err = session.WithDatabase(ctx, f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		require.NoError(t, resources.Register(func() error { closed = true; return nil }))
		require.NoError(t, conn.QueryRow(ctx, `SELECT current_database()`).Scan(&name))
		pool, poolErr := resources.OpenPool(ctx)
		require.NoError(t, poolErr)
		require.NoError(t, pool.Ping(ctx))
		cancel()
		return ctx.Err()
	})
	require.ErrorIs(t, err, context.Canceled)
	require.True(t, closed)
	require.NotEmpty(t, name)
	require.False(t, f.exists(t, name))
	require.NoError(t, session.Close())
}

func TestSession_WatcherFailureKeepsToolPostcheckBinding(t *testing.T) {
	f := newDatabaseFixture(t)
	session, err := Acquire(t.Context(), f.work, f.proof, f.cfg)
	require.NoError(t, err)
	var name, marker string
	var toolErr error
	restore := func() error {
		var quoted string
		if quoteErr := f.admin.QueryRow(context.Background(), `SELECT quote_literal($1::text)`, marker).Scan(&quoted); quoteErr != nil {
			return quoteErr
		}
		_, commentErr := f.admin.Exec(context.Background(), `COMMENT ON DATABASE `+pgx.Identifier{name}.Sanitize()+` IS `+quoted)
		return commentErr
	}
	err = session.WithDatabase(testwait.Context(t, t.Context()), f.release, f.attempt, func(ctx context.Context, conn *pgx.Conn, resources *Resources) error {
		if queryErr := conn.QueryRow(ctx, `SELECT current_database()`).Scan(&name); queryErr != nil {
			return queryErr
		}
		if queryErr := f.admin.QueryRow(ctx, `SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname=$1`, name).Scan(&marker); queryErr != nil {
			return queryErr
		}
		t.Cleanup(func() {
			var exists bool
			if existsErr := f.admin.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname=$1)`, name).Scan(&exists); existsErr != nil {
				t.Error("check test database")
				return
			}
			if exists && restore() != nil {
				t.Error("restore test database marker")
			}
		})
		toolErr = resources.WithTool(ctx, func(ctx context.Context, _ stagebuild.Config, _ string) error {
			if _, changeErr := f.admin.Exec(ctx, `COMMENT ON DATABASE `+pgx.Identifier{name}.Sanitize()+` IS 'other'`); changeErr != nil {
				return changeErr
			}
			var terminated int
			if queryErr := f.admin.QueryRow(ctx, `SELECT count(*) FILTER (WHERE pg_catalog.pg_terminate_backend(a.pid)) FROM pg_catalog.pg_stat_activity a WHERE a.usename=$1 AND EXISTS(SELECT 1 FROM pg_catalog.pg_locks l WHERE l.pid=a.pid AND l.locktype='advisory' AND l.granted)`, mustBuilderRole(t, f.cfg.BuilderURL)).Scan(&terminated); queryErr != nil {
				return queryErr
			}
			if terminated != 1 {
				return errors.New("lock holder not terminated")
			}
			<-ctx.Done()
			return ctx.Err()
		})
		return toolErr
	})
	require.ErrorIs(t, toolErr, context.Canceled)
	require.ErrorIs(t, toolErr, ErrBinding)
	require.ErrorContains(t, err, "build lock connection lost")
	require.ErrorIs(t, err, ErrBinding)
	require.ErrorIs(t, err, ErrCleanup)
	require.True(t, f.exists(t, name))
	require.ErrorIs(t, session.Close(), ErrCleanup)
	j, err := openJournal(f.work, f.proof)
	require.NoError(t, err)
	entries, err := j.entries()
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, name, entries[0].Name)
	require.NoError(t, j.close())
	require.NoError(t, restore())
	require.NoError(t, Drain(t.Context(), f.work, f.proof, f.cfg))
	require.False(t, f.exists(t, name))
}
