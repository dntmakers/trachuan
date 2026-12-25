//go:build frameworksproof

package proof

import (
	"context"

	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/serve"
	"github.com/jackc/pgx/v5"
)

type RestoredDatabase struct {
	Conn       *pgx.Conn
	OpenEngine func(context.Context) (*serve.Engine, func(), error)
}

type RunDatabase interface {
	build.Database
	build.Evaluator
	OpenCalibration(context.Context, *pgx.Conn) (build.CalibrationEngine, func(), error)
	Restore(context.Context, string, Member, func(context.Context, RestoredDatabase) error) error
}
