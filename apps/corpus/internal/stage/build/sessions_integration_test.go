//go:build integration

package build

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/testactivity"
	"danny.vn/trachuan/internal/testpg"
	"danny.vn/trachuan/internal/testwait"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func waitSessionProbe(t *testing.T, observer *pgx.Conn, user string, pid uint32, application string, done <-chan error) {
	t.Helper()
	guard := testwait.Context(t, context.Background())
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	const query = `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=$1 AND usesysid IS NOT NULL)`
	for {
		var seen bool
		if err := observer.QueryRow(guard, `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_stat_activity WHERE usename=$1 AND ($2::bigint=0 OR pid=$2) AND query=$3 AND state='idle' AND ($4='' OR application_name=$4))`, user, int64(pid), query, application).Scan(&seen); err != nil {
			t.Fatal(err)
		}
		if seen {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("database operation ended before checking clients: %v", err)
		case <-guard.Done():
			t.Fatal("database operation did not check clients")
		case <-ticker.C:
		}
	}
}

func TestTemporaryDatabase_ClientSessions(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	builder := testpg.NewBuilder(t)
	admin, err := pgx.Connect(ctx, builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	rel := testpg.Release(t)
	sum := sha256.Sum256([]byte(rel))
	temp := fmt.Sprintf("corpus_tmp_vn_%x", sum[:12])
	final := "corpus_vn_" + rel
	marker := testOwnershipMarker(t, "a", "built")
	cfg := Config{Template: builder.Template}
	if err = recreateTemporary(ctx, admin, cfg, temp, marker); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testpg.DropCorpusDatabase(t, admin, temp, "vn/"+rel)
		testpg.DropCorpusDatabase(t, admin, final, "vn/"+rel)
	})
	waitClosed := func(pid uint32) {
		t.Helper()
		guard := testwait.Context(t, context.Background())
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			var active bool
			if queryErr := admin.QueryRow(guard, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=$1)`, pid).Scan(&active); queryErr != nil {
				t.Fatal(queryErr)
			}
			if !active {
				return
			}
			select {
			case <-guard.Done():
				t.Fatal("client did not disconnect")
			case <-ticker.C:
			}
		}
	}
	ownCfg := admin.Config().Copy()
	ownCfg.Database = temp
	own, err := pgx.ConnectConfig(ctx, ownCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func(c *pgx.Conn) { _ = c.Close(ctx) }(own)
	const short = 200 * time.Millisecond
	if err = recreateTemporaryWithin(ctx, admin, cfg, temp, marker, short); err == nil || !strings.Contains(err.Error(), "active sessions") {
		t.Fatalf("same-role client was not refused: %v", err)
	}
	if err = own.Close(ctx); err != nil {
		t.Fatal(err)
	}
	waitClosed(own.PgConn().PID())
	closing, err := pgx.ConnectConfig(ctx, ownCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closing.Close(context.Background()) }()
	observer, base, err := testpg.OpenAdministrator(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = observer.Close(context.Background()) }()
	if _, err = admin.Exec(ctx, `SELECT 1`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- recreateTemporary(ctx, admin, cfg, temp, marker) }()
	waitSessionProbe(t, observer, admin.Config().User, admin.PgConn().PID(), "", done)
	if err = closing.Close(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatalf("session closing during the grace was not awaited: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("database recreation did not finish")
	}
	base.Path = "/" + temp
	foreign, err := pgx.Connect(ctx, base.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = foreign.Close(ctx) }()
	if err = recreateTemporaryWithin(ctx, admin, cfg, temp, marker, short); err == nil || !strings.Contains(err.Error(), "active sessions") {
		t.Fatalf("foreign client was not refused: %v", err)
	}
	own, err = pgx.ConnectConfig(ctx, ownCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func(c *pgx.Conn) { _ = c.Close(ctx) }(own)
	if err = renameToFinal(ctx, admin, temp, final); err == nil || !strings.Contains(err.Error(), "foreign sessions") {
		t.Fatalf("foreign client was not refused on rename: %v", err)
	}
	if err = foreign.Close(ctx); err != nil {
		t.Fatal(err)
	}
	waitClosed(foreign.PgConn().PID())
	if err = renameToFinal(ctx, admin, temp, final); err != nil {
		t.Fatalf("rename with own client: %v", err)
	}
	if err = own.Ping(ctx); err == nil {
		t.Fatal("own client survived rename")
	}
}

type connectAfterCheck struct {
	cfg     *pgx.ConnConfig
	waiting bool
	client  *pgx.Conn
	err     error
}

func (tracer *connectAfterCheck) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	tracer.waiting = strings.Contains(data.SQL, "FROM pg_stat_activity WHERE datname=$1 AND usesysid IS NOT NULL") && tracer.client == nil
	return ctx
}

func (tracer *connectAfterCheck) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	if tracer.waiting && data.Err == nil {
		tracer.waiting = false
		tracer.client, tracer.err = pgx.ConnectConfig(ctx, tracer.cfg)
	}
}

func TestRecoveryDrop_ClientConnectsAfterCheck(t *testing.T) {
	ctx := testwait.Context(t, context.Background())
	builder := testpg.NewBuilder(t)
	setup, err := pgx.Connect(ctx, builder.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setup.Close(ctx) })
	rel := testpg.Release(t)
	sum := sha256.Sum256([]byte(rel))
	name := fmt.Sprintf("corpus_tmp_vn_%x", sum[:12])
	marker := testOwnershipMarker(t, "a", "built")
	cfg := Config{Template: builder.Template}
	if err = recreateTemporary(ctx, setup, cfg, name, marker); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testpg.DropCorpusDatabase(t, setup, name, "vn/"+rel)
	})
	clientCfg := setup.Config().Copy()
	clientCfg.Database = name
	tracer := &connectAfterCheck{cfg: clientCfg}
	adminCfg := setup.Config().Copy()
	adminCfg.Tracer = tracer
	admin, err := pgx.ConnectConfig(ctx, adminCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	err = recreateTemporary(ctx, admin, cfg, name, marker)
	if tracer.err != nil || tracer.client == nil {
		t.Fatalf("connect after check: %v", tracer.err)
	}
	defer func() { _ = tracer.client.Close(ctx) }()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55006" {
		t.Fatalf("expected 55006: %v", err)
	}
	if err = tracer.client.Ping(ctx); err != nil {
		t.Fatalf("client disconnected: %v", err)
	}
}

func TestResolve_TemporarySessionClosingWithinGraceIsAwaited(t *testing.T) {
	f := recoverySetup(t)
	ctx := testwait.Context(t, context.Background())
	temp := "corpus_tmp_vn_" + f.item.InputHash[:24]
	if _, err := f.admin.Exec(ctx, "COMMENT ON DATABASE "+pgx.Identifier{temp}.Sanitize()+" IS NULL"); err != nil {
		t.Fatal(err)
	}
	clientCfg := f.admin.Config().Copy()
	clientCfg.Database = temp
	client, err := pgx.ConnectConfig(ctx, clientCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close(context.Background()) }()
	application := "test-session-" + f.item.InputHash[:16]
	builderURL, err := url.Parse(f.cfg.BuilderURL)
	if err != nil {
		t.Fatal(err)
	}
	params := builderURL.Query()
	params.Set("application_name", application)
	builderURL.RawQuery = params.Encode()
	f.cfg.BuilderURL = builderURL.String()
	done := make(chan error, 1)
	go func() {
		_, operationErr := EnsureDatabase(ctx, f.cfg, f.env.Artifacts, f.art, f.run)
		done <- operationErr
	}()
	waitSessionProbe(t, f.admin, f.admin.Config().User, 0, application, done)
	if err = client.Close(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err != nil {
			testactivity.Log(t, f.admin, temp)
			t.Fatalf("session closing during the grace was not awaited: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("database recovery did not finish")
	}
}
