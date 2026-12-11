package classify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/batchapi"
	"danny.vn/trachuan/apps/corpus/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const submissionLedgerLockKey int64 = 861785302

type contractWriter interface {
	WriteTx(context.Context, batchapi.TxStarter, func(pgx.Tx) error) error
	ReadTx(context.Context, batchapi.TxStarter, func(pgx.Tx) error) error
	ReadOnly() bool
}

type PGRepository struct {
	Pool     *pgxpool.Pool
	Contract contractWriter
	conn     *pgxpool.Conn
	tx       pgx.Tx
}

func (p *PGRepository) Lock(ctx context.Context) (func(), error) {
	if p.conn != nil {
		return nil, fmt.Errorf("submission ledger already locked")
	}
	conn, err := p.Pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire submission ledger connection: %w", err)
	}
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, submissionLedgerLockKey); err != nil {
		discardLedgerConnection(conn)
		return nil, fmt.Errorf("lock submission ledger: %w", err)
	}
	p.conn = conn
	return func() {
		p.conn = nil
		releaseCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var unlocked bool
		if unlockErr := conn.QueryRow(releaseCtx, `SELECT pg_advisory_unlock($1)`, submissionLedgerLockKey).Scan(&unlocked); unlockErr != nil || !unlocked {
			discardLedgerConnection(conn)
			return
		}
		conn.Release()
	}, nil
}

func discardLedgerConnection(conn *pgxpool.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = conn.Hijack().Close(ctx)
}

func (p *PGRepository) Admission(ctx context.Context, fn func() error) error {
	if p.conn == nil || p.tx != nil {
		return fmt.Errorf("submission ledger lock required for admission")
	}
	if p.Contract == nil {
		return fmt.Errorf("classification writes require the batch response invocation")
	}
	run := p.Contract.WriteTx
	if p.Contract.ReadOnly() {
		run = p.Contract.ReadTx
	}
	return run(ctx, p.conn, func(tx pgx.Tx) error {
		p.tx = tx
		defer func() { p.tx = nil }()
		return fn()
	})
}

func (p *PGRepository) write(ctx context.Context, fn func(*store.Queries) error) error {
	return p.writeTx(ctx, func(tx pgx.Tx) error { return fn(store.New(tx)) })
}

func (p *PGRepository) writeTx(ctx context.Context, fn func(pgx.Tx) error) error {
	if p.conn == nil {
		return fmt.Errorf("submission ledger lock required")
	}
	if p.tx != nil {
		return fn(p.tx)
	}
	if p.Contract == nil {
		return fmt.Errorf("classification writes require the batch response invocation")
	}
	return p.Contract.WriteTx(ctx, p.conn, fn)
}

func (p *PGRepository) queries() *store.Queries {
	if p.tx != nil {
		return store.New(p.tx)
	}
	return store.New(p.conn)
}

func (p *PGRepository) List(ctx context.Context) ([]Submission, error) {
	if p.conn == nil {
		return nil, fmt.Errorf("submission ledger lock required")
	}
	rows, err := p.queries().ListClassificationSubmissions(ctx)
	if err != nil {
		return nil, fmt.Errorf("read submission ledger: %w", err)
	}
	var result []Submission
	for _, v := range rows {
		s := Submission{KeyVersion: int(v.KeyVersion), ID: v.ID, RunID: v.RunID, Country: v.Country, Release: v.Rel, ScreenHash: v.ScreenHash, ItemsHash: v.ItemListHash, State: v.State, CreatedAt: v.CreatedAt, SubmittedAt: v.SubmittedAt, DeadlineAt: v.DeadlineAt, Budget: v.Budget, BudgetMicroUSD: v.BudgetMicroUsd, ReserveMicroUSD: v.ReservedMicroUsd, CostMicroUSD: v.CostMicroUsd, Settled: v.CostSettled}
		if v.Provider != nil {
			s.Provider = *v.Provider
		}
		if v.ProjectID != nil {
			s.ProjectID = *v.ProjectID
		}
		if v.PriceVersion != nil {
			s.PriceVersion = *v.PriceVersion
		}
		if v.ProviderJobID != nil {
			s.BatchID = *v.ProviderJobID
		}
		for _, entry := range []struct {
			raw      []byte
			dst      any
			nullable bool
		}{
			{v.Recipe, &s.Recipe, false}, {v.Families, &s.Families, true}, {v.ItemList, &s.Items, false}, {v.Results, &s.Results, true},
		} {
			if entry.nullable {
				err = validateNullableRetainedCollection(entry.raw, entry.dst)
			} else {
				err = validateRetainedJSON(entry.raw, entry.dst)
			}
			if err != nil {
				return nil, fmt.Errorf("decode submission ledger: %w", err)
			}
			if err = json.Unmarshal(entry.raw, entry.dst); err != nil {
				return nil, fmt.Errorf("decode submission ledger: %w", err)
			}
		}
		if s.Provider == "anthropic" && s.Recipe.Provider == "" {
			s.Provider = ""
		}
		if _, err = submissionProvider(s); err != nil {
			return nil, fmt.Errorf("decode submission ledger identity: %w", err)
		}
		if err = validateLegacyItems(v.ItemList, s, v.PriceVersion != nil); err != nil {
			return nil, fmt.Errorf("decode submission ledger: %w", err)
		}
		if s.ItemsHash != itemsHash(s.Items) {
			return nil, fmt.Errorf("submission ordered item hash mismatch")
		}
		result = append(result, s)
	}
	return result, nil
}

