//go:build integration

package store_test

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"danny.vn/trachuan/apps/server/internal/accountflow"
	"danny.vn/trachuan/apps/server/internal/factor"
	"danny.vn/trachuan/apps/server/internal/migrate"
	"danny.vn/trachuan/apps/server/internal/oauth"
	"danny.vn/trachuan/apps/server/internal/seal"
	"danny.vn/trachuan/apps/server/internal/store"
	"danny.vn/trachuan/internal/testpg"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRuntimeGrants_OwnerAppliesManifest(t *testing.T) {
	ctx := context.Background()
	dsn := testpg.NewDatabase(t)
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	database := strings.TrimPrefix(parsed.Path, "/")
	suffix := strings.TrimPrefix(database, "test_")
	ownerName, runtimeName, grantorName := "test_auth_owner_"+suffix, "test_auth_runtime_"+suffix, "test_grantor_"+suffix
	ownerIdent, runtimeIdent, grantorIdent := pgx.Identifier{ownerName}.Sanitize(), pgx.Identifier{runtimeName}.Sanitize(), pgx.Identifier{grantorName}.Sanitize()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	var adminName string
	if operationErr := admin.QueryRow(ctx, `SELECT current_user`).Scan(&adminName); operationErr != nil {
		t.Fatal(operationErr)
	}
	var owner *pgx.Conn
	created := false
	t.Cleanup(func() {
		if owner != nil {
			_ = owner.Close(ctx)
		}
		if !created {
			return
		}
		for _, stmt := range []string{
			"DROP OWNED BY " + runtimeIdent,
			"DROP OWNED BY " + grantorIdent,
			"DROP ROLE IF EXISTS " + grantorIdent,
			"ALTER DATABASE " + pgx.Identifier{database}.Sanitize() + " OWNER TO " + pgx.Identifier{adminName}.Sanitize(),
			"DROP OWNED BY " + ownerIdent,
			"DROP ROLE IF EXISTS " + runtimeIdent,
			"DROP ROLE IF EXISTS " + ownerIdent,
		} {
			if _, operationErr := admin.Exec(ctx, stmt); operationErr != nil {
				t.Errorf("cleanup test roles: %v", operationErr)
			}
		}
	})
	if _, operationErr := admin.Exec(ctx, "CREATE ROLE "+ownerIdent+" LOGIN PASSWORD 'synthetic-2099-password'; CREATE ROLE "+runtimeIdent+" NOLOGIN; CREATE ROLE "+grantorIdent+" NOLOGIN; ALTER DATABASE "+pgx.Identifier{database}.Sanitize()+" OWNER TO "+ownerIdent); operationErr != nil {
		t.Fatal(operationErr)
	}
	created = true
	parsed.User = url.UserPassword(ownerName, "synthetic-2099-password")
	ownerDSN := parsed.String()
	if operationErr := migrate.Up(ctx, ownerDSN); operationErr != nil {
		t.Fatalf("migrate as database owner: %v", operationErr)
	}
	owner, err = pgx.Connect(ctx, ownerDSN)
	if err != nil {
		t.Fatal("connect as test owner")
	}
	manifest, err := os.ReadFile("../../../../deploy/host/auth-runtime-grants.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ReplaceAll(string(manifest), "auth_runtime", runtimeIdent)
	sql = strings.ReplaceAll(sql, "auth_owner", ownerIdent)
	sql = strings.Replace(sql, "'auth'", "'"+database+"'", 1)
	if _, err := owner.Exec(ctx, sql); err != nil {
		t.Fatalf("apply manifest as non-superuser owner: %v", err)
	}
	if _, err := owner.Exec(ctx, "GRANT USAGE ON SCHEMA public TO "+grantorIdent); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, ownerGrant, grant, revoke string }{
		{"table", "UPDATE ON public.corpus_release", "UPDATE ON public.corpus_release", "UPDATE ON public.corpus_release"},
		{"column", "UPDATE (active_db) ON public.corpus_release", "UPDATE (active_db) ON public.corpus_release", "UPDATE (active_db) ON public.corpus_release"},
		{"system_column", "SELECT (ctid) ON public.framework_entitlement_event", "SELECT (ctid) ON public.framework_entitlement_event", "SELECT (ctid) ON public.framework_entitlement_event"},
		{"sequence_column", "SELECT (last_value) ON public.framework_entitlement_id_seq", "SELECT (last_value) ON public.framework_entitlement_id_seq", "SELECT (last_value) ON public.framework_entitlement_id_seq"},
		{"sequence", "USAGE ON SEQUENCE public.framework_entitlement_id_seq", "USAGE ON SEQUENCE public.framework_entitlement_id_seq", "USAGE ON SEQUENCE public.framework_entitlement_id_seq"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := owner.Exec(ctx, "GRANT "+tc.ownerGrant+" TO "+grantorIdent+" WITH GRANT OPTION"); err != nil {
				t.Fatal(err)
			}
			if _, err := admin.Exec(ctx, "SET ROLE "+grantorIdent+"; GRANT "+tc.grant+" TO "+runtimeIdent+"; RESET ROLE"); err != nil {
				t.Fatal(err)
			}
			if _, err := owner.Exec(ctx, sql); err == nil || !strings.Contains(err.Error(), "runtime role has unsafe object privileges") {
				t.Fatalf("manifest accepted or misreported grant from intermediary: %v", err)
			}
			if _, err := owner.Exec(ctx, "ROLLBACK; REVOKE "+tc.revoke+" FROM "+grantorIdent+" CASCADE"); err != nil {
				t.Fatal(err)
			}
		})
	}
	if _, err := store.New(owner).AllowFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: "owner@example.test", Scope: "fw-alpha", By: "operator"}); err != nil {
		t.Fatalf("allow entitlement as non-superuser owner: %v", err)
	}
}

