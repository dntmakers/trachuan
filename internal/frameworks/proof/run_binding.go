//go:build frameworksproof

package proof

import (
	"bytes"
	"context"
	"errors"

	schema "danny.vn/trachuan/internal/corpusdb/frameworks"
	"danny.vn/trachuan/internal/exactjson"
	"danny.vn/trachuan/internal/frameworks/build"
	"danny.vn/trachuan/internal/frameworks/downstream"
	"danny.vn/trachuan/internal/frameworks/parse"
	"danny.vn/trachuan/internal/frameworks/releaserow"
	"github.com/jackc/pgx/v5"
)

const healthyTransaction = 'T'

func CheckRestoredRelease(ctx context.Context, conn *pgx.Conn, table parse.Table, want ReleaseBinding) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if conn == nil {
		return fail(CodeInternal, errors.New("restored database unavailable"))
	}
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return restoredFailure(ctx, err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	row, err := releaserow.Read(ctx, tx, table, releaserow.Evaluation)
	if err != nil {
		return restoredMismatch(ctx, tx, err)
	}
	if difference := restoredDifference(row, want); difference != "" {
		return fail(CodeBinding, errors.New("restored release differs from its binding: "+difference))
	}
	if err = schema.CheckSchema(ctx, tx, row.SchemaVersion); err != nil {
		return restoredMismatch(ctx, tx, err)
	}
	projected, err := downstream.ProjectWithTable(ctx, tx, want.Rel, table)
	if err != nil {
		return restoredMismatch(ctx, tx, err)
	}
	var identity bytes.Buffer
	if err = downstream.WriteIdentity(&identity, projected); err != nil {
		return fail(CodeBinding, err)
	}
	if memberOf(identity.Bytes()) != want.Identity {
		return fail(CodeBinding, errors.New("restored release differs from its binding: identity"))
	}
	if err = tx.Commit(ctx); err != nil {
		return restoredFailure(ctx, err)
	}
	return nil
}

func restoredDifference(row *releaserow.Row, want ReleaseBinding) string {
	if row.Rel != want.Rel {
		return "release"
	}
	if build.CheckProofPair(row.Index.Dense) != nil {
		return "embedding pair"
	}
	if row.Index.Retrieval.Version != want.Recipe || !exactjson.EqualJSON(row.Retrieval, want.RetrievalRecipe) {
		return "retrieval recipe"
	}
	for i, step := range row.Steps {
		if hash := want.RecipeHashes[step.Name]; hash == "" || build.RecipeSHA256(row.Recipes[i]) != hash {
			return "step recipes"
		}
	}
	return ""
}

func restoredMismatch(ctx context.Context, tx pgx.Tx, err error) error {
	conn := tx.Conn()
	if ctx.Err() != nil || conn.IsClosed() || conn.PgConn().TxStatus() != healthyTransaction {
		return restoredFailure(ctx, err)
	}
	return fail(CodeBinding, err)
}

func restoredFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errors.Join(ctx.Err(), err)
	}
	return StepFailure(CodeRestore, err)
}