func (p *PGRepository) Save(ctx context.Context, s Submission) error {
	return p.write(ctx, func(q *store.Queries) error { return saveSubmission(ctx, q, s) })
}

func (p *PGRepository) Restore(ctx context.Context, submissions []Submission) error {
	return p.writeTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '1s'`); err != nil {
			return fmt.Errorf("set submission rebuild lock timeout: %w", err)
		}
		if _, err := tx.Exec(ctx, `LOCK TABLE public.run IN EXCLUSIVE MODE`); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
				return fmt.Errorf("run table busy; retry submission rebuild")
			}
			return fmt.Errorf("lock runs for submission rebuild: %w", err)
		}
		for _, s := range submissions {
			var country, release string
			var created time.Time
			err := tx.QueryRow(ctx, `SELECT country, rel, created_at FROM public.run WHERE id=$1`, s.RunID).Scan(&country, &release, &created)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("read run for intent %s: %w", s.ID, err)
			}
			if err == nil && (country != s.Country || release != s.Release) {
				return fmt.Errorf("intent %s does not match run %d", s.ID, s.RunID)
			}
			if err == nil && created.After(s.CreatedAt) {
				return fmt.Errorf("run %d is newer than intent %s", s.RunID, s.ID)
			}
		}
		q := store.New(tx)
		if err := q.DeleteClassificationAttemptIndex(ctx); err != nil {
			return fmt.Errorf("clear classification attempt index: %w", err)
		}
		for _, s := range submissions {
			if err := saveSubmission(ctx, q, s); err != nil {
				return err
			}
		}
		return nil
	})
}

func saveSubmission(ctx context.Context, q *store.Queries, s Submission) error {
	if _, err := submissionProvider(s); err != nil {
		return fmt.Errorf("save submission identity: %w", err)
	}
	var recipe, families, items, results []byte
	for _, entry := range []struct {
		src any
		dst *[]byte
	}{{s.Recipe, &recipe}, {s.Families, &families}, {s.Items, &items}, {s.Results, &results}} {
		b, err := json.Marshal(entry.src)
		if err != nil {
			return fmt.Errorf("encode submission ledger: %w", err)
		}
		*entry.dst = b
	}
	var batch *string
	if s.BatchID != "" {
		batch = &s.BatchID
	}
	var version *string
	if s.PriceVersion != "" {
		version = &s.PriceVersion
	}
	var provider, project *string
	if s.Provider != "" {
		provider = &s.Provider
	}
	if s.ProjectID != "" {
		project = &s.ProjectID
	}
	err := q.SaveClassificationSubmission(ctx, store.SaveClassificationSubmissionParams{Provider: provider, ProjectID: project, ID: s.ID, RunID: s.RunID, ScreenHash: s.ScreenHash, Recipe: recipe, Families: families, ItemList: items, ItemListHash: s.ItemsHash, ProviderJobID: batch, State: s.State, CreatedAt: s.CreatedAt, SubmittedAt: s.SubmittedAt, DeadlineAt: s.DeadlineAt, Budget: s.Budget, BudgetMicroUsd: s.BudgetMicroUSD, ReservedMicroUsd: s.ReserveMicroUSD, CostMicroUsd: s.CostMicroUSD, CostSettled: s.Settled, Results: results, KeyVersion: int32(s.KeyVersion), PriceVersion: version})
	if err != nil {
		return fmt.Errorf("save submission ledger: %w", err)
	}
	for _, a := range s.attempts {
		if err = q.IndexClassificationAttempt(ctx, store.IndexClassificationAttemptParams{SubmissionID: a.SubmissionID, ItemIndex: int32(a.Index), RequestKey: a.Key, Outcome: a.Outcome, PriceVersion: a.PriceVersion, CostMicroUsd: a.Cost}); err != nil {
			return fmt.Errorf("index classification attempt: %w", err)
		}
	}
	return nil
}