func TestRuntimeGrants_ProtectedHistoryAndSnapshot(t *testing.T) {
	ctx, conn, q := setup(t)
	var database, owner string
	if err := conn.QueryRow(ctx, `SELECT current_database(), current_user`).Scan(&database, &owner); err != nil {
		t.Fatal(err)
	}
	role := "test_runtime_" + strings.TrimPrefix(database, "test_")
	ident := pgx.Identifier{role}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE ROLE "+ident+" NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(ctx, "ROLLBACK; RESET ROLE"); err != nil {
			t.Errorf("reset test role: %v", err)
		}
		if _, err := conn.Exec(ctx, "DROP OWNED BY "+ident); err != nil {
			t.Errorf("revoke test role grants: %v", err)
		}
		if _, err := conn.Exec(ctx, "DROP ROLE "+ident); err != nil {
			t.Errorf("drop test role: %v", err)
		}
	})
	manifest, err := os.ReadFile("../../../../deploy/host/auth-runtime-grants.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, operationErr := conn.Exec(ctx, "GRANT UPDATE (scope) ON framework_entitlement TO "+ident+"; GRANT TEMPORARY ON DATABASE "+pgx.Identifier{database}.Sanitize()+" TO "+ident+"; GRANT CREATE ON SCHEMA public TO "+ident); operationErr != nil {
		t.Fatalf("seed stale grants: %v", operationErr)
	}
	sql := strings.ReplaceAll(string(manifest), "auth_runtime", ident)
	sql = strings.ReplaceAll(sql, "auth_owner", pgx.Identifier{owner}.Sanitize())
	if _, operationErr := conn.Exec(ctx, sql); operationErr == nil {
		t.Fatal("manifest accepted a database other than auth")
	}
	if _, operationErr := conn.Exec(ctx, `ROLLBACK`); operationErr != nil {
		t.Fatal(operationErr)
	}
	sql = strings.Replace(sql, "'auth'", "'"+database+"'", 1)
	if _, operationErr := conn.Exec(ctx, `CREATE SCHEMA runtime_other; GRANT CREATE ON SCHEMA runtime_other TO PUBLIC`); operationErr != nil {
		t.Fatal(operationErr)
	}
	if _, operationErr := conn.Exec(ctx, sql); operationErr == nil {
		t.Fatal("manifest accepted runtime CREATE on another schema")
	}
	if _, operationErr := conn.Exec(ctx, `ROLLBACK; DROP SCHEMA runtime_other`); operationErr != nil {
		t.Fatalf("remove extra schema: %v", operationErr)
	}
	if _, operationErr := conn.Exec(ctx, `CREATE SCHEMA runtime_other; GRANT USAGE ON SCHEMA runtime_other TO PUBLIC; CREATE FUNCTION runtime_other.unsafe() RETURNS integer LANGUAGE sql SECURITY DEFINER AS 'SELECT 1'`); operationErr != nil {
		t.Fatal(operationErr)
	}
	if _, operationErr := conn.Exec(ctx, sql); operationErr == nil {
		t.Fatal("manifest accepted an executable definer routine in another schema")
	}
	if _, operationErr := conn.Exec(ctx, `ROLLBACK; DROP SCHEMA runtime_other CASCADE`); operationErr != nil {
		t.Fatalf("remove extra definer routine: %v", operationErr)
	}
	if _, operationErr := conn.Exec(ctx, "CREATE TABLE runtime_owned(id integer); ALTER TABLE runtime_owned OWNER TO "+ident); operationErr != nil {
		t.Fatalf("seed runtime ownership: %v", operationErr)
	}
	if _, operationErr := conn.Exec(ctx, sql); operationErr == nil {
		t.Fatal("manifest accepted a runtime-owned table")
	}
	if _, operationErr := conn.Exec(ctx, `ROLLBACK; DROP TABLE runtime_owned`); operationErr != nil {
		t.Fatalf("remove runtime-owned table: %v", operationErr)
	}
	if _, operationErr := conn.Exec(ctx, "ALTER ROLE "+ident+" CREATEDB"); operationErr != nil {
		t.Fatal(operationErr)
	}
	if _, operationErr := conn.Exec(ctx, sql); operationErr == nil {
		t.Fatal("manifest accepted runtime CREATEDB")
	}
	if _, operationErr := conn.Exec(ctx, "ROLLBACK; ALTER ROLE "+ident+" NOCREATEDB"); operationErr != nil {
		t.Fatalf("remove runtime CREATEDB: %v", operationErr)
	}
	if _, operationErr := conn.Exec(ctx, "GRANT SET ON PARAMETER log_statement TO "+ident); operationErr != nil {
		t.Fatal(operationErr)
	}
	if _, operationErr := conn.Exec(ctx, sql); operationErr == nil {
		t.Fatal("manifest accepted a runtime parameter grant")
	}
	if _, operationErr := conn.Exec(ctx, "ROLLBACK; REVOKE SET ON PARAMETER log_statement FROM "+ident); operationErr != nil {
		t.Fatalf("remove runtime parameter grant: %v", operationErr)
	}
	for i := 0; i < 2; i++ {
		if _, err = conn.Exec(ctx, sql); err != nil {
			t.Fatalf("apply grant manifest pass %d: %v", i+1, err)
		}
	}
	if _, operationErr := conn.Exec(ctx, `CREATE TABLE runtime_new(id integer); CREATE FUNCTION runtime_new() RETURNS integer LANGUAGE sql AS 'SELECT 1'`); operationErr != nil {
		t.Fatalf("create future objects: %v", operationErr)
	}
	var futureTable, futureFunction bool
	if operationErr := conn.QueryRow(ctx, `SELECT has_table_privilege($1,'public.runtime_new','SELECT'), has_function_privilege($1,'public.runtime_new()','EXECUTE')`, role).Scan(&futureTable, &futureFunction); operationErr != nil || futureTable || futureFunction {
		t.Fatalf("future objects exposed to runtime: table=%t function=%t error=%v", futureTable, futureFunction, operationErr)
	}
	if _, operationErr := conn.Exec(ctx, `DROP FUNCTION runtime_new(); DROP TABLE runtime_new`); operationErr != nil {
		t.Fatal(operationErr)
	}
	account, err := q.CreateAccount(ctx, store.CreateAccountParams{GoogleSub: "grants-subject", Email: "owner@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = q.AllowFrameworkEntitlement(ctx, store.FrameworkAllowance{Email: account.Email, Scope: "fw-alpha", By: "operator"}); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, `INSERT INTO corpus_release(country,active_db,activated_at,activated_by) VALUES ('vn','corpus_vn_20990101',now(),'operator'); INSERT INTO frameworks_release(country,active_db,activated_at,activated_by) VALUES ('vn','frameworks_20990101',now(),'operator')`); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, `INSERT INTO issue_report_export(batch_id,report_id,document_key,anchor,document_number,release,kind,target,suggestion) VALUES ('batch',1,'doc','anchor','number','corpus_vn_20990101','wrong_text','target','{}')`); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, "SET ROLE "+ident); err != nil {
		t.Fatal(err)
	}
	var ownsObject bool
	if operationErr := conn.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relowner=(SELECT oid FROM pg_roles WHERE rolname=current_user))`).Scan(&ownsObject); operationErr != nil || ownsObject {
		t.Fatalf("runtime owns an application relation: %t, %v", ownsObject, operationErr)
	}
	var triggerRoutines, definerRoutines int
	if operationErr := conn.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE p.prosecdef) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname='public' AND p.proname IN ('require_account_credential','reject_framework_entitlement_event_change')`).Scan(&triggerRoutines, &definerRoutines); operationErr != nil || triggerRoutines != 2 || definerRoutines != 0 {
		t.Fatalf("trigger routine rights: count=%d definer=%d error=%v", triggerRoutines, definerRoutines, operationErr)
	}
	snapshot, err := q.FrameworkAccessSnapshot(ctx, account.ID)
	if err != nil || len(snapshot.Entitlements) != 1 || snapshot.Entitlements[0].Scope != "fw-alpha" {
		t.Fatalf("snapshot with runtime grants: %+v, %v", snapshot, err)
	}
	if release, operationErr := q.GetActiveRelease(ctx, "vn"); operationErr != nil || release.ActiveDb != "corpus_vn_20990101" {
		t.Fatalf("read corpus release as runtime: %+v, %v", release, operationErr)
	}
	var frameworks string
	if operationErr := conn.QueryRow(ctx, `SELECT active_db FROM frameworks_release WHERE country='vn'`).Scan(&frameworks); operationErr != nil || frameworks != "frameworks_20990101" {
		t.Fatalf("read frameworks release as runtime: %q, %v", frameworks, operationErr)
	}
	created, err := q.CreateAccount(ctx, store.CreateAccountParams{GoogleSub: "runtime-subject", Email: "runtime@example.test"})
	if err != nil {
		t.Fatalf("create account as runtime: %v", err)
	}
	if _, err = conn.Exec(ctx, `UPDATE account SET last_login_at=now() WHERE id=$1`, created.ID); err != nil {
		t.Fatalf("update account as runtime: %v", err)
	}
	if _, err = conn.Exec(ctx, `DELETE FROM account WHERE id=$1`, created.ID); err != nil {
		t.Fatalf("delete account as runtime: %v", err)
	}
	testRuntimeRegistration(t, conn, ident)
	expectedTables := map[string]string{
		"account": "SELECT INSERT UPDATE DELETE", "personal_token": "SELECT INSERT UPDATE DELETE",
		"web_session": "SELECT INSERT UPDATE DELETE", "login_transaction": "SELECT INSERT UPDATE DELETE",
		"oauth_client": "SELECT INSERT UPDATE DELETE", "oauth_request": "SELECT INSERT UPDATE DELETE",
		"oauth_grant": "SELECT INSERT UPDATE DELETE", "oauth_code": "SELECT INSERT UPDATE DELETE",
		"oauth_token": "SELECT INSERT UPDATE DELETE", "password_credential": "SELECT INSERT UPDATE",
		"email_link": "SELECT INSERT UPDATE DELETE", "pending_auth": "SELECT INSERT UPDATE DELETE",
		"totp_credential": "SELECT INSERT UPDATE DELETE", "totp_enrollment": "SELECT INSERT UPDATE DELETE",
		"recovery_code": "SELECT INSERT UPDATE DELETE", "recovery_attempt": "SELECT INSERT DELETE",
		"account_security_change": "SELECT INSERT DELETE", "mail_outbox": "SELECT INSERT UPDATE DELETE",
		"mail_delivery": "SELECT INSERT UPDATE DELETE", "issue_report": "SELECT INSERT UPDATE DELETE",
		"issue_report_export": "SELECT DELETE", "corpus_release": "SELECT", "frameworks_release": "SELECT",
		"framework_entitlement": "", "framework_entitlement_event": "", "release_journal": "",
		"retired_release": "", "goose_db_version": "",
	}
	rows, err := conn.Query(ctx, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','p')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		if _, ok := expectedTables[table]; !ok {
			t.Errorf("table %s is missing from runtime privilege inventory", table)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	for table, allowed := range expectedTables {
		for _, privilege := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER", "MAINTAIN"} {
			var got bool
			if err := conn.QueryRow(ctx, `SELECT has_table_privilege(current_user, $1, $2)`, "public."+table, privilege).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if want := strings.Contains(" "+allowed+" ", " "+privilege+" "); got != want {
				t.Errorf("%s %s = %t, want %t", table, privilege, got, want)
			}
		}
	}
	for _, column := range []string{"id", "email", "scope", "granted_at", "granted_by", "note", "revoked_at", "revoked_by", "revoke_reason"} {
		for _, privilege := range []string{"SELECT", "INSERT", "UPDATE", "REFERENCES"} {
			var got bool
			if err := conn.QueryRow(ctx, `SELECT has_column_privilege(current_user,'public.framework_entitlement',$1,$2)`, column, privilege).Scan(&got); err != nil {
				t.Fatal(err)
			}
			want := privilege == "SELECT" && (column == "email" || column == "scope" || column == "revoked_at")
			if got != want {
				t.Errorf("framework_entitlement.%s %s = %t, want %t", column, privilege, got, want)
			}
		}
	}
	servingQueries := []string{
		"CreateAccount", "GetAccount", "FindGoogleAccount", "AccountEmailExists", "RecordGoogleLogin", "InsertGoogleAccount", "MarkAccountDeleting", "BumpAccountEpoch", "HasTOTP", "GetLiveAuthoritySession", "PurgeDeletedAccounts", "LockCredentialAccount",
		"GetPendingAuth", "LockPendingAuth", "PurgeEndedCredentials", "GetPasswordByEmail", "GetPasswordCredential", "RecordPasswordProof", "GetActiveRelease",
		"CreatePersonalToken", "GetCredential", "RevokePersonalToken", "TouchPersonalToken", "ListTokens", "RevokeOwnToken",
		"CreateSession", "GetSession", "TouchSession", "RevokeSession", "ListSessions", "ListLiveSessions", "RevokeOwnSession",
		"CreateLoginTransaction", "ClaimLoginTransaction", "DeleteExpiredLoginTransactions",
		"CreateClient", "GetClient", "TouchClient", "CountClients", "EvictClient", "CreateRequest", "ClaimRequest", "CountPendingRequests",
		"UpsertGrant", "CountLiveGrants", "RevokeGrant", "ListGrants", "RevokeOwnGrant", "TouchOAuthGrant", "CreateCode", "ConsumeCode", "CreateTokenFamily", "RotateRefresh", "GetToken", "RevokeToken", "GetCodeIdentity", "LockGrantAuthority", "PruneTokenFamilies",
		"DeleteExpiredOAuthRequests", "DeleteExpiredOAuthCodes", "DeleteExpiredOAuthTokens", "DeleteRetiredOAuthGrants",
		"AllocateMailID", "InsertSealedMail", "ClaimMailCandidate", "LockClaimedMail", "ResealMail", "PurgeMail",
		"LockAccountForReport", "LockReports", "CountAccountReports", "OldestAccountReport", "CountRetainedReports", "FindOpenReport", "InsertReport", "ListOwnReports", "WithdrawOwnReport", "DeleteExpiredReports", "DeleteExpiredSnapshots",
		"HasLivePortalFrameworkScope",
	}
	portalQueries := []string{
		"ApplyPortalFrameworkRevocation", "GetPortalFrameworkAnchor", "GetPortalFrameworkLiveEntry",
		"InsertPortalFrameworkAllowance", "PortalLastFrameworkEntitlementPageAnchor",
		"PortalLatestFrameworkEntitlementEvent", "PortalReady", "ReadPortalFrameworkEntitlements",
		"ReadPortalFrameworkEvents", "ReadPortalFrameworkOtherScopes",
	}
	for _, name := range portalQueries {
		t.Run("runtime_denies_"+name, func(t *testing.T) {
			tx, beginErr := conn.Begin(ctx)
			if beginErr != nil {
				t.Fatal(beginErr)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			method := reflect.ValueOf(store.New(tx)).MethodByName(name)
			if !method.IsValid() {
				t.Fatalf("missing portal query %s", name)
			}
			args := make([]reflect.Value, method.Type().NumIn())
			args[0] = reflect.ValueOf(ctx)
			for i := 1; i < len(args); i++ {
				args[i] = reflect.Zero(method.Type().In(i))
			}
			results := method.Call(args)
			last := results[len(results)-1]
			if last.IsNil() {
				t.Fatal("runtime executed a portal query")
			}
			var pgErr *pgconn.PgError
			if callErr, ok := last.Interface().(error); !ok || !errors.As(callErr, &pgErr) || pgErr.Code != "42501" {
				t.Fatalf("portal query error = %v, want insufficient privilege", last.Interface())
			}
		})
	}
	classified := make(map[string]bool, len(servingQueries))
	for _, name := range servingQueries {
		classified[name] = true
	}
	for _, name := range []string{"ApplyFrameworkRevocation", "ApplyRestoreFence", "BatchSnapshot", "CreateExportBatch", "DecideReports", "InsertFrameworkAllowance", "ListFrameworkEntitlements", "ListLiveFrameworkEntitlementsByEmail", "MarkAccountBlocked", "MarkAccountUnblocked", "TriageGroups", "TriageReports"} {
		classified[name] = true
	}
	for _, name := range portalQueries {
		if classified[name] {
			t.Errorf("portal query %s belongs to another class", name)
		}
		classified[name] = true
	}
	querier := reflect.TypeOf((*store.Querier)(nil)).Elem()
	for i := 0; i < querier.NumMethod(); i++ {
		if name := querier.Method(i).Name; !classified[name] {
			t.Errorf("query %s has no runtime privilege classification", name)
		}
	}
	for _, name := range servingQueries {
		t.Run(name, func(t *testing.T) {
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			method := reflect.ValueOf(store.New(tx)).MethodByName(name)
			if !method.IsValid() {
				t.Fatalf("missing query %s", name)
			}
			args := make([]reflect.Value, method.Type().NumIn())
			args[0] = reflect.ValueOf(ctx)
			for i := 1; i < len(args); i++ {
				args[i] = reflect.Zero(method.Type().In(i))
			}
			results := method.Call(args)
			last := results[len(results)-1]
			if !last.IsNil() {
				err, ok := last.Interface().(error)
				if !ok {
					t.Fatalf("query returned non-error result: %v", last.Interface())
				}
				var pgErr *pgconn.PgError
				if errors.Is(err, pgx.ErrNoRows) || errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "23")) {
					return
				}
				t.Fatalf("serving query failed: %v", err)
			}
		})
	}
	for _, stmt := range []string{
		`SELECT * FROM framework_entitlement_event`,
		`SELECT * FROM release_journal`,
		`SELECT * FROM retired_release`,
		`SELECT * FROM goose_db_version`,
		`SELECT id FROM framework_entitlement`,
		`DELETE FROM password_credential`,
		`SELECT public.account_email('owner@example.test')`,
		`INSERT INTO framework_entitlement(email,scope,granted_by) VALUES ('other@example.test','fw-other','runtime')`,
		`UPDATE framework_entitlement SET scope='fw-other'`,
		`DELETE FROM framework_entitlement`,
		`INSERT INTO framework_entitlement_event(entitlement_id,actor,action,email,scope) VALUES (1,'runtime','allow','owner@example.test','fw-alpha')`,
		`UPDATE framework_entitlement_event SET action='allow'`,
		`DELETE FROM framework_entitlement_event`,
		`SELECT nextval('framework_entitlement_id_seq')`,
		`SELECT nextval('framework_entitlement_event_id_seq')`,
		`SELECT nextval('release_journal_id_seq')`,
		`SELECT nextval('goose_db_version_id_seq')`,
		`ALTER TABLE framework_entitlement_event DISABLE TRIGGER ALL`,
		`INSERT INTO corpus_release(country,active_db,activated_by) VALUES ('vn','corpus_vn_20990101','runtime')`,
		`UPDATE corpus_release SET active_db='corpus_vn_20990101'`,
		`DELETE FROM corpus_release`,
		`INSERT INTO frameworks_release(country,active_db,activated_by) VALUES ('vn','frameworks_20990101','runtime')`,
		`UPDATE frameworks_release SET active_db='frameworks_20990101'`,
		`DELETE FROM frameworks_release`,
		`CREATE TABLE runtime_prohibited (id integer)`,
		`CREATE TEMP TABLE runtime_prohibited (id integer)`,
		`CREATE FUNCTION public.runtime_prohibited() RETURNS integer LANGUAGE sql AS 'SELECT 1'`,
		`ALTER FUNCTION public.account_email(text) RENAME TO runtime_prohibited`,
		`ALTER TABLE account ADD COLUMN runtime_prohibited integer`,
		`TRUNCATE account`,
	} {
		if _, err := conn.Exec(ctx, stmt); err == nil {
			t.Errorf("runtime accepted %q", stmt)
		} else {
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
				t.Errorf("runtime %q returned %v, want insufficient privilege", stmt, err)
			}
		}
	}
}

