package batchapi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	CodeGuardMissing  = "guard_missing"
	CodeMarkerInvalid = "marker_invalid"
	CodeMarkerMissing = "marker_missing"
	CodeGateMissing   = "gate_missing"
	CodeGateChanged   = "gate_changed"
	CodeWorkshopBusy  = "workshop_busy"
	CodeLockLost      = "lock_lost"
	CodeReadOnly      = "read_only"

	invocationLockKey        int64 = -8039503068947233327
	invocationReleaseTimeout       = 10 * time.Second
	contractSetting                = "trachuan.batch_response_contract"
)

type ContractError struct{ Code string }

func (e *ContractError) Error() string { return "batch response " + e.Code }

func contractError(code, detail string) error {
	return fmt.Errorf("%w: %s", &ContractError{Code: code}, detail)
}

type InvocationMode int

const (
	InvocationWrite InvocationMode = iota + 1
	InvocationReadOnly
)

type Gate struct {
	FormatVersion           int32
	ReaderBaselineSequence  int64
	EnablingReleaseSequence int64
	EnablingCommit          string
	AuthorizationSHA256     string
	RecordedAt              time.Time
}

type TxStarter interface {
	Begin(context.Context) (pgx.Tx, error)
}

type Invocation struct {
	mode InvocationMode
	gate *Gate
	mu   sync.Mutex
	conn *pgx.Conn
	pid  int32
}

func OpenInvocation(ctx context.Context, pool *pgxpool.Pool, roots StoreRoots, mode InvocationMode) (*Invocation, error) {
	return openInvocation(ctx, pool, roots, mode, nil)
}

func openInvocation(ctx context.Context, pool *pgxpool.Pool, roots StoreRoots, mode InvocationMode, beforeLock func(context.Context) error) (*Invocation, error) {
	if mode != InvocationWrite && mode != InvocationReadOnly {
		return nil, fmt.Errorf("unknown invocation mode")
	}
	if err := checkGuardCatalog(ctx, pool); err != nil {
		return nil, err
	}
	gate, err := selectContract(ctx, pool, roots)
	if err != nil {
		return nil, err
	}
	if mode == InvocationReadOnly {
		return &Invocation{mode: mode, gate: gate}, nil
	}
	if beforeLock != nil {
		if err = beforeLock(ctx); err != nil {
			return nil, err
		}
	}
	inv := &Invocation{mode: mode}
	if err = inv.lock(ctx, pool.Config().ConnConfig.Copy()); err != nil {
		return nil, err
	}
	if inv.gate, err = selectContract(ctx, pool, roots); err != nil {
		return nil, errors.Join(err, inv.Close(context.WithoutCancel(ctx)))
	}
	return inv, nil
}

