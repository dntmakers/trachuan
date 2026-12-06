package stage

import (
	"context"
	"errors"
	"fmt"
	"time"

	"danny.vn/trachuan/apps/corpus/internal/artifact"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Env struct {
	DB        *pgxpool.Pool
	Artifacts artifact.Store
	Now       func() time.Time
}

type Output struct {
	Artifact       *artifact.Result
	State, Message string
	Gaps           []Gap
	Sources        []string
	Observations   []FetchObservation
}

type FetchObservation struct {
	ResourceKey, Source, Path, ContentSHA256, Acquisition string
	Name, URL, OriginRef                                  *string
	Size                                                  int64
	FetchedAt                                             *time.Time
}

type Resolution struct {
	RunRows          func(context.Context, pgx.Tx) error
	Gaps             []Gap
	LockRunExclusive bool
}

type Stage interface {
	Name() string
	Recipe(Snapshot) string
	Plan(context.Context, Env, Run) ([]Item, error)
	Process(context.Context, Env, Run, Item) (Output, error)
	Rows(context.Context, Env, artifact.Result) (func(context.Context, pgx.Tx, int64) error, error)
	Resolve(context.Context, Env, Run, Item, artifact.Result) (Resolution, error)
}

type RetryableError struct {
	Err     error
	GapKind string
	Cause   GapCause
}

func (e *RetryableError) Error() string { return e.Err.Error() }

func (e *RetryableError) Unwrap() error { return e.Err }

func Retryable(err error) error { return &RetryableError{Err: err} }

func RetryableGap(err error, kind string) error { return &RetryableError{Err: err, GapKind: kind} }

var ErrSourceData = errors.New("invalid source data")

func SourceData(err error) error { return fmt.Errorf("%w: %w", ErrSourceData, err) }