func testRuntimeRegistration(t *testing.T, conn *pgx.Conn, role string) {
	t.Helper()
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(conn.Config().ConnString())
	if err != nil {
		t.Fatal("parse runtime test pool configuration")
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, operationErr := c.Exec(ctx, "SET ROLE "+role)
		return operationErr
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("create runtime test pool")
	}
	t.Cleanup(pool.Close)
	ring, err := seal.Parse([]byte(base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))))
	if err != nil {
		t.Fatal(err)
	}
	service := accountflow.Service{DB: pool, Ring: ring}
	if operationErr := service.RequestMail(ctx, "registration", "registration@example.test"); operationErr != nil {
		t.Fatalf("request registration as runtime: %v", operationErr)
	}
	var token string
	if operationErr := pool.QueryRow(ctx, `SELECT token_hash FROM email_link WHERE email='registration@example.test'`).Scan(&token); operationErr != nil {
		t.Fatalf("read registration link as runtime: %v", operationErr)
	}
	session, err := service.CompleteRegistration(ctx, accountflow.Completion{
		TokenHash: token, Hash: "synthetic hash",
		Session: store.CreateSessionParams{TokenHash: strings.Repeat("c", 64), CsrfSecret: "synthetic", ExpiresAt: time.Now().Add(time.Hour)},
	})
	if err != nil {
		t.Fatalf("complete registration as runtime: %v", err)
	}
	session = testRuntimeFactors(t, &service, pool, session)
	testRuntimePassword(t, &service, pool, session)
	queries := store.New(pool)
	report, err := queries.InsertReport(ctx, store.InsertReportParams{
		AccountID: session.AccountID, Release: "corpus_vn_20990101", DocumentKey: "doc", Anchor: "anchor",
		DocumentNumber: "number", Kind: "wrong_text", Target: "target", Suggestion: json.RawMessage(`{}`), CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatalf("insert report as runtime: %v", err)
	}
	if count, operationErr := queries.WithdrawOwnReport(ctx, store.WithdrawOwnReportParams{ID: report.ID, AccountID: session.AccountID}); operationErr != nil || count != 1 {
		t.Fatalf("withdraw report as runtime: count=%d error=%v", count, operationErr)
	}
	if count, operationErr := queries.DeleteExpiredReports(ctx, store.DeleteExpiredReportsParams{Before: time.Now().Add(time.Minute), BatchLimit: 10}); operationErr != nil || count != 1 {
		t.Fatalf("purge report as runtime: count=%d error=%v", count, operationErr)
	}
	if count, operationErr := queries.DeleteExpiredSnapshots(ctx, store.DeleteExpiredSnapshotsParams{Before: time.Now().Add(time.Minute), BatchLimit: 10}); operationErr != nil || count != 1 {
		t.Fatalf("purge report export as runtime: count=%d error=%v", count, operationErr)
	}
	if _, operationErr := queries.CreateClient(ctx, store.CreateClientParams{ClientID: "runtime-client", Kind: "dcr", Name: "Runtime", RedirectUris: []string{"http://localhost/cb"}}); operationErr != nil {
		t.Fatalf("create OAuth client as runtime: %v", operationErr)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, operationErr := oauth.Admit(ctx, tx, oauth.Client{ID: "runtime-client", Kind: "dcr", Name: "Changed", RedirectURIs: []string{"http://localhost/cb"}}); operationErr != nil {
		t.Fatalf("update OAuth client as runtime: %v", operationErr)
	}
	if _, operationErr := oauth.InUse(ctx, tx, "runtime-client"); operationErr != nil {
		t.Fatalf("read OAuth client as runtime: %v", operationErr)
	}
	if operationErr := tx.Commit(ctx); operationErr != nil {
		t.Fatalf("commit OAuth client update: %v", operationErr)
	}
	grant := store.UpsertGrantParams{AccountID: session.AccountID, ClientID: "runtime-client", Scope: "mcp:read", Resource: "https://example.test/mcp"}
	for i := 0; i < 2; i++ {
		if _, operationErr := queries.UpsertGrant(ctx, grant); operationErr != nil {
			t.Fatalf("upsert OAuth grant as runtime: %v", operationErr)
		}
	}
	claim, err := queries.ClaimDueMail(ctx, time.Now().Add(time.Second))
	if err != nil {
		t.Fatalf("claim mail as runtime: %v", err)
	}
	if _, err := queries.OpenClaimedMail(ctx, testRotatedRing(t, 2, 1), claim); err != nil {
		t.Fatalf("open mail as runtime: %v", err)
	}
	if err := queries.FinishMail(ctx, store.FinishMailParams{ID: claim.ID, Attempts: claim.Attempts, Now: time.Now(), Sent: true}); err != nil {
		t.Fatalf("finish mail as runtime: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM account WHERE id=$1`, session.AccountID); err != nil {
		t.Fatalf("delete password account as runtime: %v", err)
	}
}

func testRuntimeFactors(t *testing.T, service *accountflow.Service, pool *pgxpool.Pool, session store.CreateSessionRow) store.CreateSessionRow {
	t.Helper()
	ctx := context.Background()
	acting := accountflow.Acting{AccountID: session.AccountID, SessionID: session.ID, AuthEpoch: session.AuthEpoch}
	setup, err := service.SetupTOTP(ctx, acting)
	if err != nil {
		t.Fatalf("set up factor as runtime: %v", err)
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(setup.Secret)
	if err != nil {
		t.Fatal(err)
	}
	service.Ring = testRotatedRing(t, 2, 1)
	session, codes, err := service.ConfirmTOTP(ctx, accountflow.FactorChange{
		Acting: acting, Code: factor.Code(secret, time.Now().Unix()/30),
		Session: store.CreateSessionParams{TokenHash: strings.Repeat("d", 64), CsrfSecret: "synthetic", ExpiresAt: time.Now().Add(time.Hour)},
	})
	if err != nil || len(codes) < 2 {
		t.Fatalf("confirm factor as runtime: %v", err)
	}
	service.Ring = testRotatedRing(t, 1, 2)
	verified, err := store.New(pool).GetPasswordByEmail(ctx, "registration@example.test")
	if err != nil {
		t.Fatalf("read password as runtime: %v", err)
	}
	pendingHash := strings.Repeat("a", 64)
	_, err = store.New(pool).CreatePasswordSession(ctx, store.PasswordSessionParams{
		Verified: verified, Pending: store.PendingParams{Next: "/after"},
		Session: store.CreateSessionParams{TokenHash: pendingHash, CsrfSecret: "pending", ExpiresAt: time.Now().Add(time.Hour)},
	})
	var pending *store.PendingRequired
	if !errors.As(err, &pending) {
		t.Fatalf("create pending factor as runtime: %v", err)
	}
	session, next, err := service.CompleteFactor(ctx, accountflow.FactorCompletion{
		TokenHash: pendingHash, CSRF: pending.CSRF, RecoveryCode: codes[0], UseRecovery: true,
		Session: store.CreateSessionParams{TokenHash: strings.Repeat("b", 64), CsrfSecret: "synthetic", ExpiresAt: time.Now().Add(time.Hour)},
	})
	if err != nil || next != "/after" {
		t.Fatalf("complete pending factor as runtime: %v", err)
	}
	if operationErr := store.New(pool).ReauthPassword(ctx, verified, session.ID); operationErr != nil {
		t.Fatalf("reauthenticate password as runtime: %v", operationErr)
	}
	acting = accountflow.Acting{AccountID: session.AccountID, SessionID: session.ID, AuthEpoch: session.AuthEpoch}
	session, codes, err = service.ReplaceRecoveryCodes(ctx, accountflow.FactorChange{
		Acting: acting, RecoveryCode: codes[1], UseRecovery: true,
		Session: store.CreateSessionParams{TokenHash: strings.Repeat("e", 64), CsrfSecret: "synthetic", ExpiresAt: time.Now().Add(time.Hour)},
	})
	if err != nil || len(codes) == 0 {
		t.Fatalf("replace recovery codes as runtime: %v", err)
	}
	acting = accountflow.Acting{AccountID: session.AccountID, SessionID: session.ID, AuthEpoch: session.AuthEpoch}
	session, err = service.RemoveTOTP(ctx, accountflow.FactorChange{
		Acting: acting, RecoveryCode: codes[0], UseRecovery: true,
		Session: store.CreateSessionParams{TokenHash: strings.Repeat("f", 64), CsrfSecret: "synthetic", ExpiresAt: time.Now().Add(time.Hour)},
	})
	if err != nil {
		t.Fatalf("remove factor as runtime: %v", err)
	}
	return session
}

func testRotatedRing(t *testing.T, active, previous byte) *seal.Ring {
	t.Helper()
	encode := func(value byte) string {
		return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{value}, 32))
	}
	ring, err := seal.Parse([]byte(encode(active) + "\n" + encode(previous)))
	if err != nil {
		t.Fatal(err)
	}
	return ring
}

func testRuntimePassword(t *testing.T, service *accountflow.Service, pool *pgxpool.Pool, session store.CreateSessionRow) {
	t.Helper()
	ctx := context.Background()
	verified, err := store.New(pool).GetPasswordByEmail(ctx, "registration@example.test")
	if err != nil {
		t.Fatalf("read password snapshot as runtime: %v", err)
	}
	acting := accountflow.Acting{AccountID: session.AccountID, SessionID: session.ID, AuthEpoch: session.AuthEpoch}
	if _, err := service.ChangePassword(ctx, accountflow.Completion{
		Acting: acting, Verified: verified, Hash: "changed synthetic hash",
		Session: store.CreateSessionParams{TokenHash: strings.Repeat("9", 64), CsrfSecret: "synthetic", ExpiresAt: time.Now().Add(time.Hour)},
	}); err != nil {
		t.Fatalf("change password as runtime: %v", err)
	}
	if err := service.RequestMail(ctx, "reset", "registration@example.test"); err != nil {
		t.Fatalf("request password reset as runtime: %v", err)
	}
	var token string
	if err := pool.QueryRow(ctx, `SELECT token_hash FROM email_link WHERE purpose='reset' AND email='registration@example.test' AND consumed_at IS NULL`).Scan(&token); err != nil {
		t.Fatalf("read reset link as runtime: %v", err)
	}
	if id, err := service.CompleteReset(ctx, accountflow.Completion{TokenHash: token, Hash: "reset synthetic hash"}); err != nil || id != session.AccountID {
		t.Fatalf("reset password as runtime: %v", err)
	}
}