func selectContract(ctx context.Context, q rowQuerier, roots StoreRoots) (*Gate, error) {
	gate, err := readGate(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, root := range []string{roots.OCR, roots.Submissions} {
		marker, readErr := ReadStoreMarker(root, roots.CheckPrivateFile)
		switch {
		case gate == nil && marker.Exists:
			return nil, contractError(CodeGateMissing, "a store marker exists without a gate")
		case readErr != nil:
			return nil, readErr
		case gate == nil:
		case !marker.Exists:
			return nil, contractError(CodeMarkerMissing, "a store marker is absent")
		case marker.Baseline != gate.ReaderBaselineSequence:
			return nil, contractError(CodeMarkerInvalid, "a store marker names another baseline")
		}
	}
	return gate, nil
}

func (i *Invocation) lock(ctx context.Context, cfg *pgx.ConnConfig) error {
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("open invocation lock connection: %w", err)
	}
	var taken bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock_shared($1), pg_backend_pid()`, invocationLockKey).Scan(&taken, &i.pid); err != nil || !taken {
		closeErr := conn.Close(context.WithoutCancel(ctx))
		if err != nil {
			return errors.Join(fmt.Errorf("take invocation lock: %w", err), closeErr)
		}
		return errors.Join(contractError(CodeWorkshopBusy, "the workshop contract is being recorded"), closeErr)
	}
	i.conn = conn
	return nil
}

func (i *Invocation) Version2() bool { return i.gate != nil }

func (i *Invocation) Gate() (Gate, bool) {
	if i.gate == nil {
		return Gate{}, false
	}
	return *i.gate, true
}

func (i *Invocation) Close(ctx context.Context) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.conn == nil {
		return nil
	}
	conn := i.conn
	i.conn = nil
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), invocationReleaseTimeout)
	defer cancel()
	var released bool
	err := conn.QueryRow(releaseCtx, `SELECT pg_advisory_unlock_shared($1)`, invocationLockKey).Scan(&released)
	gone := err != nil && !errors.Is(err, context.DeadlineExceeded) && sessionGone(conn, err)
	closeErr := conn.Close(releaseCtx)
	switch {
	case gone:
		return nil
	case err != nil:
		return errors.Join(fmt.Errorf("release invocation lock: %w", err), closeErr)
	case !released:
		return errors.Join(fmt.Errorf("release invocation lock: the session did not hold it"), closeErr)
	case closeErr != nil:
		return fmt.Errorf("close invocation lock connection: %w", closeErr)
	}
	return nil
}

func sessionGone(conn *pgx.Conn, err error) bool {
	if conn.IsClosed() {
		return true
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	severity := pgErr.SeverityUnlocalized
	if severity == "" {
		severity = pgErr.Severity
	}
	return severity == "FATAL" || severity == "PANIC" || strings.HasPrefix(pgErr.Code, "08") || pgErr.Code == "57P01" || pgErr.Code == "57P02" || pgErr.Code == "57P03"
}

func (i *Invocation) CheckProviderCall(ctx context.Context, tokenCount bool) error {
	if tokenCount {
		return nil
	}
	if i.mode == InvocationReadOnly {
		return contractError(CodeReadOnly, "provider calls are refused in a read-only invocation")
	}
	return i.alive(ctx)
}

func (i *Invocation) alive(ctx context.Context) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.conn == nil {
		return contractError(CodeLockLost, "the invocation lock connection is closed")
	}
	var pid int32
	if err := i.conn.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil || pid != i.pid {
		return contractError(CodeLockLost, "the invocation lock session ended")
	}
	return nil
}

func (i *Invocation) WriteTx(ctx context.Context, db TxStarter, fn func(pgx.Tx) error) error {
	if i.mode == InvocationReadOnly {
		return contractError(CodeReadOnly, "writes are refused in a read-only invocation")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin guarded write: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err = tx.Exec(ctx, `LOCK TABLE public.batch_response_contract IN SHARE MODE`); err != nil {
		return fmt.Errorf("lock batch response contract: %w", err)
	}
	var setting string
	if err = tx.QueryRow(ctx, `SELECT coalesce(current_setting($1, true), '')`, contractSetting).Scan(&setting); err != nil {
		return fmt.Errorf("read batch response setting: %w", err)
	}
	if setting != "" {
		return contractError(CodeGuardMissing, "the contract setting is already set")
	}
	gate, err := readGate(ctx, tx)
	if err != nil {
		return err
	}
	if !sameGate(gate, i.gate) {
		return contractError(CodeGateChanged, "the gate changed after the invocation selected its contract")
	}
	if i.gate != nil {
		if _, err = tx.Exec(ctx, `SELECT set_config($1, '2', true)`, contractSetting); err != nil {
			return fmt.Errorf("select batch response contract: %w", err)
		}
	}
	if err = i.alive(ctx); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit guarded write: %w", err)
	}
	return nil
}

func sameGate(a, b *Gate) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.FormatVersion == b.FormatVersion && a.ReaderBaselineSequence == b.ReaderBaselineSequence && a.EnablingReleaseSequence == b.EnablingReleaseSequence && a.EnablingCommit == b.EnablingCommit && a.AuthorizationSHA256 == b.AuthorizationSHA256 && a.RecordedAt.Equal(b.RecordedAt)
}

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readGate(ctx context.Context, q rowQuerier) (*Gate, error) {
	var g Gate
	err := q.QueryRow(ctx, `SELECT format_version, reader_baseline_sequence, enabling_release_sequence, enabling_commit, enabling_authorization_sha256, recorded_at FROM public.batch_response_contract`).Scan(&g.FormatVersion, &g.ReaderBaselineSequence, &g.EnablingReleaseSequence, &g.EnablingCommit, &g.AuthorizationSHA256, &g.RecordedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read batch response gate: %w", err)
	}
	if g.FormatVersion != 2 {
		return nil, contractError(CodeGuardMissing, "the gate names an unknown format")
	}
	return &g, nil
}

func checkGuardCatalog(ctx context.Context, q rowQuerier) error {
	var triggers, defaults int
	var setting, role string
	err := q.QueryRow(ctx, guardCatalogQuery, contractSetting+"=%").Scan(&triggers, &defaults, &setting, &role)
	if err != nil {
		return fmt.Errorf("inspect batch response guard: %w", err)
	}
	if triggers != 13 || defaults != 0 || setting != "" || role != "origin" {
		return contractError(CodeGuardMissing, "the batch response guard catalog is incomplete")
	}
	return nil
}

const guardCatalogQuery = `WITH expected (relname, tgname, proname, tgtype) AS (VALUES
	('batch_response_contract', 'batch_response_contract_insert', 'batch_response_contract_write', 7),
	('batch_response_contract', 'batch_response_contract_immutable', 'batch_response_contract_write', 27),
	('batch_response_contract', 'batch_response_contract_truncate', 'batch_response_contract_write', 34),
	('ocr_check_attempt', 'ocr_check_attempt_batch_response_guard', 'batch_response_guard', 31),
	('ocr_check_attempt', 'ocr_check_attempt_batch_response_truncate', 'batch_response_guard', 34),
	('ocr_check_batch_replay', 'ocr_check_batch_replay_batch_response_guard', 'batch_response_guard', 31),
	('ocr_check_batch_replay', 'ocr_check_batch_replay_batch_response_truncate', 'batch_response_guard', 34),
	('ocr_check_batch_call', 'ocr_check_batch_call_batch_response_guard', 'batch_response_guard', 31),
	('ocr_check_batch_call', 'ocr_check_batch_call_batch_response_truncate', 'batch_response_guard', 34),
	('submission', 'submission_batch_response_guard', 'batch_response_guard', 31),
	('submission', 'submission_batch_response_truncate', 'batch_response_guard', 34),
	('classification_attempt', 'classification_attempt_batch_response_guard', 'batch_response_guard', 31),
	('classification_attempt', 'classification_attempt_batch_response_truncate', 'batch_response_guard', 34))
SELECT
	(SELECT count(*) FROM expected e
		JOIN pg_catalog.pg_class c ON c.relname = e.relname
		JOIN pg_catalog.pg_namespace cn ON cn.oid = c.relnamespace AND cn.nspname = 'public'
		JOIN pg_catalog.pg_trigger t ON t.tgrelid = c.oid AND t.tgname = e.tgname
		JOIN pg_catalog.pg_proc p ON p.oid = t.tgfoid AND p.proname = e.proname
		JOIN pg_catalog.pg_namespace pn ON pn.oid = p.pronamespace AND pn.nspname = 'public'
		WHERE t.tgenabled = 'O' AND t.tgtype = e.tgtype AND t.tgqual IS NULL)::int,
	(SELECT count(*) FROM pg_catalog.pg_db_role_setting s, unnest(s.setconfig) v
		WHERE v LIKE $1
		AND s.setdatabase IN (0, (SELECT oid FROM pg_catalog.pg_database WHERE datname = current_database()))
		AND s.setrole IN (0, (SELECT oid FROM pg_catalog.pg_roles WHERE rolname = current_user)))::int,
	coalesce(pg_catalog.current_setting('trachuan.batch_response_contract', true), ''),
	pg_catalog.current_setting('session_replication_role')`
